package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/handler/gen"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

const (
	problemContentType = "application/problem+json"

	detailRouteNotFound   = "route not found"
	detailLoginFailed     = "invalid credentials"
	detailInvalidSession  = "invalid or expired session"
	detailTooManyAttempts = "too many login attempts"
	detailInvalidPost     = "invalid post data"
	detailDuplicateSlug   = "slug already exists"
	detailSlugLocked      = "slug cannot change once the post has been published"
)

// errNotImplemented marca las operaciones del contrato que aún no existen.
var errNotImplemented = errors.New("operation not implemented")

// writeProblem responde con un error RFC 9457 y detiene la cadena de handlers.
// Sin type, el problema es about:blank y title repite la frase del estado.
func writeProblem(c *gin.Context, status int, detail string) {
	c.Abort()

	title := http.StatusText(status)
	code := int32(status) //nolint:gosec // Los estados HTTP caben en int32.
	problem := gen.Problem{Status: &code, Title: &title}
	if detail != "" {
		problem.Detail = &detail
	}

	body, err := json.Marshal(problem)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "encode problem failed", "error", err)
		c.Status(http.StatusInternalServerError)

		return
	}

	c.Data(status, problemContentType, body)
}

// routeNotFound responde a las rutas que no existen. El detail las distingue
// del 404 de un recurso: el admin puede desplegarse antes que la API.
func routeNotFound(c *gin.Context) {
	writeProblem(c, http.StatusNotFound, detailRouteNotFound)
}

// recovered responde a los panic que llegan a la recuperación de Gin.
func recovered(c *gin.Context, value any) {
	internalError(c, fmt.Errorf("panic: %v", value))
}

// bindError responde a los parámetros que no se pueden convertir a su tipo.
func bindError(c *gin.Context, err error, status int) {
	slog.WarnContext(c.Request.Context(), "invalid parameter", "error", err)
	writeProblem(c, status, detailInvalidParameter)
}

// requestError responde a los cuerpos que strict-server no puede decodificar.
func requestError(c *gin.Context, err error) {
	slog.WarnContext(c.Request.Context(), "invalid request body", "error", err)
	writeProblem(c, http.StatusBadRequest, detailInvalidBody)
}

