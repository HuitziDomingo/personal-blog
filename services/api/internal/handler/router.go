// Package handler expone la API por HTTP con Gin.
package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/gin-gonic/gin"
	ginmiddleware "github.com/oapi-codegen/gin-middleware"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/handler/gen"
)

// mediaPathPrefix es donde se sirven los archivos guardados en disco.
const mediaPathPrefix = "/media/"

// registerBody registra, una sola vez, los tipos de cuerpo que el validador
// del contrato no conoce. El registro de kin-openapi es global.
var registerBody sync.Once

// registerBodyDecoders hace que el validador acepte el PDF del CV y las
// imágenes en línea como archivos, sin interpretarlos: la firma la comprueba
// el dominio. El contrato declara image/*, y el validador busca el decoder por
// el tipo exacto de la petición: WebP y GIF también se registran para que
// lleguen al dominio y reciban su 400, el mismo de cualquier imagen rechazada.
func registerBodyDecoders() {
	registerBody.Do(func() {
		for _, contentType := range []string{"application/pdf", "image/jpeg", "image/png", "image/webp", "image/gif"} {
			openapi3filter.RegisterBodyDecoder(contentType, openapi3filter.FileBodyDecoder)
		}
	})
}

// Pinger comprueba que una dependencia externa está disponible.
type Pinger interface {
	Ping(ctx context.Context) error
}

// RouterConfig son los ajustes HTTP de la API.
type RouterConfig struct {
	AllowedOrigins []string
	MaxBodyBytes   int64
	RateLimits     RateLimits
	// TrustedProxies es el rango del par directo; vacío, la IP es la del socket.
	TrustedProxies []string
	// Sessions implementa el login y la sesión; es obligatorio.
	Sessions Sessions
	// Posts implementa los posts; es obligatorio.
	Posts Posts
	// Assistant implementa el asistente de escritura; es obligatorio, aunque
	// esté desactivado (ADR-021).
	Assistant Assistant
	// Comments implementa los comentarios; es obligatorio, aunque estén
	// desactivados (ADR-022).
	Comments Comments
	// RAG implementa «mejorar con contexto» y el índice; es obligatorio,
	// aunque esté desactivado (ADR-027).
	RAG RAG
	// WriteDeadlines son los tiempos de las rutas que esperan a un proveedor
	// de IA: alargan el WriteTimeout del servidor a lo que haga falta.
	WriteDeadlines WriteDeadlines
	// CVs implementa el CV en PDF (ADR-028); es obligatorio.
	CVs CVs
	// InlineImages implementa la subida de imágenes en línea (ADR-040); es
	// obligatorio, aunque no haya almacén de archivos.
	InlineImages InlineImages
	// Works implementa los trabajos del portafolio (ADR-041); es obligatorio.
	Works Works
	// UploadedCovers asigna las portadas subidas por el autor (ADR-042); es
	// obligatorio, aunque no haya almacén de archivos.
	UploadedCovers UploadedCovers
	// Media sirve los archivos guardados en disco en desarrollo, bajo
	// /media/. Nil en producción, donde los sirve el almacenamiento.
	Media http.Handler
	// Covers implementa las portadas generadas con IA; es obligatorio, aunque
	// estén desactivadas (ADR-026).
	Covers Covers
	// Agent implementa el agente editorial; es obligatorio, aunque esté
	// desactivado (ADR-035).
	Agent Agent
	// AgentRunTimeout es el tiempo total de una ejecución del agente: alarga
	// el WriteTimeout del servidor solo al lanzarlo (ADR-035, Consecuencias).
	AgentRunTimeout time.Duration
	// CoverPreviewTimeout es lo más que puede tardar una vista previa de
	// portada: el timeout del asistente más el del generador de imágenes.
	CoverPreviewTimeout time.Duration
	// Logger recibe el access log cuando JSONLogs es true; con logs de texto
	// se usa gin.Logger(), como siempre.
	Logger   *slog.Logger
	JSONLogs bool
}

// SetMode fija el modo de Gin (debug, release o test). Hay que llamarla antes
// de NewRouter: gin.New() avisa del modo debug al crear el router.
func SetMode(mode string) {
	gin.SetMode(mode)
}

