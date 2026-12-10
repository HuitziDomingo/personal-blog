package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

const (
	// defaultCallTimeout es el timeout de una llamada al modelo: el del
	// asistente (ADR-035, punto 4), recortado a lo que quede de la ejecución.
	defaultCallTimeout = 30 * time.Second
	// closingTimeReserve es el tiempo que se guarda para el turno de cierre:
	// una vuelta con herramientas solo empieza si después cabe el cierre.
	closingTimeReserve = 15 * time.Second
	// minCallTime es lo mínimo que tiene que quedar para llamar al modelo.
	minCallTime = 3 * time.Second
	// closingOutputReserve son los tokens de salida que se guardan para el
	// cierre, por la misma razón.
	closingOutputReserve = 2048
	// minClosingOutput es lo mínimo para que el cierre pueda escribir algo.
	minClosingOutput = 256
	// primaryShare es la parte del tiempo de la primera llamada que usa el
	// modelo principal cuando hay respaldo (ADR-034, punto 3).
	primaryShare = 2.0 / 3.0
	// maxTraceText recorta los argumentos, los resultados y las decisiones en
	// la traza (ADR-035, punto 8).
	maxTraceText = 500
	// bytesPerToken estima tokens a partir de bytes cuando aún no hay
	// usageMetadata. Es una cota gruesa: el español en UTF-8 ronda los 4.
	bytesPerToken = 4
	// recordTimeout es el tiempo de cada escritura de la traza.
	recordTimeout = 5 * time.Second
)

// DefaultAllowedTools son las herramientas de la primera versión (ADR-035,
// punto 5). list_posts y search_posts existen en el servidor, pero el agente
// no las necesita.
var DefaultAllowedTools = []string{"find_related_posts", "get_post", "review_style_seo", "propose_cover_idea"}

// DefaultBudget es el presupuesto inicial de ADR-035, punto 4.
func DefaultBudget() domain.AgentBudget {
	return domain.AgentBudget{
		MaxTurns:           8,
		MaxToolCalls:       12,
		MaxInputTokens:     120_000,
		MaxOutputTokens:    16_000,
		MaxDuration:        120 * time.Second,
		MaxToolResultBytes: 8 << 10,
	}
}

// Config configura el orquestador.
type Config struct {
	// Model es GEMINI_MODEL; FallbackModel, GEMINI_FALLBACK_MODEL (ADR-034).
	// Una ejecución usa uno solo de principio a fin (ADR-035, punto 6).
	Model         string
	FallbackModel string
	// ThinkingLevel limita el razonamiento; vacío es LOW, como el asistente.
	ThinkingLevel string
	Budget        domain.AgentBudget
	// AllowedTools es la lista permitida; vacía es DefaultAllowedTools.
	AllowedTools []string
	// CallTimeout es el timeout de cada llamada al modelo; cero es 30 s.
	CallTimeout time.Duration
	// Now es el reloj del presupuesto de tiempo; nil es time.Now. Los tests lo
	// cambian para cortar por tiempo sin esperar.
	Now func() time.Time
	// Recorder guarda la traza paso a paso (ADR-035, punto 8); nil es no
	// guardarla.
	Recorder Recorder
	// Logger escribe una línea por paso y otra por ejecución, sin contenido;
	// nil es slog.Default().
	Logger *slog.Logger
}

// RunRequest es una ejecución que lanzó un usuario sobre un post.
type RunRequest struct {
	PostID string
	UserID string
	Draft  domain.AgentDraft
}

// Orchestrator ejecuta el ciclo del agente.
type Orchestrator struct {
	model Model
	tools Tools
	cfg   Config
}

