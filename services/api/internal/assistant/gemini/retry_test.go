package gemini

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// fastRetries es la política de ADR-033 en milisegundos y sin jitter: los
// tests no esperan segundos.
func fastRetries() *retryPolicy {
	return &retryPolicy{backoffs: []time.Duration{time.Millisecond, 3 * time.Millisecond}, jitter: noJitter}
}

func noJitter(d time.Duration) time.Duration { return d }

// step es una respuesta del servidor con guion: un status con su cuerpo y sus
// cabeceras, o cortar la conexión sin responder.
type step struct {
	status  int
	body    string
	header  map[string]string
	hangUp  bool
	fixture string
}

const (
	unavailableBody = `{"error": {"code": 503, "status": "UNAVAILABLE", "message": "The model is overloaded"}}`
	quotaBody       = `{"error": {"code": 429, "status": "RESOURCE_EXHAUSTED", "message": "quota: Texto privado"}}`
)

// scriptedGemini responde a cada petición con el siguiente paso del guion; al
// acabarse, repite el último. Guarda el cuerpo de cada petición.
type scriptedGemini struct {
	server *httptest.Server

	mu     sync.Mutex
	steps  []step
	bodies [][]byte
}

func newScriptedGemini(t *testing.T, steps ...step) *scriptedGemini {
	t.Helper()

	fake := &scriptedGemini{steps: steps}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)

		fake.mu.Lock()
		fake.bodies = append(fake.bodies, raw)
		current := fake.steps[min(len(fake.bodies), len(fake.steps))-1]
		fake.mu.Unlock()

		if current.hangUp {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}

			return
		}

		body := []byte(current.body)
		if current.fixture != "" {
			var err error
			body, err = fixtures.ReadFile("testdata/" + current.fixture)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)

				return
			}
		}

		for name, value := range current.header {
			w.Header().Set(name, value)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(current.status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(fake.server.Close)

	return fake
}

func (f *scriptedGemini) hits() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.bodies)
}

func (f *scriptedGemini) assistant(t *testing.T, policy *retryPolicy) *Assistant {
	t.Helper()

	assistant, err := New(t.Context(), Config{
		APIKey:     testKey,
		Model:      testModel,
		BaseURL:    f.server.URL + "/",
		HTTPClient: f.server.Client(),
		retry:      policy,
	})
	require.NoError(t, err)

	return assistant
}

// captureLogs cambia el logger por defecto mientras dura el test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &buf
}

func TestRetries503ThenSucceeds(t *testing.T) {
	logs := captureLogs(t)
	fake := newScriptedGemini(t,
		step{status: http.StatusServiceUnavailable, body: unavailableBody},
		step{status: http.StatusOK, fixture: "improve_ok.json"},
	)

	improved, err := fake.assistant(t, fastRetries()).ImproveWriting(t.Context(), testDraft)

	require.NoError(t, err)
	assert.NotEmpty(t, improved.Content)
	assert.Equal(t, 2, fake.hits())
	// El reintento manda la misma petición.
	assert.Equal(t, fake.bodies[0], fake.bodies[1])
	// El log lleva el número de intento, nunca el contenido.
	assert.Contains(t, logs.String(), `"msg":"gemini call failed, retrying","attempt":1,"maxAttempts":3,"reason":"503"`)
	assert.Contains(t, logs.String(), `"msg":"gemini call finished after retries","attempts":2,"status":200`)
	assert.NotContains(t, logs.String(), "Este es el borrador")
	assert.NotContains(t, logs.String(), "overloaded")
	assert.NotContains(t, logs.String(), testKey)
}

func TestThree503AreUnavailable(t *testing.T) {
	fake := newScriptedGemini(t, step{status: http.StatusServiceUnavailable, body: unavailableBody})

	_, err := fake.assistant(t, fastRetries()).SuggestMetadata(t.Context(), testDraft)

	require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
	assert.Contains(t, err.Error(), "gemini responded 503 UNAVAILABLE")
	assert.Equal(t, 3, fake.hits(), "el intento y 2 reintentos, ni uno más")
}

func TestRetriesATransientNetworkError(t *testing.T) {
	fake := newScriptedGemini(t,
		step{hangUp: true},
		step{status: http.StatusOK, fixture: "improve_ok.json"},
	)

	_, err := fake.assistant(t, fastRetries()).ImproveWriting(t.Context(), testDraft)

	require.NoError(t, err)
	assert.Equal(t, 2, fake.hits())
}

