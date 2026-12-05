package gemini

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

const testFallbackModel = "gemini-test-lite"

// modelScript es lo que responde el servidor falso a un modelo: un paso por
// petición, repitiendo el último, y una demora opcional antes de responder.
type modelScript struct {
	steps []step
	delay time.Duration
}

// twoModelGemini responde según el modelo de la ruta
// (/v1beta/models/<modelo>:generateContent) y cuenta las peticiones de cada
// uno.
type twoModelGemini struct {
	server *httptest.Server

	mu      sync.Mutex
	scripts map[string]modelScript
	hits    map[string]int
}

func newTwoModelGemini(t *testing.T, primary, fallback modelScript) *twoModelGemini {
	t.Helper()

	fake := &twoModelGemini{
		scripts: map[string]modelScript{testModel: primary, testFallbackModel: fallback},
		hits:    map[string]int{},
	}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Leer el cuerpo deja que el servidor note el corte del cliente y
		// cancele r.Context().
		_, _ = io.Copy(io.Discard, r.Body)
		model := strings.TrimSuffix(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], ":generateContent")

		fake.mu.Lock()
		script, ok := fake.scripts[model]
		fake.hits[model]++
		hit := fake.hits[model]
		fake.mu.Unlock()

		if !ok {
			http.Error(w, "unknown model "+model, http.StatusNotFound)

			return
		}

		if script.delay > 0 {
			select {
			case <-time.After(script.delay):
			case <-r.Context().Done():
				return
			}
		}

		current := script.steps[min(hit, len(script.steps))-1]
		body := []byte(current.body)
		if current.fixture != "" {
			var err error
			body, err = fixtures.ReadFile("testdata/" + current.fixture)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)

				return
			}
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(current.status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(fake.server.Close)

	return fake
}

func (f *twoModelGemini) hitsOf(model string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.hits[model]
}

func (f *twoModelGemini) assistant(t *testing.T, fallback string) *Assistant {
	t.Helper()

	assistant, err := New(t.Context(), Config{
		APIKey:        testKey,
		Model:         testModel,
		FallbackModel: fallback,
		BaseURL:       f.server.URL + "/",
		HTTPClient:    f.server.Client(),
		retry:         fastRetries(),
	})
	require.NoError(t, err)

	return assistant
}

func ok() modelScript {
	return modelScript{steps: []step{{status: http.StatusOK, fixture: "improve_ok.json"}}}
}

func failing(status int) modelScript {
	body := `{"error": {"code": ` + strconv.Itoa(status) + `, "status": "X", "message": "Texto privado"}}`

	return modelScript{steps: []step{{status: status, body: body}}}
}

// El principal agota sus reintentos con 503 (ADR-033) y el respaldo responde
// al primer intento. El log dice qué modelo respondió, sin contenido.
func TestFallbackAfterPrimaryExhausts503(t *testing.T) {
	logs := captureLogs(t)
	fake := newTwoModelGemini(t, failing(http.StatusServiceUnavailable), ok())

	improved, err := fake.assistant(t, testFallbackModel).ImproveWriting(t.Context(), testDraft)

	require.NoError(t, err)
	assert.NotEmpty(t, improved.Content)
	assert.Equal(t, 3, fake.hitsOf(testModel), "el intento y los 2 reintentos de ADR-033")
	assert.Equal(t, 1, fake.hitsOf(testFallbackModel))
	assert.Equal(t, "gemini-test-001", improved.Usage.Model, "el modelo que reporta la respuesta del respaldo")
	assert.Contains(t, logs.String(), `"msg":"gemini primary model failed, trying fallback model","model":"gemini-test","fallbackModel":"gemini-test-lite","reason":"503"`)
	assert.Contains(t, logs.String(), `"msg":"gemini call answered by fallback model","model":"gemini-test-lite","primaryModel":"gemini-test"`)
	assert.NotContains(t, logs.String(), "Este es el borrador")
	assert.NotContains(t, logs.String(), "Texto privado")
	assert.NotContains(t, logs.String(), testKey)
}

func TestFallbackAfterPrimary504(t *testing.T) {
	fake := newTwoModelGemini(t, modelScript{steps: []step{{status: http.StatusGatewayTimeout, fixture: "deadline_exceeded.json"}}}, ok())

	_, err := fake.assistant(t, testFallbackModel).SuggestMetadata(t.Context(), testDraft)

	// improve_ok.json no es un metadato válido para el service, pero el
	// adaptador solo decodifica: lo que importa es quién respondió.
	require.NoError(t, err)
	assert.Equal(t, 1, fake.hitsOf(testModel), "un 504 no se reintenta (ADR-033)")
	assert.Equal(t, 1, fake.hitsOf(testFallbackModel))
}