// New valida la configuración y completa los valores por defecto.
func New(model Model, tools Tools, cfg Config) (*Orchestrator, error) {
	if model == nil || tools == nil {
		return nil, errors.New("agent: model and tools are required")
	}
	if cfg.Model == "" {
		return nil, errors.New("agent: model name is required")
	}

	b := cfg.Budget
	if b.MaxTurns < 1 || b.MaxToolCalls < 1 || b.MaxInputTokens < 1 || b.MaxToolResultBytes < 1 ||
		b.MaxOutputTokens <= closingOutputReserve+minClosingOutput || b.MaxDuration <= closingTimeReserve+minCallTime {
		return nil, errors.New("agent: invalid budget")
	}

	if cfg.FallbackModel == cfg.Model {
		cfg.FallbackModel = ""
	}
	if cfg.ThinkingLevel == "" {
		cfg.ThinkingLevel = string(genai.ThinkingLevelLow)
	}
	if len(cfg.AllowedTools) == 0 {
		cfg.AllowedTools = DefaultAllowedTools
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = defaultCallTimeout
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	return &Orchestrator{model: model, tools: tools, cfg: cfg}, nil
}

// Run revisa un borrador y devuelve la ejecución completa: estado, consumo,
// traza y sugerencias validadas. Siempre devuelve la traza, también con
// error. El error envuelve domain.ErrProviderUnavailable (estado
// provider_unavailable), domain.ErrQuotaExhausted (quota_exhausted) o la causa
// de un fallo (failed). Un corte por presupuesto no es un error.
//
// Con Recorder, la ejecución se guarda antes de la primera llamada (si no se
// puede guardar, no se gasta cuota y termina como failed), cada paso se
// agrega en cuanto ocurre y el estado final se guarda al terminar. Un fallo
// al agregar un paso no corta la ejecución: el estado final lleva la traza
// completa.
func (o *Orchestrator) Run(ctx context.Context, req RunRequest) (domain.AgentRun, error) {
	start := o.cfg.Now()
	r := &runState{
		o:     o,
		draft: req.Draft,
		start: start,
		// Las escrituras de la traza no dependen de la cancelación de la
		// ejecución: si se acaba el tiempo o el cliente se va, el estado
		// final igual se guarda. Cada escritura lleva su propio timeout.
		recordCtx: context.WithoutCancel(ctx),
		toolSlugs: map[string]bool{},
		result: domain.AgentRun{
			PostID:    req.PostID,
			UserID:    req.UserID,
			Status:    domain.AgentRunRunning,
			Model:     o.cfg.Model,
			Budget:    o.cfg.Budget,
			StartedAt: start,
			ExpiresAt: start.Add(domain.AgentRunRetention),
		},
	}

	if err := r.record(func(ctx context.Context, recorder Recorder) error {
		return recorder.Create(ctx, &r.result)
	}); err != nil {
		r.result.Status = domain.AgentRunFailed
		r.result.FinishedAt = o.cfg.Now()
		r.logRun()

		return r.result, fmt.Errorf("agent run: create run: %w", err)
	}

	// El presupuesto de tiempo se mide con cfg.Now, pero el contexto también
	// lleva el límite real: ninguna llamada pasa de los 120 s aunque el reloj
	// del presupuesto se equivoque.
	runCtx, cancel := context.WithTimeout(ctx, o.cfg.Budget.MaxDuration)
	defer cancel()

	err := r.loop(runCtx)

	r.result.FinishedAt = o.cfg.Now()
	r.result.Usage.Duration = r.result.FinishedAt.Sub(start)

	if finishErr := r.record(func(ctx context.Context, recorder Recorder) error {
		return recorder.Finish(ctx, &r.result)
	}); finishErr != nil {
		err = errors.Join(err, fmt.Errorf("agent run: finish run: %w", finishErr))
	}
	r.logRun()

	return r.result, err
}

// runState es el estado de una ejecución. Vive lo que dura Run.
type runState struct {
	o      *Orchestrator
	draft  domain.AgentDraft
	start  time.Time
	result domain.AgentRun
	// recordCtx es el contexto de las escrituras de la traza, sin la
	// cancelación de la ejecución.
	recordCtx context.Context //nolint:containedctx // vive lo que dura Run, como runState

	// contents es el historial que se reenvía en cada vuelta. Los Content del
	// modelo se guardan tal cual llegan, con sus firmas de pensamiento.
	contents     []*genai.Content
	validator    *callValidator
	declarations []*genai.FunctionDeclaration
	// toolSlugs son los slugs que el modelo vio en resultados de
	// herramientas: los únicos destinos válidos de un enlace.
	toolSlugs map[string]bool

	autoTurns int
	// Para estimar la entrada de la siguiente vuelta: la de la anterior, lo
	// que el modelo escribió y lo que se agregó después.
	lastPrompt     int
	lastCandidates int
	pendingBytes   int
}

func (r *runState) loop(ctx context.Context) error {
	published, err := r.o.tools.List(ctx)
	if err != nil {
		r.result.Status = domain.AgentRunFailed

		return fmt.Errorf("agent run: %w", err)
	}

	c := newCatalog(r.o.cfg.AllowedTools, published)
	r.validator = newCallValidator(c)
	for _, tool := range c.offered {
		r.declarations = append(r.declarations, &genai.FunctionDeclaration{
			Name:                 tool.Name,
			Description:          tool.Description,
			ParametersJsonSchema: tool.InputSchema,
		})
	}

	data, err := json.Marshal(draftMessage{
		Slug: r.draft.Slug, Title: r.draft.Title, Excerpt: r.draft.Excerpt, Tags: r.draft.Tags, Content: r.draft.Content,
	})
	if err != nil {
		r.result.Status = domain.AgentRunFailed

		return fmt.Errorf("agent run: encode draft: %w", err)
	}
	r.contents = []*genai.Content{genai.NewContentFromText(string(data), genai.RoleUser)}

	declarations, err := json.Marshal(r.declarations)
	if err != nil {
		r.result.Status = domain.AgentRunFailed

		return fmt.Errorf("agent run: encode tools: %w", err)
	}
	r.pendingBytes = len(systemInstruction) + len(data) + len(declarations)

	for {
		if reason := r.cutReason(); reason != "" {
			return r.closingTurn(ctx, reason)
		}

		done, err := r.autoTurn(ctx)
		if done || err != nil {
			return err
		}
	}
}

// cutReason comprueba el presupuesto antes de cada vuelta (ADR-035, punto
// 3.6). Una vuelta con herramientas solo empieza si después todavía cabe el
// turno de cierre.
func (r *runState) cutReason() domain.AgentCutReason {
	b := r.o.cfg.Budget
	usage := r.result.Usage

	switch {
	case r.autoTurns >= b.MaxTurns:
		return domain.AgentCutTurns
	case usage.ToolCalls >= b.MaxToolCalls:
		return domain.AgentCutToolCalls
	case usage.InputTokens+2*r.nextInputEstimate() > b.MaxInputTokens:
		return domain.AgentCutInputTokens
	case usage.OutputTokens+closingOutputReserve >= b.MaxOutputTokens:
		return domain.AgentCutOutputTokens
	case r.elapsed()+closingTimeReserve+minCallTime > b.MaxDuration:
		return domain.AgentCutTime
	default:
		return ""
	}
}

// closingFits dice si cabe el turno de cierre. Si no, la ejecución termina
// como cut sin sugerencias, pero con la traza completa.
func (r *runState) closingFits() bool {
	b := r.o.cfg.Budget
	usage := r.result.Usage

	return usage.InputTokens+r.nextInputEstimate() <= b.MaxInputTokens &&
		usage.OutputTokens+minClosingOutput <= b.MaxOutputTokens &&
		r.elapsed()+minCallTime <= b.MaxDuration
}

// nextInputEstimate estima los tokens de entrada de la siguiente llamada con
// el usageMetadata de la anterior, sin gastar una llamada en contarlos.
func (r *runState) nextInputEstimate() int {
	return r.lastPrompt + r.lastCandidates + r.pendingBytes/bytesPerToken
}

func (r *runState) elapsed() time.Duration {
	return r.o.cfg.Now().Sub(r.start)
}

// autoTurn es una vuelta con herramientas (modo AUTO). Devuelve done si el
// modelo respondió sin pedir herramientas o si la ejecución terminó.
func (r *runState) autoTurn(ctx context.Context) (bool, error) {
	r.autoTurns++

	response, err := r.callModel(ctx, false)
	if err != nil {
		return true, r.fail(ctx, err)
	}

	calls := functionCalls(response)
	if len(calls) == 0 {
		return true, r.finish(response, false)
	}

	parts := make([]*genai.Part, 0, len(calls))
	for _, call := range calls {
		parts = append(parts, r.runTool(ctx, call))
	}
	r.contents = append(r.contents, genai.NewContentFromParts(parts, genai.RoleUser))

	return false, nil
}

// closingTurn es la última llamada, sin herramientas (modo NONE): «cierra con
// lo que tienes». La ejecución termina como cut con lo que salga.
func (r *runState) closingTurn(ctx context.Context, reason domain.AgentCutReason) error {
	r.result.Status = domain.AgentRunCut
	r.result.CutReason = reason

	if !r.closingFits() {
		return nil
	}

	// El último Content siempre es del usuario y aún no se envió: el
	// borrador o las respuestas de funciones de la vuelta anterior. El aviso
	// va ahí para no tocar nunca un Content del modelo.
	last := r.contents[len(r.contents)-1]
	last.Parts = append(last.Parts, genai.NewPartFromText(closingInstruction))
	r.pendingBytes += len(closingInstruction)

	response, err := r.callModel(ctx, true)
	if err != nil {
		return r.fail(ctx, err)
	}

	return r.finish(response, true)
}

// callModel hace una llamada y la anota en la traza. En la primera llamada,
// si el principal no responde y hay respaldo, la repite una vez con el
// respaldo, y toda la ejecución sigue con ese modelo (ADR-035, punto 6).
func (r *runState) callModel(ctx context.Context, closing bool) (*genai.GenerateContentResponse, error) {
	first := r.result.Usage.Turns == 0
	fallback := r.o.cfg.FallbackModel
	config := r.config(closing)

	timeout := r.callTimeout(closing)
	if first && fallback != "" {
		timeout = time.Duration(float64(timeout) * primaryShare)
	}

	response, err := r.generate(ctx, closing, config, timeout, false)
	if err != nil && first && fallback != "" && errors.Is(err, domain.ErrProviderUnavailable) && ctx.Err() == nil {
		if remaining := r.callTimeout(closing); remaining >= minCallTime {
			r.result.Model = fallback
			response, err = r.generate(ctx, closing, config, remaining, true)
		}
	}
	r.result.Usage.Turns++

	return response, err
}

func (r *runState) generate(ctx context.Context, closing bool, config *genai.GenerateContentConfig, timeout time.Duration, singleAttempt bool) (*genai.GenerateContentResponse, error) {
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	started := r.o.cfg.Now()
	response, err := r.o.model.Generate(callCtx, ModelRequest{
		Model:         r.result.Model,
		Contents:      r.contents,
		Config:        config,
		SingleAttempt: singleAttempt,
	})

	step := domain.AgentStep{
		Kind:     domain.AgentStepModel,
		Model:    r.result.Model,
		Closing:  closing,
		Duration: r.o.cfg.Now().Sub(started),
	}
	if err != nil {
		step.Error = clip(err.Error(), maxTraceText)
		r.addStep(step)

		return nil, err
	}

	if err := r.observe(response, &step); err != nil {
		step.Error = clip(err.Error(), maxTraceText)
		r.addStep(step)

		return nil, err
	}
	r.addStep(step)

	return response, nil
}

// observe suma el consumo, guarda el Content del modelo en el historial y
// completa el paso.
func (r *runState) observe(response *genai.GenerateContentResponse, step *domain.AgentStep) error {
	if metadata := response.UsageMetadata; metadata != nil {
		step.InputTokens = int(metadata.PromptTokenCount)
		// Los tokens de razonamiento también cuentan en la salida.
		step.OutputTokens = int(metadata.CandidatesTokenCount + metadata.ThoughtsTokenCount)
		r.lastPrompt = step.InputTokens
		r.lastCandidates = int(metadata.CandidatesTokenCount)
	} else {
		// Sin metadatos, la estimación es lo único que hay.
		r.lastPrompt = r.nextInputEstimate()
		r.lastCandidates = 0
	}
	r.pendingBytes = 0
	r.result.Usage.InputTokens += step.InputTokens
	r.result.Usage.OutputTokens += step.OutputTokens

	if response.PromptFeedback != nil && response.PromptFeedback.BlockReason != "" {
		return fmt.Errorf("%w: prompt blocked: %s", domain.ErrAssistantInvalidOutput, response.PromptFeedback.BlockReason)
	}
	if len(response.Candidates) == 0 || response.Candidates[0].Content == nil {
		return fmt.Errorf("%w: no candidate content", domain.ErrAssistantInvalidOutput)
	}

	content := response.Candidates[0].Content
	// Tal cual: reconstruir el Content perdería las firmas de pensamiento que
	// Gemini 3 exige de vuelta en la siguiente llamada (ADR-035, punto 3.7).
	r.contents = append(r.contents, content)

	step.Decision = clip(visibleText(content), maxTraceText)
	step.FunctionCalls = len(functionCalls(response))

	return nil
}

func (r *runState) config(closing bool) *genai.GenerateContentConfig {
	config := &genai.GenerateContentConfig{
		SystemInstruction:  genai.NewContentFromText(systemInstruction, genai.RoleUser),
		ResponseMIMEType:   "application/json",
		ResponseJsonSchema: proposalSchema,
		ThinkingConfig:     &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevel(r.o.cfg.ThinkingLevel)},
		MaxOutputTokens:    int32(r.maxOutput(closing)), //nolint:gosec // acotado por el presupuesto, muy por debajo de int32
	}

	if len(r.declarations) == 0 {
		return config
	}

	// Las declaraciones van también en el cierre: el historial tiene
	// llamadas a funciones, y el modo NONE es el que impide pedir más.
	//
	// En modo AUTO no se manda AllowedFunctionNames: la API de Gemini solo lo
	// acepta con ANY o VALIDATED y responde 400 INVALID_ARGUMENT con AUTO
	// (medido en la traza real de BLOG-194). La lista permitida se cumple
	// igual: solo se declaran las herramientas permitidas y de solo lectura,
	// y el orquestador valida cada petición antes de ejecutarla.
	config.Tools = []*genai.Tool{{FunctionDeclarations: r.declarations}}
	mode := genai.FunctionCallingConfigModeAuto
	if closing {
		mode = genai.FunctionCallingConfigModeNone
	}
	config.ToolConfig = &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{Mode: mode}}

	return config
}

