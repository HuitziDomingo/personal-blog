package gemini

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"
)

// retryPolicy dice cuántas veces y con qué espera se reintenta una llamada a
// Gemini (ADR-033): una espera por reintento, con jitter.
type retryPolicy struct {
	backoffs []time.Duration
	jitter   func(time.Duration) time.Duration
}

// defaultRetryPolicy: como mucho 2 reintentos, a ~1 s y a ~3 s del fallo
// anterior (ADR-033, punto 2).
func defaultRetryPolicy() retryPolicy {
	return retryPolicy{backoffs: []time.Duration{time.Second, 3 * time.Second}, jitter: fullJitter}
}

// fullJitter reparte la espera entre el 75 % y el 125 % de su valor: dos
// instancias que fallaron a la vez no reintentan a la vez.
func fullJitter(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.75 + rand.Float64()/2)) //nolint:gosec // jitter, no criptografía
}

// callInfo viaja en el contexto de una llamada para que el transporte deje ahí
// el Retry-After de un 429: el SDK lo convierte en un APIError sin cabeceras.
type callInfo struct {
	retryAfter time.Duration
}

type callInfoKey struct{}

func withCallInfo(ctx context.Context) (context.Context, *callInfo) {
	info := &callInfo{}

	return context.WithValue(ctx, callInfoKey{}, info), info
}

// retryTransport reintenta, dentro del deadline del contexto, solo lo que puede
// salir bien un momento después: un 503 de Gemini y los errores de red
// transitorios. Nunca reintenta un 4xx, tampoco un 429 (ADR-033, punto 3).
type retryTransport struct {
	base   http.RoundTripper
	policy retryPolicy
}

func newRetryTransport(base http.RoundTripper, policy retryPolicy) *retryTransport {
	if base == nil {
		base = http.DefaultTransport
	}

	return &retryTransport{base: base, policy: policy}
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	attempts := len(t.policy.backoffs) + 1
	// La llamada al modelo de respaldo es un solo intento (ADR-034).
	if ctx.Value(noRetriesKey{}) != nil {
		attempts = 1
	}

	for attempt := 1; ; attempt++ {
		try, err := t.request(req, attempt)
		if err != nil {
			return nil, err
		}

		resp, err := t.base.RoundTrip(try)
		reason, retryable := retryReason(ctx, resp, err)
		if !retryable || attempt == attempts {
			recordRetryAfter(ctx, resp)
			logResult(ctx, attempt, resp, err)

			return resp, err
		}

		delay := t.policy.jitter(t.policy.backoffs[attempt-1])
		// La espera y el intento siguiente deben caber en el deadline (el
		// timeout total del service): si no, se devuelve este fallo ya.
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
			logResult(ctx, attempt, resp, err)

			return resp, err
		}

		if resp != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			_ = resp.Body.Close()
		}

		// Solo metadatos: nunca el cuerpo de la petición ni el de la respuesta.
		slog.WarnContext(ctx, "gemini call failed, retrying",
			"attempt", attempt, "maxAttempts", attempts, "reason", reason, "delay", delay.Round(time.Millisecond).String())

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()

			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// request devuelve la petición del intento: la original en el primero y una
// copia con el cuerpo rebobinado en los siguientes, con x-server-timeout al
// tiempo que queda.
func (t *retryTransport) request(req *http.Request, attempt int) (*http.Request, error) {
	if attempt == 1 {
		return req, nil
	}

	try := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return nil, errors.New("gemini: request body cannot be replayed")
		}

		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}

		try.Body = body
	}

	if deadline, ok := req.Context().Deadline(); ok && try.Header.Get("x-server-timeout") != "" {
		try.Header.Set("x-server-timeout", strconv.FormatInt(int64(math.Ceil(time.Until(deadline).Seconds())), 10))
	}

	return try, nil
}

// retryReason dice si el resultado de un intento se reintenta y por qué.
func retryReason(ctx context.Context, resp *http.Response, err error) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}

	if err != nil {
		return "network error", transientNetworkError(err)
	}

	if resp.StatusCode == http.StatusServiceUnavailable {
		return "503", true
	}

	return "", false
}

// transientNetworkError: la conexión se cortó o se rechazó, o la red tardó de
// más, antes de tener una respuesta. Un error de TLS o de URL no se arregla
// reintentando.
func transientNetworkError(err error) bool {
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE) {
		return true
	}

	var netErr net.Error

	return errors.As(err, &netErr) && netErr.Timeout()
}

// recordRetryAfter guarda el Retry-After de un 429 para que providerError lo
// devuelva con el error (ADR-033, punto 3).
func recordRetryAfter(ctx context.Context, resp *http.Response) {
	info, ok := ctx.Value(callInfoKey{}).(*callInfo)
	if !ok || resp == nil || resp.StatusCode != http.StatusTooManyRequests {
		return
	}

	info.retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
}

// parseRetryAfter lee los dos formatos de la cabecera: segundos o una fecha
// HTTP. Cero si no viene o no se entiende.
func parseRetryAfter(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}

	if seconds, err := strconv.Atoi(value); err == nil {
		return time.Duration(max(seconds, 0)) * time.Second
	}

	if at, err := http.ParseTime(value); err == nil {
		return max(at.Sub(now), 0)
	}

	return 0
}

// logResult deja constancia de una llamada que necesitó reintentos: en cuál
// terminó y cómo. Una llamada que sale bien al primer intento no se registra.
func logResult(ctx context.Context, attempt int, resp *http.Response, err error) {
	if attempt == 1 {
		return
	}

	status := 0
	if resp != nil {
		status = resp.StatusCode
	}

	slog.InfoContext(ctx, "gemini call finished after retries", "attempts", attempt, "status", status, "networkError", err != nil)
}
