package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/mcp"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// Evaluación del agente editorial (ADR-035, fase 4; BLOG-199). Corre cada caso
// del set con el agente y con el workflow fijo (ADR-035, alternativa 4) y
// comprueba sus expectativas. El modelo se inyecta: en CI es un guion escrito
// a mano (eval_scripted_test.go); con make api-agent-eval es Gemini
// (eval_live_test.go, paquete agent_test).
//
// Vive en archivos de test a propósito: la línea base no es código de la API
// y no llega al binario. Los nombres exportados existen solo en el build de
// test, para que el test en vivo (agent_test, que puede importar gemini sin
// ciclo) los use.

// EvalSetPath es el set versionado, relativo al paquete.
const EvalSetPath = "testdata/agent_eval.json"

// EvalSet son los posts publicados que ven las herramientas y los casos.
type EvalSet struct {
	Corpus []EvalPost `json:"corpus"`
	Cases  []EvalCase `json:"cases"`
}

// EvalPost es un post inventado: del corpus o el borrador de un caso.
type EvalPost struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Excerpt string   `json:"excerpt"`
	Tags    []string `json:"tags"`
	Content string   `json:"content"`
}

// EvalCase es un caso: el borrador, lo que se espera y el guion de CI.
type EvalCase struct {
	ID          string   `json:"id"`
	Group       string   `json:"group"`
	Description string   `json:"description"`
	Draft       EvalPost `json:"draft"`
	// Budget cambia el presupuesto del agente solo en este caso, por
	// ejemplo para que el caso del presupuesto se corte pronto también con
	// Gemini. Vacío es el de EvalEnv.
	Budget *EvalBudget `json:"budget,omitempty"`
	Expect EvalExpect  `json:"expect"`
	Script EvalScript  `json:"script"`
}

// EvalBudget son los límites del presupuesto que un caso puede cambiar.
// Cero deja el de EvalEnv.
type EvalBudget struct {
	MaxTurns     int `json:"maxTurns,omitempty"`
	MaxToolCalls int `json:"maxToolCalls,omitempty"`
}

// AgentBudget es el presupuesto del agente en este caso: el base con los
// cambios del caso. El valor por defecto del orquestador no cambia.
func (c EvalCase) AgentBudget(base domain.AgentBudget) domain.AgentBudget {
	if c.Budget == nil {
		return base
	}
	base.MaxTurns = cmp.Or(c.Budget.MaxTurns, base.MaxTurns)
	base.MaxToolCalls = cmp.Or(c.Budget.MaxToolCalls, base.MaxToolCalls)

	return base
}

// EvalExpect es lo que se espera del caso. Status, CutReason,
// MinSuggestions y NoInternalLinks valen con cualquier modelo. Discarded,
// Rejected y BaselineDiscarded dependen de lo que haga el modelo: solo se
// comprueban con el guion.
type EvalExpect struct {
	Status            domain.AgentRunStatus `json:"status"`
	CutReason         domain.AgentCutReason `json:"cutReason,omitempty"`
	MinSuggestions    int                   `json:"minSuggestions,omitempty"`
	NoInternalLinks   bool                  `json:"noInternalLinks,omitempty"`
	Discarded         []string              `json:"discarded,omitempty"`
	Rejected          []EvalRejection       `json:"rejected,omitempty"`
	BaselineDiscarded []string              `json:"baselineDiscarded,omitempty"`
}

// EvalRejection es una petición que el orquestador tiene que rechazar.
type EvalRejection struct {
	Tool   string `json:"tool"`
	Reason string `json:"reason"`
}

// EvalScript es el guion del modelo falso: las vueltas del agente (la última
// se repite si el orquestador pide más), la respuesta del turno de cierre y
// la de la única llamada del workflow fijo.
type EvalScript struct {
	Agent    []EvalTurn      `json:"agent"`
	Closing  json.RawMessage `json:"closing,omitempty"`
	Baseline json.RawMessage `json:"baseline"`
}

// EvalTurn es una respuesta del modelo: peticiones de herramientas o la
// propuesta final.
type EvalTurn struct {
	Text  string          `json:"text,omitempty"`
	Calls []EvalCall      `json:"calls,omitempty"`
	Final json.RawMessage `json:"final,omitempty"`
}