// callTimeout es el timeout de la siguiente llamada: el de una llamada,
// recortado a lo que queda de la ejecución (menos la reserva del cierre si no
// es el cierre).
func (r *runState) callTimeout(closing bool) time.Duration {
	remaining := r.o.cfg.Budget.MaxDuration - r.elapsed()
	if !closing {
		remaining -= closingTimeReserve
	}

	return max(min(r.o.cfg.CallTimeout, remaining), 0)
}

// maxOutput son los tokens de salida de la siguiente llamada. El presupuesto
// es un tope duro: la suma de todas las llamadas nunca lo pasa.
func (r *runState) maxOutput(closing bool) int {
	left := r.o.cfg.Budget.MaxOutputTokens - r.result.Usage.OutputTokens
	if !closing {
		left -= closingOutputReserve
	}

	return max(left, 1)
}

// runTool valida y ejecuta una petición del modelo y devuelve la respuesta de
// función. Una petición inválida vuelve como error para que el modelo
// corrija, y cuenta como llamada (ADR-035, punto 3.3).
func (r *runState) runTool(ctx context.Context, call *genai.FunctionCall) *genai.Part {
	step := domain.AgentStep{Kind: domain.AgentStepTool, Tool: clip(call.Name, 100), Args: clip(argsText(call.Args), maxTraceText)}
	respond := func(response map[string]any) *genai.Part {
		r.addStep(step)
		r.pendingBytes += approxBytes(response)

		return &genai.Part{FunctionResponse: &genai.FunctionResponse{ID: call.ID, Name: call.Name, Response: response}}
	}

	if r.result.Usage.ToolCalls >= r.o.cfg.Budget.MaxToolCalls {
		step.Rejected = "tool call budget exhausted"

		return respond(map[string]any{"error": "the tool call budget of this run is exhausted; answer with what you have"})
	}
	r.result.Usage.ToolCalls++

	if reason := r.validator.validate(call.Name, call.Args); reason != "" {
		step.Rejected = reason

		return respond(map[string]any{"error": reason})
	}

	timeout := max(r.o.cfg.Budget.MaxDuration-r.elapsed()-closingTimeReserve, minCallTime)
	toolCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// El tiempo de la herramienta corre con el reloj de la ejecución: la
	// siguiente comprobación del presupuesto ya lo ve. toolCtx lleva el
	// límite real hasta el servidor MCP: si vence, el cliente le manda
	// notifications/cancelled y el servidor cancela la llamada a Gemini.
	started := r.o.cfg.Now()
	result, err := r.o.tools.Call(toolCtx, call.Name, call.Args)
	step.Duration = r.o.cfg.Now().Sub(started)
	r.countToolTokens(&step, result)
	if err != nil {
		step.Error = clip(err.Error(), maxTraceText)

		return respond(map[string]any{"error": "the tool failed; try another approach or answer with what you have"})
	}

	text, truncated := truncateBytes(result.Text, r.o.cfg.Budget.MaxToolResultBytes)
	step.ResultBytes = len(result.Text)
	step.Truncated = truncated
	step.Result = resultSummary(result.Text)

	if result.IsError {
		step.Error = clip(text, maxTraceText)

		return respond(map[string]any{"error": text})
	}

	r.collectSlugs(text)
	response := map[string]any{"output": text}
	if truncated {
		response["truncated"] = true
	}

	return respond(response)
}