// El respaldo es un solo intento: si también responde 503, no se reintenta y
// el error es el del respaldo.
func TestFallbackIsTriedOnlyOnce(t *testing.T) {
	logs := captureLogs(t)
	fake := newTwoModelGemini(t, failing(http.StatusServiceUnavailable), failing(http.StatusServiceUnavailable))

	improved, err := fake.assistant(t, testFallbackModel).ImproveWriting(t.Context(), testDraft)

	require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
	assert.Contains(t, err.Error(), "gemini responded 503")
	assert.Equal(t, 3, fake.hitsOf(testModel))
	assert.Equal(t, 1, fake.hitsOf(testFallbackModel))
	assert.Equal(t, testFallbackModel, improved.Usage.Model)
	assert.Contains(t, logs.String(), `"msg":"gemini fallback model failed","model":"gemini-test-lite"`)
}

// Un 429 es cuota de la misma key: otro modelo no lo arregla y gastaría más.
// Un 4xx no cambia con otro modelo. Ninguno pasa al respaldo.
func TestNoFallbackForQuotaOrClientErrors(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			fake := newTwoModelGemini(t, failing(status), ok())

			improved, err := fake.assistant(t, testFallbackModel).ImproveWriting(t.Context(), testDraft)

			require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
			assert.Contains(t, err.Error(), "gemini responded "+strconv.Itoa(status))
			assert.Equal(t, 1, fake.hitsOf(testModel))
			assert.Zero(t, fake.hitsOf(testFallbackModel))
			assert.Equal(t, testModel, improved.Usage.Model)
		})
	}
}

// Sin respaldo (vacío o igual al principal), el comportamiento es el de
// ADR-033: 3 intentos y el 503.
func TestNoFallbackModelKeepsCurrentBehavior(t *testing.T) {
	for name, fallback := range map[string]string{"vacío": "", "igual al principal": testModel} {
		t.Run(name, func(t *testing.T) {
			fake := newTwoModelGemini(t, failing(http.StatusServiceUnavailable), ok())

			_, err := fake.assistant(t, fallback).ImproveWriting(t.Context(), testDraft)

			require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
			assert.Equal(t, 3, fake.hitsOf(testModel))
			assert.Zero(t, fake.hitsOf(testFallbackModel))
		})
	}
}

// Un principal lento se corta a 2/3 del timeout total y el respaldo responde
// en el tercio que queda: todo dentro del timeout de la operación.
func TestSlowPrimaryFallsBackWithinTheTotalTimeout(t *testing.T) {
	fake := newTwoModelGemini(t, modelScript{steps: ok().steps, delay: 5 * time.Second}, ok())
	ctx, cancel := context.WithTimeout(t.Context(), 1800*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := fake.assistant(t, testFallbackModel).ImproveWriting(ctx, testDraft)

	require.NoError(t, err)
	assert.Equal(t, 1, fake.hitsOf(testModel), "un timeout propio no se reintenta (ADR-033)")
	assert.Equal(t, 1, fake.hitsOf(testFallbackModel))
	elapsed := time.Since(start)
	assert.GreaterOrEqual(t, elapsed, 1150*time.Millisecond, "el principal tuvo sus 2/3 (1,2 s)")
	assert.Less(t, elapsed, 1800*time.Millisecond)
}

// Si el respaldo tampoco cabe, la operación termina en el timeout total, no
// después.
func TestFallbackNeverExceedsTheTotalTimeout(t *testing.T) {
	slow := modelScript{steps: ok().steps, delay: 5 * time.Second}
	fake := newTwoModelGemini(t, slow, slow)
	ctx, cancel := context.WithTimeout(t.Context(), 1800*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := fake.assistant(t, testFallbackModel).ImproveWriting(ctx, testDraft)

	require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 1, fake.hitsOf(testFallbackModel))
	assert.Less(t, time.Since(start), 1900*time.Millisecond)
}

// Con menos de minFallbackTime por delante no se prueba el respaldo.
func TestNoFallbackWithoutTimeLeft(t *testing.T) {
	fake := newTwoModelGemini(t, failing(http.StatusServiceUnavailable), ok())
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()

	_, err := fake.assistant(t, testFallbackModel).ImproveWriting(ctx, testDraft)

	require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
	assert.Zero(t, fake.hitsOf(testFallbackModel))
}

// La moderación comparte el adaptador y, con él, el respaldo.
func TestModerationUsesTheFallback(t *testing.T) {
	fake := newTwoModelGemini(t, failing(http.StatusServiceUnavailable),
		modelScript{steps: []step{{status: http.StatusOK, fixture: "moderation_ok.json"}}})

	result, err := fake.assistant(t, testFallbackModel).Classify(t.Context(), domain.CommentForModeration{PostTitle: "Hola", Name: "Ana", Content: "Buen post"})

	require.NoError(t, err)
	assert.NotEmpty(t, result.Verdict)
	assert.Equal(t, 1, fake.hitsOf(testFallbackModel))
}