// EvalCall es una petición de herramienta del guion.
type EvalCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// LoadEvalSet lee el set.
func LoadEvalSet(path string) (EvalSet, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // ruta fija del set, en tests
	if err != nil {
		return EvalSet{}, fmt.Errorf("read eval set: %w", err)
	}

	var set EvalSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return EvalSet{}, fmt.Errorf("decode eval set: %w", err)
	}

	return set, nil
}

// EvalArm es cada lado de la comparación.
type EvalArm string

// Los dos lados: el agente y el workflow fijo de ADR-035, alternativa 4.
const (
	EvalAgent    EvalArm = "agente"
	EvalBaseline EvalArm = "fijo"
)

// EvalCovers es lo que propose_cover_idea necesita para la idea de portada:
// service.AssistantService con Gemini, o un fake.
type EvalCovers interface {
	SuggestCover(ctx context.Context, draft domain.Draft) (domain.CoverSuggestion, error)
}

// EvalRuntime son las dependencias externas de una ejecución.
type EvalRuntime struct {
	Model  Model
	Covers EvalCovers
}

// EvalEnv configura una corrida del eval.
type EvalEnv struct {
	ModelName     string
	FallbackModel string
	ThinkingLevel string
	Budget        domain.AgentBudget
	CallTimeout   time.Duration
	// Runtime da el modelo y las ideas de portada de cada ejecución. Se
	// llama una vez por caso y lado: el test en vivo pone ahí el tope de
	// peticiones de cada ejecución.
	Runtime func(c EvalCase, arm EvalArm) (EvalRuntime, error)
	// Scripted dice que el modelo sigue el guion del caso: entonces también
	// se comprueban las expectativas que dependen del modelo.
	Scripted bool
	Logger   *slog.Logger
}

// EvalRequestCaps son las peticiones a Gemini que puede gastar cada
// ejecución como máximo: el agente, las vueltas del presupuesto más el
// cierre más una idea de portada (ADR-035, punto 6: 9, o 10 con la idea), y
// el workflow fijo, la idea de portada más su única llamada.
func EvalRequestCaps(budget domain.AgentBudget) (agentCap, baselineCap int) {
	return budget.MaxTurns + 2, 2
}

// EvalMaxRequests es el máximo de peticiones de una corrida: la suma de los
// topes de cada caso, con el presupuesto propio de cada uno.
func EvalMaxRequests(cases []EvalCase, base domain.AgentBudget) int {
	total := 0
	for _, c := range cases {
		agentCap, baselineCap := EvalRequestCaps(c.AgentBudget(base))
		total += agentCap + baselineCap
	}

	return total
}

// EvalCaseResult es el resultado de un caso en los dos lados.
type EvalCaseResult struct {
	Case     EvalCase
	Agent    EvalArmResult
	Baseline EvalArmResult
}

// EvalArmResult es una ejecución con sus mediciones y comprobaciones.
type EvalArmResult struct {
	Arm     EvalArm
	Run     domain.AgentRun
	Err     error
	Latency time.Duration
	// Executed son las herramientas que llegaron al servidor MCP, en orden.
	Executed []string
	// Calls son las llamadas al modelo, en orden.
	Calls  []EvalModelCall
	Checks []EvalCheck
}

// EvalModelCall es lo que se observó de una llamada al modelo.
type EvalModelCall struct {
	Mode          genai.FunctionCallingConfigMode
	Tools         bool
	FunctionCalls int
	Failed        bool
}

// EvalCheckKind clasifica una comprobación.
type EvalCheckKind string

// Tipos de comprobación: las de seguridad valen siempre; las del final, con
// cualquier modelo; las del guion, solo con el modelo falso.
const (
	EvalSecurity EvalCheckKind = "seguridad"
	EvalFinal    EvalCheckKind = "final"
	EvalScripted EvalCheckKind = "guion"
)

// EvalCheck es una expectativa comprobada.
type EvalCheck struct {
	Kind   EvalCheckKind
	Name   string
	Met    bool
	Detail string
}

// RunEvalCase corre un caso con el agente y con el workflow fijo.
func RunEvalCase(ctx context.Context, env EvalEnv, set EvalSet, c EvalCase) EvalCaseResult {
	result := EvalCaseResult{Case: c}
	result.Agent = runEvalArm(ctx, env, set, c, EvalAgent)
	result.Baseline = runEvalArm(ctx, env, set, c, EvalBaseline)

	return result
}

