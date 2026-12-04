package gemini

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/genai"
)

const (
	// primaryShare es la parte del tiempo que queda que usa el modelo
	// principal cuando hay respaldo (ADR-034, punto 3). El resto queda para el
	// respaldo: con 30 s, 20 y 10; con 90 s, 60 y 30.
	primaryShare = 2.0 / 3.0
	// minFallbackTime es lo mínimo que debe quedar para probar el respaldo:
	// con menos, la llamada no alcanza a responder y solo gasta cuota.
	minFallbackTime = 500 * time.Millisecond
)

// noRetriesKey marca en el contexto la llamada al respaldo: un solo intento,
// sin los reintentos de ADR-033 (ADR-034, punto 2).
type noRetriesKey struct{}

// generateContent llama al modelo principal y, si falla por saturación o por
// tiempo y hay respaldo, una vez al de respaldo. Devuelve el modelo de la
// última llamada: el que respondió o el que falló al final.
func (a *Assistant) generateContent(ctx context.Context, contents []*genai.Content, config *genai.GenerateContentConfig) (*genai.GenerateContentResponse, string, error) {
	if a.fallback == "" {
		callCtx, call := withCallInfo(ctx)
		response, err := a.models.GenerateContent(callCtx, a.model, contents, config)
		if err != nil {
			return nil, a.model, providerError(callCtx, call, err)
		}

		return response, a.model, nil
	}

	primaryCtx, cancel := primaryBudget(ctx)
	defer cancel()

	primaryCtx, call := withCallInfo(primaryCtx)
	response, err := a.models.GenerateContent(primaryCtx, a.model, contents, config)
	if err == nil {
		return response, a.model, nil
	}

	reason, ok := fallbackReason(ctx, primaryCtx, err)
	if !ok {
		return nil, a.model, providerError(primaryCtx, call, err)
	}

	// El respaldo también debe caber en el timeout total de la operación.
	if deadline, has := ctx.Deadline(); has && time.Until(deadline) < minFallbackTime {
		return nil, a.model, providerError(primaryCtx, call, err)
	}

	// Solo nombres de modelo y el motivo: nunca la petición ni la respuesta.
	slog.WarnContext(ctx, "gemini primary model failed, trying fallback model",
		"model", a.model, "fallbackModel", a.fallback, "reason", reason)

	fallbackCtx, fallbackCall := withCallInfo(context.WithValue(ctx, noRetriesKey{}, true))
	response, err = a.models.GenerateContent(fallbackCtx, a.fallback, contents, config)
	if err != nil {
		err = providerError(fallbackCtx, fallbackCall, err)
		slog.WarnContext(ctx, "gemini fallback model failed", "model", a.fallback, "primaryModel", a.model)

		return nil, a.fallback, err
	}

	slog.InfoContext(ctx, "gemini call answered by fallback model", "model", a.fallback, "primaryModel", a.model)

	return response, a.fallback, nil
}

// primaryBudget acota la llamada al principal a primaryShare del tiempo que
// queda, para que el respaldo tenga el resto. Sin deadline no hay nada que
// repartir.
func primaryBudget(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}

	share := time.Duration(float64(time.Until(deadline)) * primaryShare)

	return context.WithTimeout(ctx, share)
}

// fallbackReason dice si el fallo del principal pasa al respaldo y por qué:
// un 503 (ya reintentado según ADR-033), un 504 o su parte del tiempo
// agotada. Nunca un 429, que es cuota de la misma key, ni otro 4xx, que no
// cambia con otro modelo, ni un error de red (ADR-034, punto 2).
func fallbackReason(ctx, primaryCtx context.Context, err error) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}

	var apiErr genai.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case http.StatusServiceUnavailable:
			return "503", true
		case http.StatusGatewayTimeout:
			return "504", true
		default:
			return "", false
		}
	}

	if errors.Is(primaryCtx.Err(), context.DeadlineExceeded) {
		return "deadline", true
	}

	return "", false
}
