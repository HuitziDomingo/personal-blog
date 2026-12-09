package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/mcp"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// Dobles de prueba escritos a mano (ADR-015). El modelo es un guion; las
// herramientas son el servidor MCP real del blog sobre posts en memoria,
// conectado por el mismo transporte en memoria que en producción.

const (
	testModel    = "gemini-primary"
	testFallback = "gemini-fallback"
)

// fakeClock es el reloj del presupuesto de tiempo: avanza solo cuando el
// guion lo dice.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

// turn es una respuesta del guion: una respuesta o un error, y cuánto avanza
// el reloj mientras «piensa» el modelo.
type turn struct {
	response *genai.GenerateContentResponse
	err      error
	advance  time.Duration
}

// recorded es lo que el modelo falso recibió en una llamada.
type recorded struct {
	model         string
	singleAttempt bool
	contents      []*genai.Content
	mode          genai.FunctionCallingConfigMode
	allowed       []string
	declared      []string
	maxOutput     int32
	timeout       time.Duration
	config        *genai.GenerateContentConfig
}

// scriptedModel responde con el guion en orden. Si next no es nil, genera la
// vuelta i cuando el guion se acaba.
type scriptedModel struct {
	t      *testing.T
	clock  *fakeClock
	script []turn
	next   func(i int) turn

	mu       sync.Mutex
	requests []recorded
}

func (m *scriptedModel) Generate(ctx context.Context, req ModelRequest) (*genai.GenerateContentResponse, error) {
	m.mu.Lock()
	i := len(m.requests)
	rec := recorded{
		model:         req.Model,
		singleAttempt: req.SingleAttempt,
		// Una copia del slice: el orquestador sigue agregando al suyo.
		contents:  slices.Clone(req.Contents),
		config:    req.Config,
		maxOutput: req.Config.MaxOutputTokens,
	}
	if deadline, ok := ctx.Deadline(); ok {
		rec.timeout = time.Until(deadline)
	}
	if tc := req.Config.ToolConfig; tc != nil && tc.FunctionCallingConfig != nil {
		rec.mode = tc.FunctionCallingConfig.Mode
		rec.allowed = tc.FunctionCallingConfig.AllowedFunctionNames
	}
	for _, tool := range req.Config.Tools {
		for _, declaration := range tool.FunctionDeclarations {
			rec.declared = append(rec.declared, declaration.Name)
		}
	}
	m.requests = append(m.requests, rec)
	m.mu.Unlock()

	var current turn
	switch {
	case i < len(m.script):
		current = m.script[i]
	case m.next != nil:
		current = m.next(i)
	default:
		m.t.Errorf("unexpected model call %d: the script has %d turns", i+1, len(m.script))

		return nil, errors.New("script exhausted")
	}

	if m.clock != nil {
		m.clock.Advance(current.advance)
	}

	return current.response, current.err
}

func (m *scriptedModel) calls() []recorded {
	m.mu.Lock()
	defer m.mu.Unlock()

	return slices.Clone(m.requests)
}

// usage son los tokens de una respuesta del guion.
type usage struct {
	prompt, candidates, thoughts int32
}

var smallUsage = usage{prompt: 1000, candidates: 100, thoughts: 50}

// callN es una petición de función con id, como las de Gemini 3.
func callN(id, name string, args map[string]any) *genai.FunctionCall {
	return &genai.FunctionCall{ID: id, Name: name, Args: args}
}

// toolCalls responde con peticiones de funciones. La primera parte lleva una
// firma de pensamiento, como en Gemini 3.
func toolCalls(u usage, calls ...*genai.FunctionCall) *genai.GenerateContentResponse {
	parts := make([]*genai.Part, 0, len(calls))
	for i, call := range calls {
		part := &genai.Part{FunctionCall: call}
		if i == 0 {
			part.ThoughtSignature = []byte("signature-" + call.ID)
		}
		parts = append(parts, part)
	}

	return response(u, genai.FinishReasonStop, parts...)
}

// final responde con texto (la propuesta).
func final(u usage, text string) *genai.GenerateContentResponse {
	return response(u, genai.FinishReasonStop, &genai.Part{Text: text})
}

func response(u usage, reason genai.FinishReason, parts ...*genai.Part) *genai.GenerateContentResponse {
	return &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{{
			Content:      &genai.Content{Role: genai.RoleModel, Parts: parts},
			FinishReason: reason,
		}},
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
			PromptTokenCount:     u.prompt,
			CandidatesTokenCount: u.candidates,
			ThoughtsTokenCount:   u.thoughts,
		},
	}
}