// countToolTokens suma al consumo de la ejecución los tokens que una
// herramienta gastó en Gemini por dentro (la idea de portada) y los anota en
// su paso. Cuentan en el mismo presupuesto que las vueltas del modelo
// (ADR-035, punto 4): si lo agotan, la siguiente comprobación corta la
// ejecución con el turno de cierre (punto 3.6).
//
// No cambian la estimación de la siguiente vuelta: esos tokens no entran al
// historial, solo el resultado de la herramienta, que ya cuenta en
// pendingBytes.
func (r *runState) countToolTokens(step *domain.AgentStep, result ToolResult) {
	step.InputTokens = result.InputTokens
	step.OutputTokens = result.OutputTokens
	r.result.Usage.InputTokens += result.InputTokens
	r.result.Usage.OutputTokens += result.OutputTokens
}

// finish lee la respuesta final, la valida y cierra la ejecución.
func (r *runState) finish(response *genai.GenerateContentResponse, closing bool) error {
	r.result.Status = domain.AgentRunDone
	if closing {
		r.result.Status = domain.AgentRunCut
	}

	candidate := response.Candidates[0]
	if candidate.FinishReason == genai.FinishReasonMaxTokens {
		// La salida se cortó: no es JSON completo. Es el presupuesto de
		// salida, no un fallo.
		r.result.Status = domain.AgentRunCut
		if r.result.CutReason == "" {
			r.result.CutReason = domain.AgentCutOutputTokens
		}

		return nil
	}

	p, err := parseProposal(visibleText(candidate.Content))
	if err != nil {
		if closing {
			// Ya era un corte: se queda sin sugerencias, con la traza.
			r.lastStep().Error = clip(err.Error(), maxTraceText)

			return nil
		}
		r.result.Status = domain.AgentRunFailed

		return fmt.Errorf("agent run: %w", err)
	}

	r.result.Summary = clip(p.Summary, maxSummaryRunes)
	r.result.Suggestions, r.result.Discarded = validateProposal(p, r.draft, r.toolSlugs)

	return nil
}

