package agent

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/mcp"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// Los tokens que propose_cover_idea gasta en Gemini por dentro cuentan en el
// presupuesto de la ejecución (ADR-035, punto 4; BLOG-210).

// fakeCoverSuggester es el asistente ya validado (ADR-015): nunca llama a
// Gemini. Devuelve su idea con los tokens que «gastó» y puede avanzar el
// reloj del presupuesto mientras «piensa».
type fakeCoverSuggester struct {
	suggestion domain.CoverSuggestion
	err        error
	clock      *fakeClock
	advance    time.Duration

	mu    sync.Mutex
	calls int
}

func (f *fakeCoverSuggester) SuggestCover(_ context.Context, _ domain.Draft) (domain.CoverSuggestion, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()

	if f.clock != nil {
		f.clock.Advance(f.advance)
	}
	if f.err != nil {
		return domain.CoverSuggestion{Usage: f.suggestion.Usage}, f.err
	}

	return f.suggestion, nil
}

// coverTools conecta el servidor MCP real del blog con propose_cover_idea y
// los tokens en _meta, como lo arma la API (cmd/api).
func coverTools(t *testing.T, posts *fakePosts, suggester *fakeCoverSuggester) *MCPTools {
	t.Helper()

	ideas, err := service.NewCoverIdeaService(posts, suggester)
	require.NoError(t, err)

	server := mcp.NewServer(posts, service.NewTextRelatedPosts(posts, discardLogger()), "test", discardLogger(),
		mcp.WithCoverIdeas(ideas), mcp.WithUsageMeta())
	tools, err := ConnectMCP(t.Context(), server, "test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = tools.Close() })

	return tools
}

func coverSuggester(input, output int) *fakeCoverSuggester {
	return &fakeCoverSuggester{suggestion: domain.CoverSuggestion{
		Subject: "a robot reading a map",
		Alt:     "Un robot lee un mapa.",
		Usage:   domain.AssistantUsage{Model: "gemini-test", InputTokens: input, OutputTokens: output},
	}}
}

var coverCall = callN("c1", "propose_cover_idea", map[string]any{"slug": "mcp-en-go"})

// coverStep es el único paso de herramienta de la ejecución.
func coverStep(t *testing.T, run domain.AgentRun) domain.AgentStep {
	t.Helper()

	steps := toolSteps(run)
	require.Len(t, steps, 1)
	require.Equal(t, "propose_cover_idea", steps[0].Tool)

	return steps[0]
}

func TestCoverIdeaTokensCountInTheRun(t *testing.T) {
	suggester := coverSuggester(1200, 350)
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage, coverCall)},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, coverTools(t, &fakePosts{posts: samplePosts()}, suggester), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunDone, run.Status)
	assert.Equal(t, 1, suggester.calls)
	assert.Equal(t, domain.AgentUsage{Turns: 2, ToolCalls: 1, InputTokens: 2000 + 1200, OutputTokens: 300 + 350}, run.Usage,
		"las dos vueltas del modelo más la llamada de la idea de portada")

	step := coverStep(t, run)
	assert.Equal(t, 1200, step.InputTokens, "el paso de la herramienta muestra sus tokens")
	assert.Equal(t, 350, step.OutputTokens)
	assert.Empty(t, step.Error)
}

// Una salida inválida del asistente también gastó tokens: cuentan aunque la
// herramienta falle.
func TestCoverIdeaTokensCountWhenTheToolFails(t *testing.T) {
	suggester := coverSuggester(900, 300)
	suggester.err = fmt.Errorf("%w: subject too long", domain.ErrAssistantInvalidOutput)
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage, coverCall)},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, coverTools(t, &fakePosts{posts: samplePosts()}, suggester), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	step := coverStep(t, run)
	assert.Equal(t, "the writing assistant returned an invalid suggestion; try again", step.Error)
	assert.Equal(t, 900, step.InputTokens)
	assert.Equal(t, 300, step.OutputTokens)
	assert.Equal(t, 2000+900, run.Usage.InputTokens)
	assert.Equal(t, 300+300, run.Usage.OutputTokens)
}

// Con 10 000 tokens de entrada del modelo la siguiente vuelta cabe; con los
// 90 000 de la idea de portada, ya no: la ejecución se corta con el turno de
// cierre (ADR-035, punto 3.6).
func TestCoverIdeaTokensCanCutByInputTokens(t *testing.T) {
	model := &scriptedModel{script: []turn{
		{response: toolCalls(usage{prompt: 10_000, candidates: 100}, coverCall)},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, coverTools(t, &fakePosts{posts: samplePosts()}, coverSuggester(90_000, 100)), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, run.Status)
	assert.Equal(t, domain.AgentCutInputTokens, run.CutReason)
	calls := model.calls()
	require.Len(t, calls, 2, "la primera vuelta y el cierre")
	assertClosingTurn(t, calls[1])
	assert.Equal(t, 10_000+90_000+1000, run.Usage.InputTokens)
}

func TestCoverIdeaTokensCanCutByOutputTokens(t *testing.T) {
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage, coverCall)},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, coverTools(t, &fakePosts{posts: samplePosts()}, coverSuggester(1000, 14_000)), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, run.Status)
	assert.Equal(t, domain.AgentCutOutputTokens, run.CutReason)
	calls := model.calls()
	require.Len(t, calls, 2)
	assertClosingTurn(t, calls[1])
	assert.Equal(t, int32(16_000-150-14_000), calls[1].maxOutput, "el cierre usa lo que dejó la idea de portada, sin pasarse")
}

