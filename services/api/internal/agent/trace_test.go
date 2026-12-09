package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// fakeRecorder es un Recorder en memoria escrito a mano (ADR-015). Guarda lo
// que quedaría en agent_runs después de cada escritura, el orden de las
// llamadas y si el contexto de cada escritura ya estaba cancelado.
type fakeRecorder struct {
	createErr error
	appendErr error
	finishErr error

	mu        sync.Mutex
	calls     []string
	stored    domain.AgentRun
	cancelled []bool
}

func (f *fakeRecorder) Create(ctx context.Context, run *domain.AgentRun) error {
	f.note(ctx, "create")
	if f.createErr != nil {
		return f.createErr
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	run.ID = "run-1"
	f.stored = *run
	f.stored.Steps = nil

	return nil
}

func (f *fakeRecorder) AppendStep(ctx context.Context, runID string, step domain.AgentStep) error {
	f.note(ctx, fmt.Sprintf("append %s %d", runID, step.Number))
	if f.appendErr != nil {
		return f.appendErr
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.stored.Steps = append(f.stored.Steps, step)

	return nil
}

func (f *fakeRecorder) Finish(ctx context.Context, run *domain.AgentRun) error {
	f.note(ctx, "finish "+run.ID)
	if f.finishErr != nil {
		return f.finishErr
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.stored = *run
	f.stored.Steps = slices.Clone(run.Steps)

	return nil
}

func (f *fakeRecorder) note(ctx context.Context, call string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, call)
	f.cancelled = append(f.cancelled, ctx.Err() != nil)
}

func (f *fakeRecorder) snapshot() (domain.AgentRun, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	run := f.stored
	run.Steps = slices.Clone(f.stored.Steps)

	return run, slices.Clone(f.calls)
}

// jsonLogger escribe el log como JSON en un buffer para leerlo línea por
// línea.
func jsonLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer

	return slog.New(slog.NewJSONHandler(&buf, nil)), &buf
}

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()

	var lines []map[string]any
	for line := range strings.Lines(buf.String()) {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		lines = append(lines, entry)
	}

	return lines
}

func withRecorder(recorder Recorder, logger *slog.Logger) func(*Config) {
	return func(cfg *Config) {
		cfg.Recorder = recorder
		if logger != nil {
			cfg.Logger = logger
		}
	}
}

func TestRecorderGetsEachStepInOrder(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage,
			callN("c1", "find_related_posts", map[string]any{"query": "MCP"}),
			callN("c2", "get_post", map[string]any{"slug": "mcp-en-go"}),
		)},
		{response: final(smallUsage, `{"summary":"Un enlace.","suggestions":[
			{"kind":"internal_link","reason":"Relacionado.","slug":"mcp-en-go","anchorText":"protocolo MCP"}]}`)},
	}}
	recorder := &fakeRecorder{}

	run, err := newRun(t, model, blogTools(t, posts), withRecorder(recorder, nil)).Run(t.Context(), testRequest)

	require.NoError(t, err)
	stored, calls := recorder.snapshot()
	assert.Equal(t, []string{"create", "append run-1 1", "append run-1 2", "append run-1 3", "append run-1 4", "finish run-1"}, calls)
	assert.Equal(t, "run-1", run.ID)
	assert.Equal(t, run, stored, "el estado final guardado es la ejecución devuelta")
	assert.Equal(t, "post-1", stored.PostID)
	assert.Equal(t, "user-1", stored.UserID)
	assert.Equal(t, domain.AgentRunDone, stored.Status)
	assert.Equal(t, run.StartedAt.Add(domain.AgentRunRetention), stored.ExpiresAt)
	require.Len(t, stored.Suggestions, 1)

	kinds := make([]domain.AgentStepKind, 0, len(stored.Steps))
	for i, step := range stored.Steps {
		assert.Equal(t, i+1, step.Number)
		kinds = append(kinds, step.Kind)
	}
	assert.Equal(t, []domain.AgentStepKind{domain.AgentStepModel, domain.AgentStepTool, domain.AgentStepTool, domain.AgentStepModel}, kinds)
}

