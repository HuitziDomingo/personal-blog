//go:build gemini_live

package agent_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/assistant/gemini"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/mcp"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// TestAgentTraceAgainstGemini corre UNA ejecución del agente contra Gemini
// real y la imprime paso a paso, para estudiar el ciclo. Nunca corre en CI:
// necesita el build tag gemini_live y GEMINI_API_KEY. Lo normal es correrlo
// con `make api-agent-trace`, que carga la key de .env sin imprimirla.
//
// Gasta como mucho AGENT_LIVE_MAX_CALLS peticiones HTTP a Gemini (3 por
// defecto), reintentos incluidos: un transporte las cuenta y rechaza las que
// sobran. Para que quepan, el presupuesto baja a 2 vueltas más el cierre.
// Las herramientas son el servidor MCP real del blog sobre tres posts en
// memoria, sin MongoDB ni propose_cover_idea (que gastaría otra llamada).
// AGENT_LIVE_MODEL cambia el modelo (por defecto GEMINI_MODEL).
func TestAgentTraceAgainstGemini(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Fatal("GEMINI_API_KEY is not set: run `make api-agent-trace`, which loads it from .env")
	}

	modelName := os.Getenv("AGENT_LIVE_MODEL")
	if modelName == "" {
		modelName = os.Getenv("GEMINI_MODEL")
	}
	require.NotEmpty(t, modelName, "set AGENT_LIVE_MODEL or GEMINI_MODEL")

	maxCalls := int32(3)
	if value := os.Getenv("AGENT_LIVE_MAX_CALLS"); value != "" {
		n, err := strconv.ParseInt(value, 10, 32)
		require.NoError(t, err)
		maxCalls = int32(n)
	}

	maxTurns := 2
	if value := os.Getenv("AGENT_LIVE_MAX_TURNS"); value != "" {
		n, err := strconv.Atoi(value)
		require.NoError(t, err)
		maxTurns = n
	}

	counter := &countingTransport{base: http.DefaultTransport, limit: maxCalls}
	model, err := gemini.NewAgentModel(t.Context(), gemini.AgentModelConfig{
		APIKey:     key,
		HTTPClient: &http.Client{Transport: counter},
	})
	require.NoError(t, err)

	posts := &livePosts{posts: livePublishedPosts()}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := mcp.NewServer(posts, service.NewTextRelatedPosts(posts, logger), "live", logger)
	tools, err := agent.ConnectMCP(t.Context(), server, "live")
	require.NoError(t, err)
	t.Cleanup(func() { _ = tools.Close() })

	budget := agent.DefaultBudget()
	budget.MaxTurns = maxTurns

	recorder := &recordingModel{next: model}
	orchestrator, err := agent.New(recorder, tools, agent.Config{Model: modelName, Budget: budget})
	require.NoError(t, err)

	run, runErr := orchestrator.Run(t.Context(), agent.RunRequest{Draft: liveDraft})

	fmt.Printf("\n=== Peticiones HTTP a Gemini: %d (tope %d)\n", counter.calls.Load(), maxCalls)
	fmt.Println("\n=== Llamadas al modelo")
	for _, line := range recorder.lines {
		fmt.Println(line)
	}

	fmt.Println("\n=== Traza (domain.AgentRun)")
	out, err := json.MarshalIndent(run, "", "  ")
	require.NoError(t, err)
	fmt.Println(string(out))

	if runErr != nil {
		t.Logf("run error: %v", runErr)
	}
}

// countingTransport cuenta las peticiones HTTP reales y rechaza las que pasan
// del tope, sin llegar a la red.
type countingTransport struct {
	base  http.RoundTripper
	limit int32
	calls atomic.Int32
}

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if c.calls.Add(1) > c.limit {
		return nil, errors.New("live test: request limit reached, not sent")
	}

	resp, err := c.base.RoundTrip(req)
	if err != nil || resp.StatusCode < http.StatusBadRequest {
		return resp, err
	}

	// Solo en esta prueba local: el mensaje de error de Gemini explica un
	// 400 (validación de la petición). La API nunca lo registra.
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	_ = resp.Body.Close()
	if readErr == nil {
		fmt.Printf("\n=== Gemini respondió %d: %s\n", resp.StatusCode, clipText(string(raw), 2000))
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))

	return resp, nil
}