// handlerError responde a los errores que devuelven las operaciones.
// Los errores del login y la sesión se traducen a 401 o 429 sin decir el
// motivo concreto. Los del dominio de posts y comentarios, a 400, 403, 404 o
// 409, y los del asistente, la moderación, las portadas y el agente
// apagado, a 503.
func handlerError(c *gin.Context, err error) {
	var tooMany *service.TooManyAttemptsError
	var providerRetryAfter *domain.ProviderRetryAfterError
	var agentDailyLimit *domain.AgentDailyLimitError

	switch {
	case errors.Is(err, errNotImplemented):
		writeProblem(c, http.StatusNotImplemented, "")
	case errors.As(err, &agentDailyLimit):
		c.Header("Retry-After", strconv.Itoa(retryAfterSeconds(agentDailyLimit.RetryAfter)))
		writeProblem(c, http.StatusTooManyRequests, detailRateLimited)
	case errors.As(err, &tooMany):
		c.Header("Retry-After", strconv.Itoa(retryAfterSeconds(tooMany.RetryAfter)))
		writeProblem(c, http.StatusTooManyRequests, detailTooManyAttempts)
	case errors.Is(err, domain.ErrInvalidCredentials):
		writeProblem(c, http.StatusUnauthorized, detailLoginFailed)
	case errors.Is(err, domain.ErrTokenReused):
		// Sin datos del usuario ni del token: solo deja constancia del evento.
		slog.WarnContext(c.Request.Context(), "refresh token reuse detected, session family revoked")
		invalidSession(c)
	case errors.Is(err, domain.ErrInvalidToken):
		invalidSession(c)
	// Las reglas de la contraseña nueva: detail dice cuál (ADR-032). Van con
	// su propio mensaje del dominio, que ya está en inglés.
	case errors.Is(err, domain.ErrIncorrectPassword), errors.Is(err, domain.ErrPasswordUnchanged),
		errors.Is(err, domain.ErrPasswordTooShort), errors.Is(err, domain.ErrPasswordTooLong):
		writeProblem(c, http.StatusBadRequest, passwordDetail(err))
	case errors.Is(err, domain.ErrForbidden):
		writeProblem(c, http.StatusForbidden, "")
	case errors.Is(err, domain.ErrNotFound):
		writeProblem(c, http.StatusNotFound, "")
	case errors.Is(err, domain.ErrDuplicateSlug):
		writeProblem(c, http.StatusConflict, detailDuplicateSlug)
	case errors.Is(err, domain.ErrSlugLocked):
		writeProblem(c, http.StatusConflict, detailSlugLocked)
	case errors.Is(err, domain.ErrWorkSlugLocked):
		writeProblem(c, http.StatusConflict, domain.ErrWorkSlugLocked.Error())
	// Las reglas de los trabajos (ADR-041): detail es el mensaje fijo del
	// dominio, en inglés, sin datos del trabajo.
	case errors.Is(err, domain.ErrWorkIncomplete), errors.Is(err, domain.ErrInvalidWorkURL),
		errors.Is(err, domain.ErrInvalidWorkDates), errors.Is(err, domain.ErrInvalidWorkOrder),
		errors.Is(err, domain.ErrTooManyWorks), errors.Is(err, domain.ErrInvalidWork):
		writeProblem(c, http.StatusBadRequest, workDetail(err))
	case errors.Is(err, domain.ErrInvalidComment):
		writeProblem(c, http.StatusBadRequest, detailInvalidComment)
	case errors.Is(err, domain.ErrInvalidParent):
		writeProblem(c, http.StatusBadRequest, detailInvalidParent)
	// Las portadas van antes que el asistente: la vista previa también
	// puede fallar en Gemini, y entonces responde con el 503 del asistente.
	case errors.Is(err, domain.ErrInvalidCoverPreview):
		writeProblem(c, http.StatusBadRequest, detailInvalidCoverPreview)
	case errors.Is(err, domain.ErrInvalidUploadedCover):
		writeProblem(c, http.StatusBadRequest, domain.ErrInvalidUploadedCover.Error())
	case errors.Is(err, domain.ErrImagesDisabled):
		writeProblem(c, http.StatusServiceUnavailable, detailImagesDisabled)
	case errors.Is(err, domain.ErrImagesQuotaExceeded):
		writeProblem(c, http.StatusServiceUnavailable, detailImagesQuotaExceeded)
	case errors.Is(err, domain.ErrImagesUnavailable):
		writeProblem(c, http.StatusServiceUnavailable, detailImagesUnavailable)
	case errors.Is(err, domain.ErrCoverStoreUnavailable):
		writeProblem(c, http.StatusServiceUnavailable, detailCoverStoreUnavailable)
	// La moderación va antes que el asistente: su error envuelve también el
	// del adaptador de Gemini, que es un error del asistente.
	case errors.Is(err, domain.ErrModerationDisabled):
		writeProblem(c, http.StatusServiceUnavailable, detailModerationDisabled)
	case errors.Is(err, domain.ErrModerationUnavailable):
		writeProblem(c, http.StatusServiceUnavailable, detailModerationUnavailable)
	case errors.Is(err, domain.ErrAgentDisabled):
		writeProblem(c, http.StatusServiceUnavailable, detailAgentDisabled)
	case errors.Is(err, domain.ErrRAGDisabled):
		writeProblem(c, http.StatusServiceUnavailable, detailRAGDisabled)
	case errors.Is(err, domain.ErrAssistantDisabled):
		writeProblem(c, http.StatusServiceUnavailable, detailAssistantDisabled)
	case errors.Is(err, domain.ErrAssistantInvalidOutput):
		writeProblem(c, http.StatusServiceUnavailable, detailAssistantInvalidOutput)
	case errors.Is(err, domain.ErrAssistantUnavailable):
		// El service ya dejó el log con el resultado; el error no lleva el
		// borrador ni la key, pero tampoco hace falta repetirlo. Con la cuota
		// agotada, el Retry-After del proveedor pasa al cliente (ADR-033).
		if errors.As(err, &providerRetryAfter) {
			c.Header("Retry-After", strconv.Itoa(retryAfterSeconds(providerRetryAfter.RetryAfter)))
		}

		writeProblem(c, http.StatusServiceUnavailable, detailAssistantUnavailable)
	case errors.Is(err, domain.ErrInvalidCVFile):
		writeProblem(c, http.StatusBadRequest, detailInvalidCVFile)
	case errors.Is(err, domain.ErrCVTooLarge):
		writeProblem(c, http.StatusRequestEntityTooLarge, detailCVTooLarge)
	case errors.Is(err, domain.ErrInvalidInlineImage):
		writeProblem(c, http.StatusBadRequest, domain.ErrInvalidInlineImage.Error())
	case errors.Is(err, domain.ErrInlineImageTooLarge):
		writeProblem(c, http.StatusRequestEntityTooLarge, domain.ErrInlineImageTooLarge.Error())
	case errors.Is(err, domain.ErrFileStorageDisabled):
		writeProblem(c, http.StatusServiceUnavailable, detailFileStorageDisabled)
	case errors.Is(err, domain.ErrFileStorageUnavailable):
		// El error del almacén queda en el log; al cliente, solo el motivo.
		slog.ErrorContext(c.Request.Context(), "file storage failed", "error", err)
		writeProblem(c, http.StatusServiceUnavailable, detailFileStorageUnavailable)
	case errors.Is(err, domain.ErrInvalidInput):
		// El validador del contrato ya rechazó casi todo; aquí llegan las reglas
		// del service, como un título sin caracteres para el slug.
		writeProblem(c, http.StatusBadRequest, detailInvalidPost)
	default:
		internalError(c, err)
	}
}

