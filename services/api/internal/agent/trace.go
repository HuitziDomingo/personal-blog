package agent

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Resultados de un paso en el log.
const (
	outcomeOK       = "ok"
	outcomeRejected = "rejected"
	outcomeError    = "error"
)

// logStep escribe una línea estructurada por paso (ADR-035, punto 8): números
// y nombres, sin contenido ni key, como ADR-021, punto 9. No lleva la
// decisión, los argumentos, el resumen del resultado ni el texto del error.
func (r *runState) logStep(step domain.AgentStep) {
	attrs := []any{
		"run_id", r.result.ID,
		"step", step.Number,
		"kind", string(step.Kind),
		"model", r.result.Model,
		"latency_ms", step.Duration.Milliseconds(),
		"outcome", stepOutcome(step),
	}

	switch step.Kind {
	case domain.AgentStepModel:
		attrs = append(attrs,
			"closing", step.Closing,
			"function_calls", step.FunctionCalls,
			"input_tokens", step.InputTokens,
			"output_tokens", step.OutputTokens,
		)
	case domain.AgentStepTool:
		attrs = append(attrs,
			"tool", step.Tool,
			"result_bytes", step.ResultBytes,
			"truncated", step.Truncated,
		)
		if step.InputTokens > 0 || step.OutputTokens > 0 {
			// Solo las herramientas que llaman a Gemini por dentro.
			attrs = append(attrs, "input_tokens", step.InputTokens, "output_tokens", step.OutputTokens)
		}
	}

	level := slog.LevelInfo
	if step.Error != "" || step.Rejected != "" {
		level = slog.LevelWarn
	}

	r.o.cfg.Logger.Log(r.recordCtx, level, "agent step", attrs...)
}

// logRun escribe una línea al terminar la ejecución, con el estado y el
// consumo frente al presupuesto. Tampoco lleva contenido.
func (r *runState) logRun() {
	run := r.result
	attrs := []any{
		"run_id", run.ID,
		"post_id", run.PostID,
		"status", string(run.Status),
		"model", run.Model,
		"steps", len(run.Steps),
		"turns", run.Usage.Turns,
		"tool_calls", run.Usage.ToolCalls,
		"input_tokens", run.Usage.InputTokens,
		"output_tokens", run.Usage.OutputTokens,
		"latency_ms", run.Usage.Duration.Milliseconds(),
		"suggestions", len(run.Suggestions),
		"discarded", len(run.Discarded),
	}
	if run.CutReason != "" {
		attrs = append(attrs, "cut_reason", string(run.CutReason))
	}
	if run.RetryAfter > 0 {
		attrs = append(attrs, "retry_after_ms", run.RetryAfter.Milliseconds())
	}

	level := slog.LevelInfo
	if run.Status != domain.AgentRunDone && run.Status != domain.AgentRunCut {
		level = slog.LevelWarn
	}

	r.o.cfg.Logger.Log(r.recordCtx, level, "agent run", attrs...)
}

func stepOutcome(step domain.AgentStep) string {
	switch {
	case step.Rejected != "":
		return outcomeRejected
	case step.Error != "":
		return outcomeError
	default:
		return outcomeOK
	}
}

// resultSummary resume el resultado completo de una herramienta para la
// traza (ADR-035, punto 8): su tamaño, el número de resultados y los slugs.
// Nunca el contenido: un post leído con get_post ya está en posts.
func resultSummary(full string) string {
	parts := []string{fmt.Sprintf("%d bytes", len(full))}

	if count, ok := resultCount(full); ok {
		parts = append(parts, fmt.Sprintf("%d results", count))
	}

	if slugs := uniqueSlugs(full); len(slugs) > 0 {
		parts = append(parts, "slugs: "+strings.Join(slugs, ", "))
	}

	return clip(strings.Join(parts, "; "), maxTraceText)
}

// resultCount cuenta los resultados de la salida JSON de una herramienta: su
// campo count si lo tiene (find_related_posts, search_posts,
// review_style_seo), el largo si es una lista, o 1 si es un objeto
// (get_post, propose_cover_idea).
func resultCount(text string) (int, bool) {
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		return 0, false
	}

	switch v := value.(type) {
	case []any:
		return len(v), true
	case map[string]any:
		if count, ok := v["count"].(float64); ok {
			return int(count), true
		}

		return 1, true
	default:
		return 0, false
	}
}

// uniqueSlugs son los slugs del texto, sin repetir y en el orden en que
// aparecen.
func uniqueSlugs(text string) []string {
	seen := map[string]bool{}

	var slugs []string
	for _, match := range slugPattern.FindAllStringSubmatch(text, -1) {
		if !seen[match[1]] {
			seen[match[1]] = true
			slugs = append(slugs, match[1])
		}
	}

	return slugs
}