func TestRecorderKeepsAnInterruptedRun(t *testing.T) {
	// El proceso muere antes de guardar el estado final (aquí, Finish falla):
	// lo guardado queda en running con los pasos hasta donde llegó.
	posts := &fakePosts{posts: samplePosts()}
	unavailable := fmt.Errorf("%w: gemini responded 503 UNAVAILABLE", domain.ErrProviderUnavailable)
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage, callN("c1", "get_post", map[string]any{"slug": "mcp-en-go"}))},
		{err: unavailable},
	}}
	recorder := &fakeRecorder{finishErr: errors.New("mongo is down")}

	run, err := newRun(t, model, blogTools(t, posts), withRecorder(recorder, nil)).Run(t.Context(), testRequest)

	require.ErrorIs(t, err, domain.ErrProviderUnavailable)
	require.ErrorContains(t, err, "finish run: mongo is down")
	assert.Equal(t, domain.AgentRunProviderUnavailable, run.Status, "la ejecución devuelta conserva su estado real")

	stored, _ := recorder.snapshot()
	assert.Equal(t, domain.AgentRunRunning, stored.Status)
	require.Len(t, stored.Steps, 3, "modelo, herramienta y el modelo que falló")
	assert.Equal(t, "get_post", stored.Steps[1].Tool)
	assert.Contains(t, stored.Steps[2].Error, "503")
}

func TestRecorderFinishSurvivesACancelledRun(t *testing.T) {
	// El cliente se va a mitad de la llamada: la ejecución termina, pero las
	// escrituras de la traza no heredan la cancelación.
	ctx, cancel := context.WithCancel(t.Context())
	model := cancellingModel{cancel: cancel}
	recorder := &fakeRecorder{}
	orchestrator := newRun(t, &scriptedModel{}, blogTools(t, &fakePosts{}), withRecorder(recorder, nil))
	orchestrator.model = model

	run, err := orchestrator.Run(ctx, testRequest)

	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, domain.AgentRunFailed, run.Status)
	stored, calls := recorder.snapshot()
	assert.Equal(t, []string{"create", "append run-1 1", "finish run-1"}, calls)
	assert.Equal(t, domain.AgentRunFailed, stored.Status)
	assert.NotContains(t, recorder.cancelled, true, "ninguna escritura recibió un contexto cancelado")
}

// cancellingModel cancela la ejecución mientras «piensa».
type cancellingModel struct {
	cancel context.CancelFunc
}

func (m cancellingModel) Generate(ctx context.Context, _ ModelRequest) (*genai.GenerateContentResponse, error) {
	m.cancel()

	return nil, ctx.Err()
}

func TestRecorderCreateFailureSpendsNoQuota(t *testing.T) {
	model := &scriptedModel{}
	recorder := &fakeRecorder{createErr: errors.New("mongo is down")}

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), withRecorder(recorder, nil)).Run(t.Context(), testRequest)

	require.ErrorContains(t, err, "create run: mongo is down")
	assert.Equal(t, domain.AgentRunFailed, run.Status)
	assert.Empty(t, model.calls(), "sin traza no se llama al modelo")
	_, calls := recorder.snapshot()
	assert.Equal(t, []string{"create"}, calls)
}

func TestRecorderAppendFailureDoesNotStopTheRun(t *testing.T) {
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage, callN("c1", "review_style_seo", map[string]any{"title": "Agentes", "content": "Texto."}))},
		{response: final(smallUsage, emptyProposal)},
	}}
	recorder := &fakeRecorder{appendErr: errors.New("write conflict")}
	logger, buf := jsonLogger()

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), withRecorder(recorder, logger)).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunDone, run.Status)
	stored, _ := recorder.snapshot()
	assert.Len(t, stored.Steps, 3, "el estado final lleva la traza completa")

	warnings := 0
	for _, line := range logLines(t, buf) {
		if line["msg"] == "agent step not recorded" {
			warnings++
		}
	}
	assert.Equal(t, 3, warnings)
}

