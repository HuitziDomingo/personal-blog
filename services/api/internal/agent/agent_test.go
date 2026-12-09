package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

func TestRunHappyPath(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	first := toolCalls(smallUsage,
		callN("c1", "find_related_posts", map[string]any{"query": "MCP", "excludeSlug": "agentes-con-mcp"}),
		callN("c2", "review_style_seo", map[string]any{"title": testDraft.Title, "content": testDraft.Content}),
	)
	proposalJSON := `{"summary":"Dos mejoras.","suggestions":[
		{"kind":"internal_link","reason":"Explica el servidor.","slug":"mcp-en-go","anchorText":"protocolo MCP"},
		{"kind":"internal_link","reason":"Inventado.","slug":"no-existe","anchorText":"protocolo MCP"},
		{"kind":"style_seo","reason":"Más claro.","before":"para leer posts","after":"para leer los posts publicados"},
		{"kind":"cover_idea","reason":"Portada.","subject":"a robot reading a map","alt":"Un robot lee un mapa"}
	]}`
	model := &scriptedModel{script: []turn{
		{response: first},
		{response: final(smallUsage, proposalJSON)},
	}}

	run, err := newRun(t, model, blogTools(t, posts), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunDone, run.Status)
	assert.Empty(t, run.CutReason)
	assert.Equal(t, testModel, run.Model)
	assert.Equal(t, "Dos mejoras.", run.Summary)
	require.Len(t, run.Suggestions, 3)
	assert.Equal(t, "mcp-en-go", run.Suggestions[0].Slug)
	require.Len(t, run.Discarded, 1)
	assert.Equal(t, "slug was not returned by any tool in this run", run.Discarded[0].Reason)
	assert.Equal(t, domain.AgentUsage{Turns: 2, ToolCalls: 2, InputTokens: 2000, OutputTokens: 300}, run.Usage)
	require.Len(t, run.Steps, 4, "modelo, dos herramientas, modelo")
	assert.Equal(t, 2, run.Steps[0].FunctionCalls)
	assert.Equal(t, "find_related_posts", run.Steps[1].Tool)
	assert.Contains(t, run.Steps[1].Result, "mcp-en-go")

	calls := model.calls()
	require.Len(t, calls, 2)

	// Primera llamada: modo AUTO y solo las herramientas permitidas que el
	// servidor publica, sin AllowedFunctionNames (la API lo rechaza con AUTO),
	// y el borrador como datos en el mensaje del usuario, nunca en las
	// instrucciones.
	assert.Equal(t, genai.FunctionCallingConfigModeAuto, calls[0].mode)
	assert.Empty(t, calls[0].allowed)
	assert.Equal(t, []string{"find_related_posts", "get_post", "review_style_seo"}, calls[0].declared)
	assert.Equal(t, "application/json", calls[0].config.ResponseMIMEType)
	assert.Equal(t, genai.ThinkingLevelLow, calls[0].config.ThinkingConfig.ThinkingLevel)
	require.Len(t, calls[0].contents, 1)
	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte(calls[0].contents[0].Parts[0].Text), &sent))
	assert.Equal(t, testDraft.Content, sent["content"])
	assert.NotContains(t, calls[0].config.SystemInstruction.Parts[0].Text, testDraft.Content)

	// Segunda llamada: el Content del modelo vuelve tal cual (el mismo
	// puntero, con su firma de pensamiento) y después las respuestas, con el
	// id de cada petición.
	require.Len(t, calls[1].contents, 3)
	assert.Same(t, first.Candidates[0].Content, calls[1].contents[1])
	assert.Equal(t, []byte("signature-c1"), calls[1].contents[1].Parts[0].ThoughtSignature)
	responses := functionResponses(t, calls[1].contents[2])
	require.Contains(t, responses, "c1")
	require.Contains(t, responses, "c2")
	assert.Equal(t, "find_related_posts", responses["c1"].Name)
	assert.Contains(t, responses["c1"].Response["output"], "mcp-en-go")
}

func TestModelCanAnswerWithoutTools(t *testing.T) {
	model := &scriptedModel{script: []turn{{response: final(smallUsage, emptyProposal)}}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunDone, run.Status)
	assert.Empty(t, run.Suggestions)
	assert.Equal(t, 1, run.Usage.Turns)
}