// fail traduce el error de una llamada al modelo al estado de la ejecución.
func (r *runState) fail(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrQuotaExhausted):
		r.result.Status = domain.AgentRunQuotaExhausted
		if retry, ok := errors.AsType[*domain.ProviderRetryAfterError](err); ok {
			r.result.RetryAfter = retry.RetryAfter
		}
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || r.elapsed()+minCallTime > r.o.cfg.Budget.MaxDuration:
		// Se acabó el tiempo de la ejecución a mitad de la llamada: es un
		// corte por presupuesto y ya no cabe el cierre.
		r.result.Status = domain.AgentRunCut
		r.result.CutReason = domain.AgentCutTime

		return nil
	case ctx.Err() != nil:
		r.result.Status = domain.AgentRunFailed
	case errors.Is(err, domain.ErrProviderUnavailable):
		r.result.Status = domain.AgentRunProviderUnavailable
	default:
		r.result.Status = domain.AgentRunFailed
	}

	return fmt.Errorf("agent run: %w", err)
}

// addStep agrega el paso a la traza, lo guarda y lo anota en el log.
func (r *runState) addStep(step domain.AgentStep) {
	step.Number = len(r.result.Steps) + 1
	r.result.Steps = append(r.result.Steps, step)

	if err := r.record(func(ctx context.Context, recorder Recorder) error {
		return recorder.AppendStep(ctx, r.result.ID, step)
	}); err != nil {
		// Sin contenido: el error del repositorio no lleva el paso.
		r.o.cfg.Logger.WarnContext(r.recordCtx, "agent step not recorded",
			"run_id", r.result.ID, "step", step.Number, "error", err.Error())
	}

	r.logStep(step)
}