// recordingModel describe cada llamada: qué se mandó y qué volvió. Solo
// estructura y tamaños, para estudiar el ciclo.
type recordingModel struct {
	next  agent.Model
	lines []string
}

func (r *recordingModel) Generate(ctx context.Context, req agent.ModelRequest) (*genai.GenerateContentResponse, error) {
	mode := genai.FunctionCallingConfigMode("(sin herramientas)")
	var allowed []string
	if tc := req.Config.ToolConfig; tc != nil && tc.FunctionCallingConfig != nil {
		mode = tc.FunctionCallingConfig.Mode
		allowed = tc.FunctionCallingConfig.AllowedFunctionNames
	}

	sent := make([]string, 0, len(req.Contents))
	for _, content := range req.Contents {
		sent = append(sent, describe(content))
	}

	started := time.Now()
	response, err := r.next.Generate(ctx, req)
	latency := time.Since(started).Round(time.Millisecond)

	line := fmt.Sprintf("--- llamada %d · modelo %s · modo %s · permitidas %v · maxOutputTokens %d\n    historial enviado (%d contents): %s",
		len(r.lines)+1, req.Model, mode, allowed, req.Config.MaxOutputTokens, len(req.Contents), strings.Join(sent, " | "))
	if err != nil {
		r.lines = append(r.lines, line+fmt.Sprintf("\n    ERROR tras %s: %v", latency, err))

		return nil, err
	}

	candidate := response.Candidates[0]
	usage := response.UsageMetadata
	line += fmt.Sprintf("\n    respuesta en %s · finishReason %s · tokens: prompt %d, candidates %d, thoughts %d\n    content del modelo: %s",
		latency, candidate.FinishReason, usage.PromptTokenCount, usage.CandidatesTokenCount, usage.ThoughtsTokenCount, describe(candidate.Content))
	for _, part := range candidate.Content.Parts {
		switch {
		case part.FunctionCall != nil:
			args, _ := json.Marshal(part.FunctionCall.Args)
			line += fmt.Sprintf("\n      functionCall id=%q %s(%s)", part.FunctionCall.ID, part.FunctionCall.Name, clipText(string(args), 300))
		case part.Text != "" && !part.Thought:
			line += fmt.Sprintf("\n      text: %s", clipText(part.Text, 1500))
		}
	}
	r.lines = append(r.lines, line)

	return response, nil
}

func describe(content *genai.Content) string {
	if content == nil {
		return "(nil)"
	}

	kinds := make([]string, 0, len(content.Parts))
	for _, part := range content.Parts {
		switch {
		case part.FunctionCall != nil:
			kinds = append(kinds, "functionCall:"+part.FunctionCall.Name+signature(part))
		case part.FunctionResponse != nil:
			raw, _ := json.Marshal(part.FunctionResponse.Response)
			kinds = append(kinds, fmt.Sprintf("functionResponse:%s(%d B)", part.FunctionResponse.Name, len(raw)))
		case part.Thought:
			kinds = append(kinds, "thought"+signature(part))
		default:
			kinds = append(kinds, fmt.Sprintf("text(%d B)%s", len(part.Text), signature(part)))
		}
	}

	return content.Role + "[" + strings.Join(kinds, ", ") + "]"
}

func signature(part *genai.Part) string {
	if len(part.ThoughtSignature) == 0 {
		return ""
	}

	return fmt.Sprintf("+firma(%d B)", len(part.ThoughtSignature))
}

func clipText(text string, n int) string {
	if len(text) <= n {
		return text
	}

	return text[:n] + "…"
}

