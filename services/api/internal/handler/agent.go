package handler

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/handler/gen"
)

const detailAgentDisabled = "editorial agent is disabled"

// agentRunsPattern reconoce la ruta de las ejecuciones de un post. Con POST
// es la única que lanza el agente: la que tiene sus buckets y su deadline.
var agentRunsPattern = regexp.MustCompile(`^/api/v1/admin/posts/[^/]+/agent-runs$`)

func isAgentLaunch(request *http.Request) bool {
	return request.Method == http.MethodPost && agentRunsPattern.MatchString(request.URL.Path)
}

// Agent es lo que los handlers necesitan del agente editorial (ADR-035).
type Agent interface {
	Launch(ctx context.Context, userID, postID string, draft domain.AgentDraft) (domain.AgentRun, error)
	Get(ctx context.Context, postID, runID string) (*domain.AgentRun, error)
	List(ctx context.Context, postID string, limit int) ([]*domain.AgentRun, error)
}

// LaunchAgentRun ejecuta el agente sobre el borrador y responde cuando
// termina. El resultado va en el estado de la ejecución, no en el código
// HTTP: una ejecución guardada siempre es 201.
func (s server) LaunchAgentRun(ctx context.Context, request gen.LaunchAgentRunRequestObject) (gen.LaunchAgentRunResponseObject, error) {
	claims, err := requireAdmin(ctx)
	if err != nil {
		return nil, err
	}

	body := request.Body
	run, err := s.agent.Launch(ctx, claims.UserID, request.Id, domain.AgentDraft{
		Title:   body.Title,
		Excerpt: deref(body.Excerpt),
		Tags:    deref(body.Tags),
		Content: body.Content,
	})
	if err != nil {
		return nil, err
	}

	return gen.LaunchAgentRun201JSONResponse(toAgentRun(&run)), nil
}

// GetAgentRun devuelve una ejecución del post con su traza.
func (s server) GetAgentRun(ctx context.Context, request gen.GetAgentRunRequestObject) (gen.GetAgentRunResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	run, err := s.agent.Get(ctx, request.Id, request.RunId)
	if err != nil {
		return nil, err
	}

	return gen.GetAgentRun200JSONResponse(toAgentRun(run)), nil
}

// ListAgentRuns lista las últimas ejecuciones del post, sin la traza.
func (s server) ListAgentRuns(ctx context.Context, request gen.ListAgentRunsRequestObject) (gen.ListAgentRunsResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	runs, err := s.agent.List(ctx, request.Id, int(deref(request.Params.Limit)))
	if err != nil {
		return nil, err
	}

	items := make([]gen.AgentRunSummary, 0, len(runs))
	for _, run := range runs {
		items = append(items, toAgentRunSummary(run))
	}

	return gen.ListAgentRuns200JSONResponse{Items: items}, nil
}

func toAgentRun(run *domain.AgentRun) gen.AgentRun {
	steps := make([]gen.AgentStep, 0, len(run.Steps))
	for _, step := range run.Steps {
		steps = append(steps, toAgentStep(step))
	}

	suggestions := make([]gen.AgentSuggestion, 0, len(run.Suggestions))
	for _, suggestion := range run.Suggestions {
		suggestions = append(suggestions, toAgentSuggestion(suggestion))
	}

	discarded := make([]gen.AgentDiscarded, 0, len(run.Discarded))
	for _, item := range run.Discarded {
		discarded = append(discarded, gen.AgentDiscarded{Suggestion: toAgentSuggestion(item.Suggestion), Reason: item.Reason})
	}

	return gen.AgentRun{
		Id:                run.ID,
		PostId:            run.PostID,
		Status:            gen.AgentRunStatus(run.Status),
		CutReason:         toAgentCutReason(run.CutReason),
		Model:             run.Model,
		Budget:            toAgentBudget(run.Budget),
		Usage:             toAgentUsage(run.Usage),
		Summary:           optional(run.Summary),
		Steps:             steps,
		Suggestions:       suggestions,
		Discarded:         discarded,
		RetryAfterSeconds: toRetryAfterSeconds(run.RetryAfter),
		StartedAt:         run.StartedAt,
		FinishedAt:        optionalTime(run.FinishedAt),
		ExpiresAt:         run.ExpiresAt,
	}
}