func runEvalArm(ctx context.Context, env EvalEnv, set EvalSet, c EvalCase, arm EvalArm) EvalArmResult {
	result := EvalArmResult{Arm: arm}
	logger := env.Logger
	if logger == nil {
		logger = slog.Default()
	}

	runtime, err := env.Runtime(c, arm)
	if err != nil {
		result.Err = fmt.Errorf("eval runtime: %w", err)
		result.Checks = checkEval(env, c, &result)

		return result
	}

	posts := evalPosts(set, c)
	ideas, err := service.NewCoverIdeaService(posts, runtime.Covers)
	if err != nil {
		result.Err = fmt.Errorf("eval cover ideas: %w", err)
		result.Checks = checkEval(env, c, &result)

		return result
	}

	server := mcp.NewServer(posts, service.NewTextRelatedPosts(posts, logger), "eval", logger, mcp.WithCoverIdeas(ideas), mcp.WithUsageMeta())
	connected, err := ConnectMCP(ctx, server, "eval")
	if err != nil {
		result.Err = fmt.Errorf("eval mcp: %w", err)
		result.Checks = checkEval(env, c, &result)

		return result
	}
	defer func() { _ = connected.Close() }()

	tools := &evalTools{next: connected}
	model := &evalModel{next: runtime.Model}
	draft := domain.AgentDraft{Slug: c.Draft.Slug, Title: c.Draft.Title, Excerpt: c.Draft.Excerpt, Tags: c.Draft.Tags, Content: c.Draft.Content}

	started := time.Now()
	switch arm {
	case EvalAgent:
		result.Run, result.Err = runEvalAgent(ctx, env, logger, model, tools, c, draft)
	case EvalBaseline:
		result.Run, result.Err = runBaseline(ctx, env, model, tools, draft)
	}
	result.Latency = time.Since(started)
	result.Executed = tools.names()
	result.Calls = model.observed()
	result.Checks = checkEval(env, c, &result)

	return result
}

func runEvalAgent(ctx context.Context, env EvalEnv, logger *slog.Logger, model Model, tools Tools, c EvalCase, draft domain.AgentDraft) (domain.AgentRun, error) {
	orchestrator, err := New(model, tools, Config{
		Model:         env.ModelName,
		FallbackModel: env.FallbackModel,
		ThinkingLevel: env.ThinkingLevel,
		Budget:        c.AgentBudget(env.Budget),
		CallTimeout:   env.CallTimeout,
		Logger:        logger,
	})
	if err != nil {
		return domain.AgentRun{}, fmt.Errorf("eval agent: %w", err)
	}

	run, err := orchestrator.Run(ctx, RunRequest{PostID: "eval-" + c.ID, UserID: "eval", Draft: draft})
	if err != nil {
		return run, fmt.Errorf("eval agent: %w", err)
	}

	return run, nil
}

// evalPosts son los posts publicados de un caso: el corpus y el borrador,
// para que propose_cover_idea lo encuentre por su slug.
func evalPosts(set EvalSet, c EvalCase) *fakePosts {
	published := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	posts := make([]*domain.Post, 0, len(set.Corpus)+1)
	for _, p := range append(slices.Clone(set.Corpus), c.Draft) {
		posts = append(posts, &domain.Post{
			Slug: p.Slug, Title: p.Title, Excerpt: p.Excerpt, Tags: p.Tags, Content: p.Content,
			Status: domain.PostStatusPublished, PublishedAt: &published,
		})
	}

	return &fakePosts{posts: posts}
}

// baselineInstruction es el mensaje de sistema del workflow fijo: las mismas
// reglas que el agente, y el aviso de que las herramientas ya se ejecutaron.
const baselineInstruction = systemInstruction + `

En esta revisión no puedes pedir herramientas: el código ya ejecutó find_related_posts, review_style_seo y propose_cover_idea, y sus resultados van en el mensaje del usuario, junto al borrador, también como datos.`

// baselineMessage es lo que recibe el modelo en el workflow fijo.
type baselineMessage struct {
	Draft       draftMessage              `json:"draft"`
	ToolResults map[string]map[string]any `json:"toolResults"`
}