// Un 429 no se reintenta (reintentar gasta la cuota que falta). Si Gemini dice
// cuándo volver, la espera viaja en el error para la cabecera Retry-After.
func TestQuotaIsNotRetriedAndKeepsRetryAfter(t *testing.T) {
	t.Run("con Retry-After en segundos", func(t *testing.T) {
		fake := newScriptedGemini(t, step{status: http.StatusTooManyRequests, body: quotaBody, header: map[string]string{"Retry-After": "7"}})

		_, err := fake.assistant(t, fastRetries()).ImproveWriting(t.Context(), testDraft)

		require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
		var retryAfter *domain.ProviderRetryAfterError
		require.ErrorAs(t, err, &retryAfter)
		assert.Equal(t, 7*time.Second, retryAfter.RetryAfter)
		assert.Contains(t, err.Error(), "gemini responded 429 RESOURCE_EXHAUSTED")
		assert.NotContains(t, err.Error(), "Texto privado")
		assert.Equal(t, 1, fake.hits())
	})

	t.Run("sin Retry-After", func(t *testing.T) {
		fake := newScriptedGemini(t, step{status: http.StatusTooManyRequests, body: quotaBody})

		_, err := fake.assistant(t, fastRetries()).ImproveWriting(t.Context(), testDraft)

		require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
		var retryAfter *domain.ProviderRetryAfterError
		assert.False(t, errors.As(err, &retryAfter))
		assert.Equal(t, 1, fake.hits())
	})
}

func TestClientErrorsAreNotRetried(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			body := `{"error": {"code": ` + strconv.Itoa(status) + `, "status": "X", "message": "no"}}`
			fake := newScriptedGemini(t, step{status: status, body: body})

			_, err := fake.assistant(t, fastRetries()).ImproveWriting(t.Context(), testDraft)

			require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
			assert.Equal(t, 1, fake.hits())
		})
	}
}

// El timeout de la operación (ASSISTANT_TIMEOUT_SECONDS) es el total: si la
// espera del siguiente reintento no cabe en lo que queda, se devuelve el
// fallo ya, sin esperar ni pasarse.
func TestRetriesStayWithinTheTotalTimeout(t *testing.T) {
	fake := newScriptedGemini(t, step{status: http.StatusServiceUnavailable, body: unavailableBody})
	policy := &retryPolicy{backoffs: []time.Duration{100 * time.Millisecond, time.Second}, jitter: noJitter}
	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := fake.assistant(t, policy).ImproveWriting(ctx, testDraft)

	require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
	assert.Contains(t, err.Error(), "503")
	assert.Equal(t, 2, fake.hits(), "el segundo reintento (1 s) no cabe en los 400 ms")
	assert.Less(t, time.Since(start), 400*time.Millisecond)
}

func TestDefaultPolicyIsTwoRetriesAtAboutOneAndThreeSeconds(t *testing.T) {
	policy := defaultRetryPolicy()

	assert.Equal(t, []time.Duration{time.Second, 3 * time.Second}, policy.backoffs)
	for range 100 {
		d := policy.jitter(time.Second)
		assert.GreaterOrEqual(t, d, 750*time.Millisecond)
		assert.LessOrEqual(t, d, 1250*time.Millisecond)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	assert.Equal(t, 30*time.Second, parseRetryAfter("30", now))
	assert.Equal(t, 90*time.Second, parseRetryAfter(now.Add(90*time.Second).Format(http.TimeFormat), now))
	assert.Zero(t, parseRetryAfter("", now))
	assert.Zero(t, parseRetryAfter("pronto", now))
	assert.Zero(t, parseRetryAfter("-5", now))
}

func TestEmbedderRetries503ThenSucceeds(t *testing.T) {
	fake := newFakeEmbeddings(t, domain.EmbeddingDimensions, http.StatusOK)
	var calls int
	base := fake.server.Config.Handler
	fake.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(unavailableBody))

			return
		}

		base.ServeHTTP(w, r)
	})

	vector, err := newTestEmbedder(t, fake, "gemini-embedding-2").EmbedQuery(t.Context(), "consulta")

	require.NoError(t, err)
	assert.Len(t, vector, domain.EmbeddingDimensions)
	assert.Equal(t, 2, calls)
}