// NewRouter crea el router HTTP con las rutas de la API. spec debe venir de
// LoadSpec: el validador hace panic si no puede construir su router.
//
// Orden de la cadena: logger → recovery → cabeceras → límite de preflight →
// CORS/Origin → rate limit → límite de cuerpo → deadlines de las rutas de IA,
// de la vista previa de portadas y del agente → lectura de la sesión → validador del
// contrato → handlers.
func NewRouter(pinger Pinger, spec *openapi3.T, cfg RouterConfig) (*gin.Engine, error) {
	if cfg.Sessions == nil {
		return nil, errors.New("router needs sessions")
	}

	if cfg.Posts == nil {
		return nil, errors.New("router needs posts")
	}

	if cfg.Assistant == nil {
		return nil, errors.New("router needs an assistant")
	}

	if cfg.Comments == nil {
		return nil, errors.New("router needs comments")
	}

	if cfg.RAG == nil {
		return nil, errors.New("router needs rag")
	}

	if cfg.Covers == nil {
		return nil, errors.New("router needs covers")
	}

	if cfg.CVs == nil {
		return nil, errors.New("router needs cvs")
	}

	if cfg.Agent == nil {
		return nil, errors.New("router needs an agent")
	}

	if cfg.InlineImages == nil {
		return nil, errors.New("router needs inline images")
	}

	if cfg.Works == nil {
		return nil, errors.New("router needs works")
	}

	if cfg.UploadedCovers == nil {
		return nil, errors.New("router needs uploaded covers")
	}

	registerBodyDecoders()

	if err := cfg.RateLimits.validate(); err != nil {
		return nil, fmt.Errorf("router rate limits: %w", err)
	}

	router := gin.New()
	// strict-server pasa el *gin.Context como context.Context a los handlers.
	// Con esto, Value, Done y Deadline consultan también el de la petición, que
	// es donde readSession deja los claims.
	router.ContextWithFallback = true
	if err := configureClientIP(router, cfg.TrustedProxies); err != nil {
		return nil, err
	}

	accessLog := gin.Logger()
	if cfg.JSONLogs {
		if cfg.Logger == nil {
			return nil, errors.New("router needs a logger for JSON access logs")
		}

		accessLog = AccessLog(cfg.Logger)
	}

	limiter := newRateLimiter(cfg.RateLimits, cfg.Sessions.Authenticate, time.Now)
	router.Use(
		accessLog,
		// Sin writer: en modo debug, la recuperación de Gin vuelca las
		// cabeceras de la petición, cookies de sesión incluidas, y en texto.
		// recovered ya registra el panic con slog.
		gin.CustomRecoveryWithWriter(nil, recovered),
		securityHeaders,
		limiter.preflight,
		crossOrigin(cfg.AllowedOrigins),
		limiter.handle,
		limitBody(cfg.MaxBodyBytes),
		extendWriteDeadlines(cfg.WriteDeadlines),
		extendCoverPreviewWriteDeadline(cfg.CoverPreviewTimeout),
		extendAgentWriteDeadline(cfg.AgentRunTimeout),
	)
	router.NoRoute(routeNotFound)
	router.GET("/health", health)
	router.GET("/ready", ready(newReadiness(pinger, time.Now)))

	if cfg.Media != nil {
		router.GET(mediaPathPrefix+"*file", gin.WrapH(http.StripPrefix(mediaPathPrefix, cfg.Media)))
	}

	validator := ginmiddleware.OapiRequestValidatorWithOptions(spec, &ginmiddleware.Options{
		ErrorHandler:      validationError,
		MultiErrorHandler: describeViolations,
		Options: openapi3filter.Options{
			MultiError:         true,
			AuthenticationFunc: authenticateRequest,
		},
	})
	handlers := gen.NewStrictHandlerWithOptions(server{sessions: cfg.Sessions, posts: cfg.Posts, assistant: cfg.Assistant, comments: cfg.Comments, cvs: cfg.CVs, covers: cfg.Covers, rag: cfg.RAG, agent: cfg.Agent, inlineImages: cfg.InlineImages, works: cfg.Works, uploadedCovers: cfg.UploadedCovers}, nil, gen.StrictGinServerOptions{
		RequestErrorHandlerFunc:  requestError,
		HandlerErrorFunc:         handlerError,
		ResponseErrorHandlerFunc: responseError,
	})
	gen.RegisterHandlersWithOptions(router.Group("/", readSession(cfg.Sessions), validator), handlers, gen.GinServerOptions{
		ErrorHandler: bindError,
	})

	return router, nil
}

// configureClientIP hace que ClientIP solo lea X-Forwarded-For si la conexión
// viene de un proxy de confianza (ADR-011).
func configureClientIP(router *gin.Engine, trustedProxies []string) error {
	router.RemoteIPHeaders = []string{"X-Forwarded-For"}

	if len(trustedProxies) == 0 {
		trustedProxies = nil
	}

	if err := router.SetTrustedProxies(trustedProxies); err != nil {
		return fmt.Errorf("set trusted proxies: %w", err)
	}

	return nil
}

// health es la comprobación de liveness; no consulta dependencias externas.
func health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// ready es la comprobación de readiness; responde 503 si la base de datos no
// está disponible.
func ready(status *readiness) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := status.check(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})

			return
		}

		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	}
}