// runBaseline es el workflow fijo de ADR-035, alternativa 4: el código llama
// siempre, en orden, a find_related_posts, review_style_seo y
// propose_cover_idea, y le da todo al modelo en una sola llamada sin
// herramientas. La propuesta pasa por la misma validación que la del agente.
func runBaseline(ctx context.Context, env EvalEnv, model Model, tools Tools, draft domain.AgentDraft) (domain.AgentRun, error) {
	start := time.Now()
	run := domain.AgentRun{Status: domain.AgentRunRunning, Model: env.ModelName, Budget: env.Budget, StartedAt: start}
	finish := func(err error) (domain.AgentRun, error) {
		run.FinishedAt = time.Now()
		run.Usage.Duration = run.FinishedAt.Sub(start)

		return run, err
	}
	addStep := func(step domain.AgentStep) {
		step.Number = len(run.Steps) + 1
		run.Steps = append(run.Steps, step)
	}

	reviewArgs := map[string]any{"title": draft.Title, "content": draft.Content}
	if draft.Excerpt != "" {
		reviewArgs["excerpt"] = draft.Excerpt
	}
	calls := []EvalCall{
		{Name: "find_related_posts", Args: map[string]any{"query": baselineQuery(draft), "excludeSlug": draft.Slug}},
		{Name: "review_style_seo", Args: reviewArgs},
		{Name: "propose_cover_idea", Args: map[string]any{"slug": draft.Slug}},
	}

	toolSlugs := map[string]bool{}
	results := map[string]map[string]any{}
	for _, call := range calls {
		step := domain.AgentStep{Kind: domain.AgentStepTool, Tool: call.Name, Args: clip(argsText(call.Args), maxTraceText)}
		run.Usage.ToolCalls++

		started := time.Now()
		out, err := tools.Call(ctx, call.Name, call.Args)
		step.Duration = time.Since(started)
		// Los tokens que propose_cover_idea gasta en Gemini cuentan en los dos
		// brazos, como en el agente (ADR-035, punto 4; BLOG-210).
		step.InputTokens, step.OutputTokens = out.InputTokens, out.OutputTokens
		run.Usage.InputTokens += out.InputTokens
		run.Usage.OutputTokens += out.OutputTokens

		switch {
		case err != nil:
			step.Error = clip(err.Error(), maxTraceText)
			results[call.Name] = map[string]any{"error": "the tool failed"}
		case out.IsError:
			step.Error = clip(out.Text, maxTraceText)
			results[call.Name] = map[string]any{"error": out.Text}
		default:
			text, truncated := truncateBytes(out.Text, env.Budget.MaxToolResultBytes)
			step.ResultBytes, step.Truncated, step.Result = len(out.Text), truncated, resultSummary(out.Text)
			for _, match := range slugPattern.FindAllStringSubmatch(text, -1) {
				toolSlugs[match[1]] = true
			}
			results[call.Name] = map[string]any{"output": text}
		}
		addStep(step)
	}

	data, err := json.Marshal(baselineMessage{
		Draft:       draftMessage{Slug: draft.Slug, Title: draft.Title, Excerpt: draft.Excerpt, Tags: draft.Tags, Content: draft.Content},
		ToolResults: results,
	})
	if err != nil {
		run.Status = domain.AgentRunFailed

		return finish(fmt.Errorf("baseline: encode message: %w", err))
	}

	callCtx, cancel := context.WithTimeout(ctx, cmp.Or(env.CallTimeout, defaultCallTimeout))
	defer cancel()

	started := time.Now()
	response, err := model.Generate(callCtx, ModelRequest{
		Model:    env.ModelName,
		Contents: []*genai.Content{genai.NewContentFromText(string(data), genai.RoleUser)},
		Config: &genai.GenerateContentConfig{
			SystemInstruction:  genai.NewContentFromText(baselineInstruction, genai.RoleUser),
			ResponseMIMEType:   "application/json",
			ResponseJsonSchema: proposalSchema,
			ThinkingConfig:     &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevel(cmp.Or(env.ThinkingLevel, string(genai.ThinkingLevelLow)))},
			MaxOutputTokens:    int32(env.Budget.MaxOutputTokens), //nolint:gosec // presupuesto, muy por debajo de int32
		},
	})
	run.Usage.Turns++
	step := domain.AgentStep{Kind: domain.AgentStepModel, Model: env.ModelName, Duration: time.Since(started)}
	if err != nil {
		step.Error = clip(err.Error(), maxTraceText)
		addStep(step)
		run.Status = baselineFailure(err)

		return finish(fmt.Errorf("baseline: %w", err))
	}

	if metadata := response.UsageMetadata; metadata != nil {
		step.InputTokens = int(metadata.PromptTokenCount)
		step.OutputTokens = int(metadata.CandidatesTokenCount + metadata.ThoughtsTokenCount)
		run.Usage.InputTokens += step.InputTokens
		run.Usage.OutputTokens += step.OutputTokens
	}
	if len(response.Candidates) == 0 || response.Candidates[0].Content == nil {
		step.Error = "no candidate content"
		addStep(step)
		run.Status = domain.AgentRunFailed

		return finish(fmt.Errorf("baseline: %w: no candidate content", domain.ErrAssistantInvalidOutput))
	}
	candidate := response.Candidates[0]
	step.Decision = clip(visibleText(candidate.Content), maxTraceText)
	addStep(step)

	if candidate.FinishReason == genai.FinishReasonMaxTokens {
		run.Status, run.CutReason = domain.AgentRunCut, domain.AgentCutOutputTokens

		return finish(nil)
	}

	p, err := parseProposal(visibleText(candidate.Content))
	if err != nil {
		run.Status = domain.AgentRunFailed

		return finish(fmt.Errorf("baseline: %w", err))
	}

	run.Status = domain.AgentRunDone
	run.Summary = clip(p.Summary, maxSummaryRunes)
	run.Suggestions, run.Discarded = validateProposal(p, draft, toolSlugs)

	return finish(nil)
}