const emptyProposal = `{"summary":"Sin cambios.","suggestions":[]}`

// fakePosts son los posts publicados del servidor MCP de prueba. Cuenta las
// lecturas para comprobar qué herramientas se ejecutaron.
type fakePosts struct {
	posts []*domain.Post

	mu    sync.Mutex
	reads int
}

func (f *fakePosts) ListPublished(_ context.Context, _ string, limit, offset int) (service.PostPage, error) {
	f.count()

	return service.PostPage{Posts: f.posts, Total: int64(len(f.posts)), Limit: limit, Offset: offset}, nil
}

func (f *fakePosts) GetPublished(_ context.Context, slug string) (*domain.Post, error) {
	f.count()
	for _, post := range f.posts {
		if post.Slug == slug {
			return post, nil
		}
	}

	return nil, domain.ErrNotFound
}

func (f *fakePosts) SearchPublished(_ context.Context, query string, _ int) ([]*domain.Post, error) {
	f.count()
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("search: %w: query must have 1 to 200 characters", domain.ErrInvalidInput)
	}

	out := []*domain.Post{}
	for _, post := range f.posts {
		if strings.Contains(strings.ToLower(post.Title+" "+post.Content), strings.ToLower(query)) {
			out = append(out, post)
		}
	}

	return out, nil
}

func (f *fakePosts) count() {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.reads++
}

func (f *fakePosts) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.reads
}

func samplePosts() []*domain.Post {
	published := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	return []*domain.Post{
		{
			Slug: "mcp-en-go", Title: "Un servidor MCP en Go", Excerpt: "Herramientas de solo lectura con el SDK oficial.",
			Tags: []string{"mcp", "go"}, Content: "# Un servidor MCP en Go\n\nEl protocolo MCP publica herramientas.",
			Status: domain.PostStatusPublished, PublishedAt: &published,
		},
		{
			Slug: "rag-con-gemini", Title: "RAG con Gemini", Excerpt: "Embeddings y búsqueda coseno.",
			Tags: []string{"rag"}, Content: "# RAG con Gemini\n\n" + strings.Repeat("Un párrafo largo sobre embeddings y MCP. ", 600),
			Status: domain.PostStatusPublished, PublishedAt: &published,
		},
	}
}

var testDraft = domain.AgentDraft{
	Slug:    "agentes-con-mcp",
	Title:   "Agentes con MCP",
	Excerpt: "Cómo un agente usa herramientas.",
	Tags:    []string{"mcp"},
	Content: "# Agentes con MCP\n\nUn agente usa herramientas del protocolo MCP para leer posts.",
}

// testRequest es la ejecución de prueba: testDraft lanzado por un usuario
// sobre un post.
var testRequest = RunRequest{PostID: "post-1", UserID: "user-1", Draft: testDraft}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// blogTools conecta el servidor MCP real del blog, sin propose_cover_idea.
func blogTools(t *testing.T, posts *fakePosts) *MCPTools {
	t.Helper()

	server := mcp.NewServer(posts, service.NewTextRelatedPosts(posts, discardLogger()), "test", discardLogger())
	tools, err := ConnectMCP(t.Context(), server, "test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = tools.Close() })

	return tools
}

// newRun arma un orquestador con el reloj falso y el presupuesto por
// defecto, salvo lo que cambie configure.
func newRun(t *testing.T, model *scriptedModel, tools Tools, configure func(*Config)) *Orchestrator {
	t.Helper()

	if model.clock == nil {
		model.clock = newFakeClock()
	}
	model.t = t

	cfg := Config{Model: testModel, Budget: DefaultBudget(), Now: model.clock.Now, Logger: discardLogger()}
	if configure != nil {
		configure(&cfg)
	}

	orchestrator, err := New(model, tools, cfg)
	require.NoError(t, err)

	return orchestrator
}

// functionResponses son las respuestas de funciones de un Content del
// usuario, por id.
func functionResponses(t *testing.T, content *genai.Content) map[string]*genai.FunctionResponse {
	t.Helper()

	require.Equal(t, genai.RoleUser, content.Role)
	out := map[string]*genai.FunctionResponse{}
	for _, part := range content.Parts {
		if part.FunctionResponse != nil {
			out[part.FunctionResponse.ID] = part.FunctionResponse
		}
	}

	return out
}

func toolSteps(run domain.AgentRun) []domain.AgentStep {
	var steps []domain.AgentStep
	for _, step := range run.Steps {
		if step.Kind == domain.AgentStepTool {
			steps = append(steps, step)
		}
	}

	return steps
}