// Si la idea de portada se come casi todo el presupuesto de salida, ni el
// cierre cabe: termina como cut sin sugerencias, con la traza completa.
func TestCoverIdeaTokensLeaveNoRoomForTheClosingTurn(t *testing.T) {
	model := &scriptedModel{script: []turn{{response: toolCalls(smallUsage, coverCall)}}}

	run, err := newRun(t, model, coverTools(t, &fakePosts{posts: samplePosts()}, coverSuggester(1000, 15_800)), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, run.Status)
	assert.Equal(t, domain.AgentCutOutputTokens, run.CutReason)
	assert.Len(t, model.calls(), 1, "sin presupuesto de salida, no hay cierre")
	assert.Empty(t, run.Suggestions)
	assert.Len(t, run.Steps, 2, "la traza queda completa")
	assert.Equal(t, 150+15_800, run.Usage.OutputTokens)
}

// El tiempo de la idea de portada corre con el reloj de la ejecución: si se
// lleva 105 s, la siguiente vuelta ya no cabe (con la reserva del cierre) y
// solo queda el cierre.
func TestCoverIdeaTimeCountsInTheRun(t *testing.T) {
	clock := newFakeClock()
	suggester := coverSuggester(1000, 100)
	suggester.clock = clock
	suggester.advance = 105 * time.Second
	model := &scriptedModel{clock: clock, script: []turn{
		{response: toolCalls(smallUsage, coverCall)},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, coverTools(t, &fakePosts{posts: samplePosts()}, suggester), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentCutTime, run.CutReason)
	calls := model.calls()
	require.Len(t, calls, 2)
	assertClosingTurn(t, calls[1])
	assert.Equal(t, 105*time.Second, coverStep(t, run).Duration)
	assert.Equal(t, 105*time.Second, run.Usage.Duration)
}

// Sin WithUsageMeta (como cmd/mcp) el servidor no informa tokens: la
// herramienta funciona igual y no suma nada.
func TestCoverIdeaWithoutUsageMetaAddsNoTokens(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	ideas, err := service.NewCoverIdeaService(posts, coverSuggester(1200, 350))
	require.NoError(t, err)
	server := mcp.NewServer(posts, service.NewTextRelatedPosts(posts, discardLogger()), "test", discardLogger(), mcp.WithCoverIdeas(ideas))
	tools, err := ConnectMCP(t.Context(), server, "test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = tools.Close() })

	result, err := tools.Call(t.Context(), "propose_cover_idea", map[string]any{"slug": "mcp-en-go"})

	require.NoError(t, err)
	assert.Contains(t, result.Text, "a robot reading a map")
	assert.Zero(t, result.InputTokens)
	assert.Zero(t, result.OutputTokens)
}

// La clave la escriben dos paquetes: el servidor y el orquestador.
func TestUsageMetaKeyMatchesTheServer(t *testing.T) {
	assert.Equal(t, mcp.UsageMetaKey, usageMetaKey)
}

func TestUsageFromMeta(t *testing.T) {
	tests := map[string]struct {
		meta          sdk.Meta
		input, output int
	}{
		"sin _meta":                 {nil, 0, 0},
		"sin la clave":              {sdk.Meta{"other/key": map[string]any{"inputTokens": 5}}, 0, 0},
		"como llega del JSON":       {sdk.Meta{usageMetaKey: map[string]any{"inputTokens": float64(1200), "outputTokens": float64(350)}}, 1200, 350},
		"valor que no es un objeto": {sdk.Meta{usageMetaKey: "1200"}, 0, 0},
		"negativos":                 {sdk.Meta{usageMetaKey: map[string]any{"inputTokens": -5, "outputTokens": -1}}, 0, 0},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			input, output := usageFromMeta(tt.meta)

			assert.Equal(t, tt.input, input)
			assert.Equal(t, tt.output, output)
		})
	}
}

// propose_cover_idea va como mucho una vez por ejecución, aunque cambien los
// argumentos: así el exceso sobre el presupuesto antes del corte es como
// mucho el de una llamada. La segunda se rechaza sin llamar a Gemini, con su
// motivo en la traza, y cuenta como llamada (ADR-035, punto 3.3; BLOG-210).
func TestCoverIdeaRunsOncePerRun(t *testing.T) {
	suggester := coverSuggester(1200, 350)
	model := &scriptedModel{script: []turn{
		{response: toolCalls(smallUsage,
			coverCall,
			callN("c2", "propose_cover_idea", map[string]any{"slug": "rag-con-gemini"}),
		)},
		{response: toolCalls(smallUsage, callN("c3", "propose_cover_idea", map[string]any{"slug": "agentes-con-mcp"}))},
		{response: final(smallUsage, emptyProposal)},
	}}

	run, err := newRun(t, model, coverTools(t, &fakePosts{posts: samplePosts()}, suggester), nil).Run(t.Context(), testRequest)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunDone, run.Status)
	assert.Equal(t, 1, suggester.calls, "solo la primera llegó a Gemini")
	assert.Equal(t, 3, run.Usage.ToolCalls)
	assert.Equal(t, 1200+3*1000, run.Usage.InputTokens, "solo cuentan los tokens de la primera")

	steps := toolSteps(run)
	require.Len(t, steps, 3)
	assert.Empty(t, steps[0].Rejected)
	assert.Equal(t, 1200, steps[0].InputTokens)
	for _, step := range steps[1:] {
		assert.Equal(t, `tool "propose_cover_idea" can be called only once per run; use the result you already have`, step.Rejected)
		assert.Zero(t, step.InputTokens)
	}

	calls := model.calls()
	responses := functionResponses(t, calls[1].contents[len(calls[1].contents)-1])
	assert.Contains(t, responses["c2"].Response["error"], "only once per run")
}
