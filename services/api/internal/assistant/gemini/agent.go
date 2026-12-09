package gemini

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// AgentModelConfig configura el modelo del agente editorial. BaseURL y
// HTTPClient solo se usan en los tests.
type AgentModelConfig struct {
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client

	retry *retryPolicy
}

// AgentModel implementa agent.Model con tool calling. Reintenta un 503 según
// ADR-033 salvo que la petición pida un solo intento (la del respaldo). No
// elige modelo ni pasa al respaldo: eso lo decide el orquestador una vez por
// ejecución (ADR-035, punto 6).
type AgentModel struct {
	models *genai.Models
}

var _ agent.Model = (*AgentModel)(nil)

// NewAgentModel crea el cliente. No hace ninguna llamada a la red.
func NewAgentModel(ctx context.Context, cfg AgentModelConfig) (*AgentModel, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("gemini: api key is required")
	}

	noRetries := int32(1)
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     cfg.APIKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: retryingClient(cfg.HTTPClient, cfg.retry),
		HTTPOptions: genai.HTTPOptions{
			BaseURL:      cfg.BaseURL,
			RetryOptions: &genai.HTTPRetryOptions{Attempts: &noRetries},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("gemini: create client: %s", redact(err.Error(), cfg.APIKey))
	}

	return &AgentModel{models: client.Models}, nil
}

// Generate hace una llamada. Los errores nunca llevan el texto del SDK, que
// puede incluir la respuesta del modelo, y se clasifican para el orquestador.
func (m *AgentModel) Generate(ctx context.Context, req agent.ModelRequest) (*genai.GenerateContentResponse, error) {
	if req.SingleAttempt {
		ctx = context.WithValue(ctx, noRetriesKey{}, true)
	}

	callCtx, call := withCallInfo(ctx)
	response, err := m.models.GenerateContent(callCtx, req.Model, req.Contents, req.Config)
	if err != nil {
		return nil, agentError(callCtx, call, err)
	}

	return response, nil
}

// agentError clasifica un fallo: 429 es cuota agotada (con Retry-After si vino),
// 503, 504 o el timeout de la llamada son proveedor no disponible, y lo demás
// es un rechazo. Solo el status, nunca el mensaje ni los detalles.
func agentError(ctx context.Context, call *callInfo, err error) error {
	var apiErr genai.APIError
	isAPI := errors.As(err, &apiErr)

	switch {
	case isAPI && apiErr.Code == http.StatusTooManyRequests:
		quota := fmt.Errorf("%w: gemini responded %d %s", domain.ErrQuotaExhausted, apiErr.Code, apiErr.Status)
		if call != nil && call.retryAfter > 0 {
			return &domain.ProviderRetryAfterError{Err: quota, RetryAfter: call.retryAfter}
		}

		return quota
	case isAPI && (apiErr.Code == http.StatusServiceUnavailable || apiErr.Code == http.StatusGatewayTimeout):
		return fmt.Errorf("%w: gemini responded %d %s", domain.ErrProviderUnavailable, apiErr.Code, apiErr.Status)
	case ctx.Err() != nil:
		return fmt.Errorf("%w: %w", domain.ErrProviderUnavailable, ctx.Err())
	case isAPI:
		return fmt.Errorf("%w: gemini responded %d %s", domain.ErrProviderRejected, apiErr.Code, apiErr.Status)
	default:
		return fmt.Errorf("%w: request to gemini failed", domain.ErrProviderRejected)
	}
}