// passwordDetail devuelve el mensaje del error de dominio, no el envuelto: el
// envoltorio podría añadir contexto interno.
func passwordDetail(err error) string {
	for _, rule := range []error{domain.ErrIncorrectPassword, domain.ErrPasswordUnchanged, domain.ErrPasswordTooShort, domain.ErrPasswordTooLong} {
		if errors.Is(err, rule) {
			return rule.Error()
		}
	}

	return ""
}

// workDetail devuelve el mensaje del error de dominio, no el envuelto, como
// passwordDetail.
func workDetail(err error) string {
	for _, rule := range []error{domain.ErrWorkIncomplete, domain.ErrInvalidWorkURL, domain.ErrInvalidWorkDates, domain.ErrInvalidWorkOrder, domain.ErrTooManyWorks, domain.ErrInvalidWork} {
		if errors.Is(err, rule) {
			return rule.Error()
		}
	}

	return ""
}

// invalidSession borra las cookies de una sesión que ya no vale y responde 401.
func invalidSession(c *gin.Context) {
	addCookies(c.Writer, clearedCookies())
	writeProblem(c, http.StatusUnauthorized, detailInvalidSession)
}

// responseError responde a los fallos al serializar una respuesta.
func responseError(c *gin.Context, err error) {
	internalError(c, err)
}

// internalError registra el error y no expone su detalle al cliente. Si la
// respuesta ya empezó a enviarse, no se puede cambiar su estado.
func internalError(c *gin.Context, err error) {
	slog.ErrorContext(c.Request.Context(), "request failed", "error", err)

	if c.Writer.Written() {
		c.Abort()

		return
	}

	writeProblem(c, http.StatusInternalServerError, "")
}