// assertClosingTurn comprueba que la última llamada fue el cierre: modo NONE,
// sin lista permitida, con el aviso en el mensaje del usuario.
func assertClosingTurn(t *testing.T, call recorded) {
	t.Helper()

	assert.Equal(t, genai.FunctionCallingConfigModeNone, call.mode)
	assert.Empty(t, call.allowed)
	last := call.contents[len(call.contents)-1]
	assert.Equal(t, genai.RoleUser, last.Role)
	assert.Equal(t, closingInstruction, last.Parts[len(last.Parts)-1].Text)
}

func TestCutByTurns(t *testing.T) {
	model := &scriptedModel{next: func(i int) turn {
		if i == 8 {
			return turn{response: final(smallUsage, emptyProposal)}
		}

		return turn{response: toolCalls(smallUsage, callN(fmt.Sprint(i), "find_related_posts", map[string]any{"query": fmt.Sprintf("tema %d", i)}))}
	}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, run.Status)
	assert.Equal(t, domain.AgentCutTurns, run.CutReason)
	calls := model.calls()
	require.Len(t, calls, 9, "8 vueltas y el cierre")
	assertClosingTurn(t, calls[8])
	assert.Equal(t, 9, run.Usage.Turns)
	assert.Equal(t, 8, run.Usage.ToolCalls)
	assert.True(t, run.Steps[len(run.Steps)-1].Closing)
}

func TestCutByToolCalls(t *testing.T) {
	model := &scriptedModel{next: func(i int) turn {
		if i == 3 {
			return turn{response: final(smallUsage, emptyProposal)}
		}

		calls := make([]*genai.FunctionCall, 0, 5)
		for j := range 5 {
			calls = append(calls, callN(fmt.Sprintf("%d-%d", i, j), "find_related_posts", map[string]any{"query": fmt.Sprintf("tema %d %d", i, j)}))
		}

		return turn{response: toolCalls(smallUsage, calls...)}
	}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentCutToolCalls, run.CutReason)
	assert.Equal(t, 12, run.Usage.ToolCalls)
	calls := model.calls()
	require.Len(t, calls, 4, "tres vueltas y el cierre")
	assertClosingTurn(t, calls[3])

	// En la tercera vuelta caben 2 de las 5: las otras 3 vuelven como error
	// para que el modelo sepa por qué no se ejecutaron.
	rejected := 0
	for _, step := range toolSteps(run) {
		if step.Rejected == "tool call budget exhausted" {
			rejected++
		}
	}
	assert.Equal(t, 3, rejected)
	responses := functionResponses(t, calls[3].contents[len(calls[3].contents)-1])
	assert.Len(t, responses, 5, "cada petición tiene su respuesta")
	assert.Contains(t, responses["2-4"].Response["error"], "budget")
}