func TestWithoutRecorderNothingIsStored(t *testing.T) {
	model := &scriptedModel{script: []turn{{response: final(smallUsage, emptyProposal)}}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Empty(t, run.ID)
	assert.Equal(t, domain.AgentRunDone, run.Status)
}

func TestTraceIsTruncated(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	longQuery := strings.Repeat("agentes ", 150)
	decision := strings.Repeat("Busco relacionados. ", 60)
	first := toolCalls(smallUsage,
		callN("c1", "get_post", map[string]any{"slug": "rag-con-gemini"}),
		callN("c2", "find_related_posts", map[string]any{"query": longQuery}),
	)
	first.Candidates[0].Content.Parts = append([]*genai.Part{
		{Text: "razonamiento interno que no se guarda", Thought: true},
		{Text: decision},
	}, first.Candidates[0].Content.Parts...)
	model := &scriptedModel{script: []turn{
		{response: first},
		{response: final(smallUsage, emptyProposal)},
	}}
	recorder := &fakeRecorder{}

	_, err := newRun(t, model, blogTools(t, posts), withRecorder(recorder, nil)).Run(t.Context(), testRequest)

	require.NoError(t, err)
	stored, _ := recorder.snapshot()
	require.Len(t, stored.Steps, 4)

	modelStep := stored.Steps[0]
	assert.Equal(t, clip(decision, maxTraceText), modelStep.Decision)
	assert.NotContains(t, modelStep.Decision, "razonamiento interno")

	// get_post: el resumen dice el tamaño, cuántos resultados y el slug, sin
	// una sola línea del post.
	getPost := stored.Steps[1]
	full := posts.posts[1].Content
	assert.Greater(t, getPost.ResultBytes, len(full))
	assert.Regexp(t, `^\d+ bytes; 1 results; slugs: rag-con-gemini$`, getPost.Result)
	assert.NotContains(t, getPost.Result, "embeddings")
	assert.True(t, getPost.Truncated)

	// find_related_posts: los argumentos se recortan a 500 caracteres.
	related := stored.Steps[2]
	assert.Equal(t, maxTraceText+1, len([]rune(related.Args)), "500 runas y la elipsis")
	assert.True(t, strings.HasSuffix(related.Args, "…"))
	assert.NotEmpty(t, related.Error, "la consulta pasa del tope de 200")
}

func TestResultSummary(t *testing.T) {
	t.Run("con count y slugs", func(t *testing.T) {
		text := `{"mode":"text","posts":[{"slug":"a","title":"A"},{"slug":"b","title":"B"},{"slug":"a"}],"count":3}`

		assert.Equal(t, fmt.Sprintf("%d bytes; 3 results; slugs: a, b", len(text)), resultSummary(text))
	})

	t.Run("una lista", func(t *testing.T) {
		assert.Equal(t, "5 bytes; 2 results", resultSummary("[1,2]"))
	})

	t.Run("texto que no es JSON", func(t *testing.T) {
		assert.Equal(t, "14 bytes", resultSummary("post not found"))
	})

	t.Run("se recorta a 500", func(t *testing.T) {
		var b strings.Builder
		b.WriteString(`{"posts":[`)
		for i := range 100 {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"slug":"un-slug-largo-numero-%d"}`, i)
		}
		b.WriteString(`],"count":100}`)

		summary := resultSummary(b.String())
		assert.Equal(t, maxTraceText+1, len([]rune(summary)))
	})
}

func TestLogsHaveOneLinePerStepWithoutContent(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	hiddenQuery := "consulta-que-no-va-al-log"
	decision := "decision-visible-que-no-va-al-log"
	first := toolCalls(smallUsage,
		callN("c1", "find_related_posts", map[string]any{"query": hiddenQuery}),
		callN("c2", "get_post", map[string]any{"slug": "mcp-en-go"}),
		callN("c3", "list_posts", map[string]any{}),
	)
	first.Candidates[0].Content.Parts = append([]*genai.Part{{Text: decision}}, first.Candidates[0].Content.Parts...)
	model := &scriptedModel{script: []turn{
		{response: first},
		{response: final(smallUsage, `{"summary":"resumen-que-no-va-al-log","suggestions":[]}`)},
	}}
	logger, buf := jsonLogger()

	run, err := newRun(t, model, blogTools(t, posts), withRecorder(&fakeRecorder{}, logger)).Run(t.Context(), testRequest)

	require.NoError(t, err)
	raw := buf.String()
	for _, content := range []string{
		testDraft.Content, testDraft.Title, hiddenQuery, decision, "resumen-que-no-va-al-log",
		posts.posts[0].Content, posts.posts[0].Title, "mcp-en-go",
	} {
		assert.NotContains(t, raw, content)
	}

	lines := logLines(t, buf)
	require.Len(t, lines, len(run.Steps)+1, "una línea por paso y otra por ejecución")

	for i, line := range lines[:len(run.Steps)] {
		step := run.Steps[i]
		assert.Equal(t, "agent step", line["msg"])
		assert.Equal(t, "run-1", line["run_id"])
		assert.EqualValues(t, step.Number, line["step"])
		assert.Equal(t, string(step.Kind), line["kind"])
		assert.Equal(t, testModel, line["model"])
		assert.Contains(t, line, "latency_ms")
		assert.Contains(t, line, "outcome")
		if step.Kind == domain.AgentStepModel {
			assert.EqualValues(t, smallUsage.prompt, line["input_tokens"])
			assert.EqualValues(t, smallUsage.candidates+smallUsage.thoughts, line["output_tokens"])
		} else {
			assert.Equal(t, step.Tool, line["tool"])
		}
	}

	assert.Equal(t, "ok", lines[1]["outcome"])
	assert.Equal(t, "rejected", lines[3]["outcome"], "list_posts no está permitida")
	assert.Equal(t, "WARN", lines[3]["level"])

	last := lines[len(lines)-1]
	assert.Equal(t, "agent run", last["msg"])
	assert.Equal(t, "done", last["status"])
	assert.Equal(t, "post-1", last["post_id"])
	assert.EqualValues(t, 3, last["tool_calls"])
}