func toAgentRunSummary(run *domain.AgentRun) gen.AgentRunSummary {
	return gen.AgentRunSummary{
		Id:                run.ID,
		PostId:            run.PostID,
		Status:            gen.AgentRunStatus(run.Status),
		CutReason:         toAgentCutReason(run.CutReason),
		Model:             run.Model,
		Budget:            toAgentBudget(run.Budget),
		Usage:             toAgentUsage(run.Usage),
		SuggestionCount:   len(run.Suggestions),
		RetryAfterSeconds: toRetryAfterSeconds(run.RetryAfter),
		StartedAt:         run.StartedAt,
		FinishedAt:        optionalTime(run.FinishedAt),
		ExpiresAt:         run.ExpiresAt,
	}
}

func toAgentBudget(budget domain.AgentBudget) gen.AgentBudget {
	return gen.AgentBudget{
		MaxTurns:           budget.MaxTurns,
		MaxToolCalls:       budget.MaxToolCalls,
		MaxInputTokens:     budget.MaxInputTokens,
		MaxOutputTokens:    budget.MaxOutputTokens,
		MaxDurationMs:      budget.MaxDuration.Milliseconds(),
		MaxToolResultBytes: budget.MaxToolResultBytes,
	}
}

func toAgentUsage(usage domain.AgentUsage) gen.AgentUsage {
	return gen.AgentUsage{
		Turns:        usage.Turns,
		ToolCalls:    usage.ToolCalls,
		InputTokens:  usage.InputTokens,
		OutputTokens: usage.OutputTokens,
		DurationMs:   usage.Duration.Milliseconds(),
	}
}

func toAgentStep(step domain.AgentStep) gen.AgentStep {
	out := gen.AgentStep{
		Number:     step.Number,
		Kind:       gen.AgentStepKind(step.Kind),
		Model:      optional(step.Model),
		Decision:   optional(step.Decision),
		Tool:       optional(step.Tool),
		Args:       optional(step.Args),
		Result:     optional(step.Result),
		Rejected:   optional(step.Rejected),
		Error:      optional(step.Error),
		DurationMs: step.Duration.Milliseconds(),
	}

	if step.Kind == domain.AgentStepModel {
		out.Closing = &step.Closing
		out.FunctionCalls = &step.FunctionCalls
		out.InputTokens = &step.InputTokens
		out.OutputTokens = &step.OutputTokens
	}

	if step.Kind == domain.AgentStepTool {
		out.ResultBytes = &step.ResultBytes
		out.Truncated = &step.Truncated
		// Solo las herramientas que llaman a Gemini por dentro gastan tokens
		// (ADR-035, punto 4); en las demás se omiten.
		if step.InputTokens > 0 || step.OutputTokens > 0 {
			out.InputTokens = &step.InputTokens
			out.OutputTokens = &step.OutputTokens
		}
	}

	return out
}

func toAgentSuggestion(suggestion domain.AgentSuggestion) gen.AgentSuggestion {
	return gen.AgentSuggestion{
		Kind:       gen.AgentSuggestionKind(suggestion.Kind),
		Reason:     suggestion.Reason,
		Slug:       optional(suggestion.Slug),
		AnchorText: optional(suggestion.AnchorText),
		Before:     optional(suggestion.Before),
		After:      optional(suggestion.After),
		Subject:    optional(suggestion.Subject),
		Alt:        optional(suggestion.Alt),
	}
}

func toAgentCutReason(reason domain.AgentCutReason) *gen.AgentCutReason {
	if reason == "" {
		return nil
	}

	out := gen.AgentCutReason(reason)

	return &out
}

func optionalTime(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}

	return &value
}

// toRetryAfterSeconds redondea hacia arriba, como la cabecera Retry-After.
func toRetryAfterSeconds(delay time.Duration) *int {
	if delay <= 0 {
		return nil
	}

	seconds := retryAfterSeconds(delay)

	return &seconds
}

// extendAgentWriteDeadline alarga el WriteTimeout del servidor solo para
// lanzar el agente, que responde cuando termina la ejecución: hasta su tiempo
// total más el margen para escribir la respuesta (ADR-035, Consecuencias,
// como «mejorar redacción» en ADR-034, punto 4).
func extendAgentWriteDeadline(timeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		if timeout <= 0 || !isAgentLaunch(c.Request) {
			return
		}

		// Falla si el writer no lo soporta (httptest en los tests).
		_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(timeout + assistantWriteMargin))
	}
}