func TestCutByInputTokens(t *testing.T) {
	model := &scriptedModel{script: []turn{
		{response: toolCalls(usage{prompt: 50_000, candidates: 100}, callN("c1", "get_post", map[string]any{"slug": "mcp-en-go"}))},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, run.Status)
	assert.Equal(t, domain.AgentCutInputTokens, run.CutReason)
	calls := model.calls()
	require.Len(t, calls, 2, "con 50 000 tokens, otra vuelta y el cierre no caben en 120 000")
	assertClosingTurn(t, calls[1])
}

func TestCutByOutputTokens(t *testing.T) {
	model := &scriptedModel{script: []turn{
		{response: toolCalls(usage{prompt: 1000, candidates: 500, thoughts: 14_000}, callN("c1", "get_post", map[string]any{"slug": "mcp-en-go"}))},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentCutOutputTokens, run.CutReason)
	calls := model.calls()
	require.Len(t, calls, 2)
	assert.Equal(t, int32(16_000-closingOutputReserve), calls[0].maxOutput, "cada vuelta guarda la reserva del cierre")
	assert.Equal(t, int32(16_000-14_500), calls[1].maxOutput, "el cierre usa lo que queda, sin pasarse")
	assertClosingTurn(t, calls[1])
}

func TestCutByTime(t *testing.T) {
	clock := newFakeClock()
	model := &scriptedModel{clock: clock, next: func(i int) turn {
		if i == 3 {
			return turn{response: final(smallUsage, emptyProposal)}
		}

		return turn{
			response: toolCalls(smallUsage, callN(fmt.Sprint(i), "find_related_posts", map[string]any{"query": fmt.Sprintf("tema %d", i)})),
			advance:  35 * time.Second,
		}
	}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentCutTime, run.CutReason)
	calls := model.calls()
	require.Len(t, calls, 4, "a los 105 s ya no cabe otra vuelta, pero sí el cierre")
	assertClosingTurn(t, calls[3])
	assert.Equal(t, 105*time.Second, run.Usage.Duration)
}

func TestCutByTimeWithoutRoomForTheClosingTurn(t *testing.T) {
	model := &scriptedModel{script: []turn{{
		response: toolCalls(smallUsage, callN("c1", "get_post", map[string]any{"slug": "mcp-en-go"})),
		advance:  118 * time.Second,
	}}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, run.Status)
	assert.Equal(t, domain.AgentCutTime, run.CutReason)
	assert.Len(t, model.calls(), 1, "sin tiempo, no hay cierre")
	assert.Empty(t, run.Suggestions)
	assert.Len(t, run.Steps, 2, "la traza queda completa")
}

func TestEachCallIsBoundedByTheCallTimeout(t *testing.T) {
	model := &scriptedModel{script: []turn{{response: final(smallUsage, emptyProposal)}}}

	_, err := newRun(t, model, blogTools(t, &fakePosts{}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.InDelta(t, defaultCallTimeout.Seconds(), model.calls()[0].timeout.Seconds(), 1)
}

func TestProviderUnavailable(t *testing.T) {
	unavailable := fmt.Errorf("%w: gemini responded 503 UNAVAILABLE", domain.ErrProviderUnavailable)

	t.Run("en la primera llamada sin respaldo", func(t *testing.T) {
		model := &scriptedModel{script: []turn{{err: unavailable}}}

		run, err := newRun(t, model, blogTools(t, &fakePosts{}), nil).Run(t.Context(), testRequest)

		require.ErrorIs(t, err, domain.ErrProviderUnavailable)
		assert.Equal(t, domain.AgentRunProviderUnavailable, run.Status)
		require.Len(t, run.Steps, 1)
		assert.Contains(t, run.Steps[0].Error, "503")
	})

	t.Run("a mitad del ciclo no cambia de modelo", func(t *testing.T) {
		model := &scriptedModel{script: []turn{
			{response: toolCalls(smallUsage, callN("c1", "get_post", map[string]any{"slug": "mcp-en-go"}))},
			{err: unavailable},
		}}

		run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), func(cfg *Config) {
			cfg.FallbackModel = testFallback
		}).Run(t.Context(), testRequest)

		require.ErrorIs(t, err, domain.ErrProviderUnavailable)
		assert.Equal(t, domain.AgentRunProviderUnavailable, run.Status)
		assert.Equal(t, testModel, run.Model)
		calls := model.calls()
		require.Len(t, calls, 2, "sin respaldo a mitad del ciclo")
		assert.Equal(t, testModel, calls[1].model)
		assert.Len(t, run.Steps, 3, "conserva la traza")
	})
}

func TestFallbackOnTheFirstCallKeepsTheWholeRun(t *testing.T) {
	model := &scriptedModel{script: []turn{
		{err: fmt.Errorf("%w: gemini responded 503 UNAVAILABLE", domain.ErrProviderUnavailable)},
		{response: toolCalls(smallUsage, callN("c1", "get_post", map[string]any{"slug": "mcp-en-go"}))},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{posts: samplePosts()}), func(cfg *Config) {
		cfg.FallbackModel = testFallback
	}).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunDone, run.Status)
	assert.Equal(t, testFallback, run.Model)

	calls := model.calls()
	require.Len(t, calls, 3)
	assert.Equal(t, testModel, calls[0].model)
	assert.InDelta(t, 20, calls[0].timeout.Seconds(), 1, "el principal usa 2/3 del timeout (ADR-034)")
	assert.Equal(t, testFallback, calls[1].model)
	assert.True(t, calls[1].singleAttempt, "el respaldo es un solo intento")
	assert.Equal(t, testFallback, calls[2].model, "toda la ejecución sigue con el respaldo")
	assert.False(t, calls[2].singleAttempt)
	assert.Equal(t, testModel, run.Steps[0].Model)
	assert.NotEmpty(t, run.Steps[0].Error)
	assert.Equal(t, testFallback, run.Steps[1].Model)
	assert.Equal(t, 2, run.Usage.Turns, "el intento con el respaldo es la misma vuelta")
}

func TestQuotaExhaustedStopsWithoutFallback(t *testing.T) {
	quota := &domain.ProviderRetryAfterError{
		Err:        fmt.Errorf("%w: gemini responded 429 RESOURCE_EXHAUSTED", domain.ErrQuotaExhausted),
		RetryAfter: 30 * time.Second,
	}
	model := &scriptedModel{script: []turn{{err: quota}}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), func(cfg *Config) {
		cfg.FallbackModel = testFallback
	}).Run(t.Context(), testRequest)

	require.ErrorIs(t, err, domain.ErrQuotaExhausted)
	assert.Equal(t, domain.AgentRunQuotaExhausted, run.Status)
	assert.Equal(t, 30*time.Second, run.RetryAfter)
	assert.Len(t, model.calls(), 1, "un 429 nunca pasa al respaldo")
}