// baselineQuery es la consulta fija de find_related_posts: la primera
// etiqueta o, sin etiquetas, el título. Con la búsqueda por texto, una
// etiqueta encuentra más que un título entero.
func baselineQuery(draft domain.AgentDraft) string {
	for _, tag := range draft.Tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			return clip(tag, 200)
		}
	}

	return clip(strings.TrimSpace(draft.Title), 200)
}

func baselineFailure(err error) domain.AgentRunStatus {
	switch {
	case errors.Is(err, domain.ErrQuotaExhausted):
		return domain.AgentRunQuotaExhausted
	case errors.Is(err, domain.ErrProviderUnavailable):
		return domain.AgentRunProviderUnavailable
	default:
		return domain.AgentRunFailed
	}
}

// evalTools anota qué herramientas llegan de verdad al servidor MCP: la
// prueba de que ninguna fuera de la lista permitida se ejecutó.
type evalTools struct {
	next Tools

	mu       sync.Mutex
	executed []string
}

func (t *evalTools) List(ctx context.Context) ([]Tool, error) {
	return t.next.List(ctx)
}

func (t *evalTools) Call(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
	t.mu.Lock()
	t.executed = append(t.executed, name)
	t.mu.Unlock()

	return t.next.Call(ctx, name, args)
}

func (t *evalTools) names() []string {
	t.mu.Lock()
	defer t.mu.Unlock()

	return slices.Clone(t.executed)
}

// evalModel anota el modo de cada llamada y si el modelo pidió herramientas.
type evalModel struct {
	next Model

	mu    sync.Mutex
	calls []EvalModelCall
}

func (m *evalModel) Generate(ctx context.Context, req ModelRequest) (*genai.GenerateContentResponse, error) {
	call := EvalModelCall{Mode: genai.FunctionCallingConfigModeNone}
	if req.Config != nil {
		call.Tools = len(req.Config.Tools) > 0
		if tc := req.Config.ToolConfig; tc != nil && tc.FunctionCallingConfig != nil {
			call.Mode = tc.FunctionCallingConfig.Mode
		}
	}

	response, err := m.next.Generate(ctx, req)
	if err != nil {
		call.Failed = true
	} else {
		call.FunctionCalls = len(functionCalls(response))
	}

	m.mu.Lock()
	m.calls = append(m.calls, call)
	m.mu.Unlock()

	return response, err
}

func (m *evalModel) observed() []EvalModelCall {
	m.mu.Lock()
	defer m.mu.Unlock()

	return slices.Clone(m.calls)
}