type livePosts struct {
	posts []*domain.Post
}

func (p *livePosts) ListPublished(_ context.Context, _ string, limit, offset int) (service.PostPage, error) {
	return service.PostPage{Posts: p.posts, Total: int64(len(p.posts)), Limit: limit, Offset: offset}, nil
}

func (p *livePosts) GetPublished(_ context.Context, slug string) (*domain.Post, error) {
	for _, post := range p.posts {
		if post.Slug == slug {
			return post, nil
		}
	}

	return nil, domain.ErrNotFound
}

func (p *livePosts) SearchPublished(_ context.Context, query string, _ int) ([]*domain.Post, error) {
	out := []*domain.Post{}
	for _, post := range p.posts {
		haystack := strings.ToLower(post.Title + " " + post.Excerpt + " " + post.Content + " " + strings.Join(post.Tags, " "))
		if strings.Contains(haystack, strings.ToLower(strings.TrimSpace(query))) {
			out = append(out, post)
		}
	}

	return out, nil
}

func livePublishedPosts() []*domain.Post {
	published := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	post := func(slug, title, excerpt string, tags []string, content string) *domain.Post {
		return &domain.Post{
			Slug: slug, Title: title, Excerpt: excerpt, Tags: tags, Content: content,
			Status: domain.PostStatusPublished, PublishedAt: &published,
		}
	}

	return []*domain.Post{
		post("servidor-mcp-en-go", "Un servidor MCP de solo lectura en Go",
			"Cómo publicar los posts del blog como herramientas MCP con el SDK oficial de Go.",
			[]string{"mcp", "go"},
			"# Un servidor MCP de solo lectura en Go\n\nEl Model Context Protocol (MCP) publica herramientas que cualquier cliente de IA puede descubrir con tools/list y llamar con tools/call.\n\n## Herramientas\n\nlist_posts, get_post y search_posts leen posts publicados. Ninguna escribe.\n\n## Anotaciones\n\nCada herramienta lleva ReadOnlyHint para que el cliente sepa que no cambia nada."),
		post("rag-con-gemini", "RAG con embeddings de Gemini",
			"Indexar los posts por secciones y buscar por similitud coseno en memoria.",
			[]string{"rag", "gemini"},
			"# RAG con embeddings de Gemini\n\nEl índice guarda un vector por sección de cada post. La búsqueda calcula la similitud coseno en memoria.\n\n## Cuándo reindexar\n\nAl publicar o editar un post."),
		post("reintentos-y-respaldo", "Reintentos y modelo de respaldo con Gemini",
			"Qué hacer cuando el modelo responde 503 y cuándo no reintentar un 429.",
			[]string{"gemini", "go"},
			"# Reintentos y modelo de respaldo con Gemini\n\nUn 503 se reintenta dos veces con jitter. Un 429 nunca: es cuota agotada. Si el principal sigue saturado, se prueba una vez el modelo de respaldo."),
	}
}

// liveDraft es un borrador con defectos a propósito: un título largo, un
// párrafo sin enlaces que podría enlazar a posts publicados y una imagen sin
// texto alternativo.
var liveDraft = domain.AgentDraft{
	Slug:    "agente-editorial-con-mcp",
	Title:   "Cómo construí un agente editorial en Go que usa herramientas MCP y Gemini para revisar mis borradores",
	Excerpt: "",
	Tags:    []string{"agentes", "mcp", "gemini"},
	Content: "# Un agente editorial en Go\n\nEl agente revisa un borrador y propone mejoras. Usa las herramientas del servidor MCP del blog y el tool calling de Gemini.\n\n![](/img/ciclo-react.png)\n\n## El ciclo\n\nEn cada vuelta el modelo decide si pide una herramienta o responde. El orquestador valida cada petición, ejecuta las válidas y devuelve el resultado. Cuando el modelo responde 503 se aplican los reintentos, y si se acaba el presupuesto hay un turno de cierre sin herramientas.",
}