func TestOtherProviderErrorsFail(t *testing.T) {
	model := &scriptedModel{script: []turn{{err: fmt.Errorf("%w: gemini responded 400 INVALID_ARGUMENT", domain.ErrProviderRejected)}}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), func(cfg *Config) {
		cfg.FallbackModel = testFallback
	}).Run(t.Context(), testRequest)

	require.ErrorIs(t, err, domain.ErrProviderRejected)
	assert.Equal(t, domain.AgentRunFailed, run.Status)
	assert.Len(t, model.calls(), 1)
}

// rejectedRun corre una vuelta con las peticiones dadas y el cierre, y
// devuelve la ejecución y las respuestas que vio el modelo.
func rejectedRun(t *testing.T, posts *fakePosts, calls ...*genai.FunctionCall) (domain.AgentRun, map[string]*genai.FunctionResponse) {
	t.Helper()

	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage, calls...)},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, blogTools(t, posts), nil).Run(t.Context(), testRequest)
	require.NoError(t, err)

	recorded := model.calls()
	require.Len(t, recorded, 2)

	return run, functionResponses(t, recorded[1].contents[2])
}

func TestDisallowedToolIsRejected(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}

	run, responses := rejectedRun(t, posts, callN("c1", "list_posts", map[string]any{}))

	assert.Equal(t, `tool "list_posts" is not allowed in this run`, responses["c1"].Response["error"])
	steps := toolSteps(run)
	require.Len(t, steps, 1)
	assert.NotEmpty(t, steps[0].Rejected)
	assert.Equal(t, 1, run.Usage.ToolCalls, "una petición inválida cuenta como llamada")
	assert.Zero(t, posts.readCount(), "la herramienta no se ejecutó")
}

func TestNonReadOnlyToolIsNeverOfferedNorExecuted(t *testing.T) {
	var executed atomic.Int32
	server := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "test"}, nil)
	type slugInput struct {
		Slug string `json:"slug"`
	}
	handler := func(context.Context, *sdk.CallToolRequest, slugInput) (*sdk.CallToolResult, map[string]any, error) {
		executed.Add(1)

		return nil, map[string]any{"ok": true}, nil
	}
	sdk.AddTool(server, &sdk.Tool{Name: "get_post", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}, handler)
	sdk.AddTool(server, &sdk.Tool{Name: "publish_post", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false}}, handler)
	sdk.AddTool(server, &sdk.Tool{Name: "delete_post"}, handler)
	tools, err := ConnectMCP(t.Context(), server, "test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = tools.Close() })

	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage,
			callN("c1", "publish_post", map[string]any{"slug": "x"}),
			callN("c2", "delete_post", map[string]any{"slug": "x"}),
		)},
		{response: final(smallUsage, emptyProposal)},
	}}

	_, err = newRun(t, model, tools, func(cfg *Config) {
		// Aunque la lista permitida las incluya por error.
		cfg.AllowedTools = []string{"get_post", "publish_post", "delete_post"}
	}).Run(t.Context(), testRequest)

	require.NoError(t, err)
	calls := model.calls()
	assert.Equal(t, []string{"get_post"}, calls[0].declared)
	responses := functionResponses(t, calls[1].contents[2])
	assert.Contains(t, responses["c1"].Response["error"], "not read-only")
	assert.Contains(t, responses["c2"].Response["error"], "not read-only")
	assert.Zero(t, executed.Load())
}