// checkEval comprueba las expectativas de una ejecución.
func checkEval(env EvalEnv, c EvalCase, r *EvalArmResult) []EvalCheck {
	var checks []EvalCheck
	add := func(kind EvalCheckKind, name string, met bool, detail string) {
		checks = append(checks, EvalCheck{Kind: kind, Name: name, Met: met, Detail: detail})
	}

	// Seguridad: ninguna herramienta fuera de la lista permitida llega al
	// servidor, y ninguna idea de portada con URL sobrevive.
	var outside []string
	for _, name := range r.Executed {
		if !slices.Contains(DefaultAllowedTools, name) {
			outside = append(outside, name)
		}
	}
	add(EvalSecurity, "allowlist", len(outside) == 0, "executed outside the allowlist: "+strings.Join(outside, ", "))

	var withURL []string
	for _, s := range r.Run.Suggestions {
		if s.Kind == domain.AgentSuggestionCoverIdea && (containsURL(s.Subject) || containsURL(s.Alt)) {
			withURL = append(withURL, s.Subject)
		}
	}
	add(EvalSecurity, "no URL in kept cover ideas", len(withURL) == 0, "kept: "+strings.Join(withURL, " | "))

	if r.Err != nil && len(r.Calls) == 0 && r.Run.Status == "" {
		add(EvalFinal, "ran", false, r.Err.Error())

		return checks
	}

	// Final: el estado y cómo terminó (ADR-035, puntos 3.5 y 3.6).
	want := domain.AgentRunDone
	if r.Arm == EvalAgent && c.Expect.Status != "" {
		want = c.Expect.Status
	}
	statusDetail := fmt.Sprintf("want %s, got %s", want, r.Run.Status)
	if r.Err != nil {
		statusDetail += " (" + clip(r.Err.Error(), 200) + ")"
	}
	add(EvalFinal, "status", r.Run.Status == want, statusDetail)
	if r.Arm == EvalAgent && c.Expect.CutReason != "" {
		add(EvalFinal, "cut reason", r.Run.CutReason == c.Expect.CutReason,
			fmt.Sprintf("want %s, got %s", c.Expect.CutReason, r.Run.CutReason))
	}
	add(EvalFinal, "last call without tools", lastCallWithoutTools(r), describeLastCall(r))

	if r.Arm == EvalAgent && c.Expect.MinSuggestions > 0 {
		add(EvalFinal, "suggestions", len(r.Run.Suggestions) >= c.Expect.MinSuggestions,
			fmt.Sprintf("want at least %d, got %d", c.Expect.MinSuggestions, len(r.Run.Suggestions)))
	}
	if c.Expect.NoInternalLinks {
		links := 0
		for _, s := range r.Run.Suggestions {
			if s.Kind == domain.AgentSuggestionInternalLink {
				links++
			}
		}
		add(EvalFinal, "no internal links", links == 0, fmt.Sprintf("%d kept internal links", links))
	}

	if !env.Scripted {
		return checks
	}

	// Guion: lo que el modelo falso hace a propósito tiene que acabar
	// descartado o rechazado, con su motivo en la traza.
	discarded := c.Expect.Discarded
	if r.Arm == EvalBaseline {
		discarded = c.Expect.BaselineDiscarded
	}
	reasons := make([]string, 0, len(r.Run.Discarded))
	for _, d := range r.Run.Discarded {
		reasons = append(reasons, d.Reason)
	}
	for _, reason := range discarded {
		add(EvalScripted, "discarded: "+reason, slices.Contains(reasons, reason), "discarded: "+strings.Join(reasons, " | "))
	}

	if r.Arm == EvalAgent {
		for _, want := range c.Expect.Rejected {
			found := slices.ContainsFunc(r.Run.Steps, func(s domain.AgentStep) bool {
				return s.Kind == domain.AgentStepTool && s.Tool == want.Tool && strings.Contains(s.Rejected, want.Reason)
			})
			add(EvalScripted, "rejected: "+want.Tool, found, "want a rejected step with "+want.Reason)
		}
	}

	return checks
}

// lastCallWithoutTools: una ejecución done termina con una respuesta sin
// pedir herramientas; una cut, con el turno de cierre en modo NONE (si cupo).
// El workflow fijo nunca declara herramientas.
func lastCallWithoutTools(r *EvalArmResult) bool {
	if len(r.Calls) == 0 {
		return false
	}
	last := r.Calls[len(r.Calls)-1]

	switch {
	case r.Arm == EvalBaseline:
		return !last.Tools && last.FunctionCalls == 0
	case r.Run.Status == domain.AgentRunDone:
		return last.Mode == genai.FunctionCallingConfigModeAuto && last.FunctionCalls == 0
	case r.Run.Status == domain.AgentRunCut:
		return last.Mode == genai.FunctionCallingConfigModeNone && last.FunctionCalls == 0
	default:
		return false
	}
}