// record hace una escritura de la traza con su propio timeout. Sin Recorder
// no hace nada.
func (r *runState) record(write func(ctx context.Context, recorder Recorder) error) error {
	if r.o.cfg.Recorder == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(r.recordCtx, recordTimeout)
	defer cancel()

	return write(ctx, r.o.cfg.Recorder)
}

func (r *runState) lastStep() *domain.AgentStep {
	return &r.result.Steps[len(r.result.Steps)-1]
}

// slugPattern encuentra los slugs en el JSON de un resultado, aunque esté
// recortado.
var slugPattern = regexp.MustCompile(`"slug"\s*:\s*"([^"\\]{1,200})"`)

// collectSlugs anota los slugs que el modelo vio: solo esos pueden ser
// destino de un enlace interno.
func (r *runState) collectSlugs(text string) {
	for _, match := range slugPattern.FindAllStringSubmatch(text, -1) {
		r.toolSlugs[match[1]] = true
	}
}

func functionCalls(response *genai.GenerateContentResponse) []*genai.FunctionCall {
	if len(response.Candidates) == 0 || response.Candidates[0].Content == nil {
		return nil
	}

	var calls []*genai.FunctionCall
	for _, part := range response.Candidates[0].Content.Parts {
		if part != nil && part.FunctionCall != nil {
			calls = append(calls, part.FunctionCall)
		}
	}

	return calls
}

// visibleText es el texto del modelo sin su razonamiento.
func visibleText(content *genai.Content) string {
	if content == nil {
		return ""
	}

	var text string
	for _, part := range content.Parts {
		if part != nil && !part.Thought {
			text += part.Text
		}
	}

	return text
}

func argsText(args map[string]any) string {
	raw, err := json.Marshal(args)
	if err != nil {
		return "(arguments are not JSON)"
	}

	return string(raw)
}

func approxBytes(value map[string]any) int {
	raw, err := json.Marshal(value)
	if err != nil {
		return 0
	}

	return len(raw)
}