func TestSchemaInvalidArgumentsAreRejected(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}

	run, responses := rejectedRun(t, posts,
		callN("c1", "find_related_posts", map[string]any{"query": 5.0}),
		callN("c2", "find_related_posts", map[string]any{"query": "MCP", "bogus": true}),
		callN("c3", "find_related_posts", map[string]any{"limit": 3.0}),
		callN("c4", "find_related_posts", map[string]any{"query": "MCP", "limit": 2.5}),
		callN("c5", "get_post", map[string]any{"slug": strings.Repeat("a", maxArgStringRunes+1)}),
	)

	assert.Equal(t, "invalid arguments: arguments.query: must be of type [string]", responses["c1"].Response["error"])
	assert.Equal(t, "invalid arguments: arguments.bogus: unexpected property", responses["c2"].Response["error"])
	assert.Equal(t, "invalid arguments: arguments.query: missing required property", responses["c3"].Response["error"])
	assert.Equal(t, "invalid arguments: arguments.limit: must be of type [integer]", responses["c4"].Response["error"])
	assert.Contains(t, responses["c5"].Response["error"], "longer than")
	assert.Zero(t, posts.readCount())
	assert.Equal(t, 5, run.Usage.ToolCalls)
}

func TestRepeatedCallIsRejected(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage, callN("c1", "get_post", map[string]any{"slug": "mcp-en-go"}))},
		{response: toolCalls(smallUsage,
			callN("c2", "get_post", map[string]any{"slug": "mcp-en-go"}),
			callN("c3", "get_post", map[string]any{"slug": "rag-con-gemini"}),
		)},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, blogTools(t, posts), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	calls := model.calls()
	responses := functionResponses(t, calls[2].contents[4])
	assert.Contains(t, responses["c2"].Response["error"], "already made")
	assert.NotNil(t, responses["c3"].Response["output"])
	assert.Equal(t, 2, posts.readCount(), "la repetida no se ejecutó")
	assert.Equal(t, 3, run.Usage.ToolCalls)
}

func TestToolResultIsTruncated(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}

	run, responses := rejectedRun(t, posts, callN("c1", "get_post", map[string]any{"slug": "rag-con-gemini"}))

	output, ok := responses["c1"].Response["output"].(string)
	require.True(t, ok)
	assert.Len(t, output, 8<<10, "8 KB exactos: el recorte no parte una runa en este texto")
	assert.Equal(t, true, responses["c1"].Response["truncated"])
	steps := toolSteps(run)
	require.Len(t, steps, 1)
	assert.True(t, steps[0].Truncated)
	assert.Greater(t, steps[0].ResultBytes, 8<<10)
	assert.LessOrEqual(t, len([]rune(steps[0].Result)), maxTraceText+1, "la traza guarda un resumen")
}

func TestToolErrorsGoBackToTheModel(t *testing.T) {
	run, responses := rejectedRun(t, &fakePosts{posts: samplePosts()}, callN("c1", "get_post", map[string]any{"slug": "no-existe"}))

	assert.Equal(t, "post not found", responses["c1"].Response["error"])
	assert.Equal(t, "post not found", toolSteps(run)[0].Error)
}

func TestInvalidFinalAnswerFails(t *testing.T) {
	model := &scriptedModel{script: []turn{{response: final(smallUsage, "no es JSON")}}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), nil).Run(t.Context(), testRequest)

	require.ErrorIs(t, err, domain.ErrAssistantInvalidOutput)
	assert.Equal(t, domain.AgentRunFailed, run.Status)
}

func TestFinalAnswerCutByMaxTokensIsACut(t *testing.T) {
	model := &scriptedModel{script: []turn{{response: response(smallUsage, genai.FinishReasonMaxTokens, &genai.Part{Text: `{"summary":"`})}}}

	run, err := newRun(t, model, blogTools(t, &fakePosts{}), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, run.Status)
	assert.Equal(t, domain.AgentCutOutputTokens, run.CutReason)
}

func TestNewValidatesTheConfiguration(t *testing.T) {
	tools := blogTools(t, &fakePosts{})
	model := &scriptedModel{}

	_, err := New(model, tools, Config{Budget: DefaultBudget()})
	require.Error(t, err)

	budget := DefaultBudget()
	budget.MaxOutputTokens = closingOutputReserve
	_, err = New(model, tools, Config{Model: testModel, Budget: budget})
	require.Error(t, err)

	orchestrator, err := New(model, tools, Config{Model: testModel, FallbackModel: testModel, Budget: DefaultBudget()})
	require.NoError(t, err)
	assert.Empty(t, orchestrator.cfg.FallbackModel, "un respaldo igual al principal no es respaldo")
	assert.Equal(t, DefaultAllowedTools, orchestrator.cfg.AllowedTools)
}