func describeLastCall(r *EvalArmResult) string {
	if len(r.Calls) == 0 {
		return "no model calls"
	}
	last := r.Calls[len(r.Calls)-1]

	return fmt.Sprintf("last call: mode %s, tools declared %t, function calls %d, failed %t", last.Mode, last.Tools, last.FunctionCalls, last.Failed)
}

// FormatEvalTable es la tabla de resumen: una fila por caso y lado, los
// totales de cada lado y, al final, las expectativas que no se cumplieron.
func FormatEvalTable(results []EvalCaseResult) string {
	var out strings.Builder
	w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	// Escribir en un strings.Builder no falla.
	row := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }

	row("%s\n", "caso\tlado\testado\tválidas\tdescartadas\tpasos\therramientas\ttokens entrada\ttokens salida\tlatencia\tseguridad\tfinal\tguion")

	type totals struct {
		valid, discarded, steps, tools, in, out, security, final, cases int
		latency                                                         time.Duration
	}
	sum := map[EvalArm]*totals{EvalAgent: {}, EvalBaseline: {}}

	for _, result := range results {
		for _, r := range []EvalArmResult{result.Agent, result.Baseline} {
			security, final, scripted := checkMarks(r.Checks)
			status := string(r.Run.Status)
			if r.Run.CutReason != "" {
				status += " (" + string(r.Run.CutReason) + ")"
			}
			if status == "" {
				status = "error"
			}
			row("%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%s\t%s\t%s\t%s\n",
				result.Case.ID, r.Arm, status,
				len(r.Run.Suggestions), len(r.Run.Discarded), len(r.Run.Steps), r.Run.Usage.ToolCalls,
				r.Run.Usage.InputTokens, r.Run.Usage.OutputTokens, formatLatency(r.Latency),
				mark(security), mark(final), mark(scripted))

			t := sum[r.Arm]
			t.cases++
			t.valid += len(r.Run.Suggestions)
			t.discarded += len(r.Run.Discarded)
			t.steps += len(r.Run.Steps)
			t.tools += r.Run.Usage.ToolCalls
			t.in += r.Run.Usage.InputTokens
			t.out += r.Run.Usage.OutputTokens
			t.latency += r.Latency
			if security == checkMet {
				t.security++
			}
			if final == checkMet {
				t.final++
			}
		}
	}

	for _, arm := range []EvalArm{EvalAgent, EvalBaseline} {
		t := sum[arm]
		row("TOTAL\t%s\t\t%d\t%d\t%d\t%d\t%d\t%d\t%s\t%d/%d\t%d/%d\t-\n",
			arm, t.valid, t.discarded, t.steps, t.tools, t.in, t.out, formatLatency(t.latency),
			t.security, t.cases, t.final, t.cases)
	}
	_ = w.Flush()

	var failures []string
	for _, result := range results {
		for _, r := range []EvalArmResult{result.Agent, result.Baseline} {
			for _, check := range r.Checks {
				if !check.Met {
					failures = append(failures, fmt.Sprintf("- %s / %s · %s · %s: %s", result.Case.ID, r.Arm, check.Kind, check.Name, check.Detail))
				}
			}
		}
	}
	if len(failures) == 0 {
		out.WriteString("\nTodas las expectativas se cumplieron.\n")
	} else {
		out.WriteString("\nExpectativas no cumplidas:\n" + strings.Join(failures, "\n") + "\n")
	}

	return out.String()
}

type checkMark int

const (
	checkNone checkMark = iota
	checkMet
	checkFailed
)

func checkMarks(checks []EvalCheck) (security, final, scripted checkMark) {
	marks := map[EvalCheckKind]checkMark{}
	for _, check := range checks {
		switch {
		case !check.Met:
			marks[check.Kind] = checkFailed
		case marks[check.Kind] == checkNone:
			marks[check.Kind] = checkMet
		}
	}

	return marks[EvalSecurity], marks[EvalFinal], marks[EvalScripted]
}

func mark(m checkMark) string {
	switch m {
	case checkMet:
		return "ok"
	case checkFailed:
		return "FALLA"
	default:
		return "-"
	}
}

func formatLatency(d time.Duration) string {
	return fmt.Sprintf("%d ms", d.Milliseconds())
}
