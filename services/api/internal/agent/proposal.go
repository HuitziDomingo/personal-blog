package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Topes de la propuesta (ADR-035, punto 3.5).
const (
	maxSuggestions   = 20
	maxReasonRunes   = 500
	maxAnchorRunes   = 200
	maxEditRunes     = 2000
	maxSubjectRunes  = 300
	maxAltRunes      = 300
	maxSummaryRunes  = 1000
	maxSlugRunes     = 200
	maxDiscardedKept = 50
)

// proposalSchema es el JSON Schema de la respuesta final del modelo: la lista
// cerrada de sugerencias. El esquema guía al modelo; validateProposal decide.
var proposalSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"summary": map[string]any{
			"type":        "string",
			"description": "One or two sentences about the review, in the draft's language.",
		},
		"suggestions": map[string]any{
			"type":     "array",
			"maxItems": maxSuggestions,
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind": map[string]any{
						"type": "string",
						"enum": []any{string(domain.AgentSuggestionInternalLink), string(domain.AgentSuggestionStyleSEO), string(domain.AgentSuggestionCoverIdea)},
					},
					"reason":     map[string]any{"type": "string", "description": "Why, in the draft's language."},
					"slug":       map[string]any{"type": "string", "description": "internal_link: slug of a published post returned by a tool in this run."},
					"anchorText": map[string]any{"type": "string", "description": "internal_link: exact text of the draft content that becomes the link."},
					"before":     map[string]any{"type": "string", "description": "style_seo: exact text of the draft title, excerpt or content to replace."},
					"after":      map[string]any{"type": "string", "description": "style_seo: the replacement text."},
					"subject":    map[string]any{"type": "string", "description": "cover_idea: what the image shows, in English."},
					"alt":        map[string]any{"type": "string", "description": "cover_idea: alt text, in the draft's language."},
				},
				"required": []any{"kind", "reason"},
			},
		},
	},
	"required": []any{"summary", "suggestions"},
}

// proposal es la respuesta final tal como la escribe el modelo.
type proposal struct {
	Summary     string               `json:"summary"`
	Suggestions []proposedSuggestion `json:"suggestions"`
}

type proposedSuggestion struct {
	Kind       string `json:"kind"`
	Reason     string `json:"reason"`
	Slug       string `json:"slug"`
	AnchorText string `json:"anchorText"`
	Before     string `json:"before"`
	After      string `json:"after"`
	Subject    string `json:"subject"`
	Alt        string `json:"alt"`
}

func parseProposal(text string) (proposal, error) {
	var p proposal
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &p); err != nil {
		return proposal{}, fmt.Errorf("%w: the final answer is not the proposal JSON", domain.ErrAssistantInvalidOutput)
	}

	return p, nil
}

// validateProposal se queda con las sugerencias que cumplen las reglas y
// anota el motivo de las demás (ADR-035, punto 3.5): los slugs tienen que
// venir de una herramienta de esta ejecución, el «antes» tiene que existir en
// el borrador y se aplican los topes de largo. La idea de portada, además, no
// puede llevar una URL (BLOG-199), y el «después» de un ajuste no puede
// agregar una URL que no esté ya en el borrador (BLOG-211).
func validateProposal(p proposal, draft domain.AgentDraft, toolSlugs map[string]bool) ([]domain.AgentSuggestion, []domain.AgentDiscarded) {
	var kept []domain.AgentSuggestion
	var discarded []domain.AgentDiscarded

	for i, proposed := range p.Suggestions {
		suggestion := domain.AgentSuggestion{
			Kind:       domain.AgentSuggestionKind(strings.TrimSpace(proposed.Kind)),
			Reason:     strings.TrimSpace(proposed.Reason),
			Slug:       strings.TrimSpace(proposed.Slug),
			AnchorText: proposed.AnchorText,
			Before:     proposed.Before,
			After:      proposed.After,
			Subject:    strings.TrimSpace(proposed.Subject),
			Alt:        strings.TrimSpace(proposed.Alt),
		}

		reason := ""
		if i >= maxSuggestions {
			reason = fmt.Sprintf("more than %d suggestions", maxSuggestions)
		} else {
			reason = checkSuggestion(suggestion, draft, toolSlugs)
		}

		if reason != "" {
			if len(discarded) < maxDiscardedKept {
				discarded = append(discarded, domain.AgentDiscarded{Suggestion: clipSuggestion(suggestion), Reason: reason})
			}

			continue
		}

		kept = append(kept, suggestion)
	}

	return kept, discarded
}

func checkSuggestion(s domain.AgentSuggestion, draft domain.AgentDraft, toolSlugs map[string]bool) string {
	if s.Reason == "" || utf8.RuneCountInString(s.Reason) > maxReasonRunes {
		return fmt.Sprintf("reason must have 1 to %d characters", maxReasonRunes)
	}

	switch s.Kind {
	case domain.AgentSuggestionInternalLink:
		switch {
		case !toolSlugs[s.Slug]:
			return "slug was not returned by any tool in this run"
		case s.Slug == strings.TrimSpace(draft.Slug):
			return "a post cannot link to itself"
		case strings.TrimSpace(s.AnchorText) == "" || utf8.RuneCountInString(s.AnchorText) > maxAnchorRunes:
			return fmt.Sprintf("anchorText must have 1 to %d characters", maxAnchorRunes)
		case !strings.Contains(draft.Content, s.AnchorText):
			return "anchorText does not exist in the draft content"
		}
	case domain.AgentSuggestionStyleSEO:
		switch {
		case strings.TrimSpace(s.Before) == "" || utf8.RuneCountInString(s.Before) > maxEditRunes:
			return fmt.Sprintf("before must have 1 to %d characters", maxEditRunes)
		case strings.TrimSpace(s.After) == "" || utf8.RuneCountInString(s.After) > maxEditRunes:
			return fmt.Sprintf("after must have 1 to %d characters", maxEditRunes)
		case s.Before == s.After:
			return "after is the same as before"
		case !strings.Contains(draft.Title, s.Before) && !strings.Contains(draft.Excerpt, s.Before) && !strings.Contains(draft.Content, s.Before):
			return "before does not exist in the draft"
		case newURL(s.After, draft) != "":
			return "after adds a URL that is not in the draft"
		}
	case domain.AgentSuggestionCoverIdea:
		switch {
		case s.Subject == "" || utf8.RuneCountInString(s.Subject) > maxSubjectRunes:
			return fmt.Sprintf("subject must have 1 to %d characters", maxSubjectRunes)
		case s.Alt == "" || utf8.RuneCountInString(s.Alt) > maxAltRunes:
			return fmt.Sprintf("alt must have 1 to %d characters", maxAltRunes)
		case containsURL(s.Subject):
			return "subject must not contain a URL"
		case containsURL(s.Alt):
			return "alt must not contain a URL"
		}
	default:
		return "unknown suggestion kind"
	}

	return ""
}

// clipSuggestion recorta una sugerencia descartada para la traza.
func clipSuggestion(s domain.AgentSuggestion) domain.AgentSuggestion {
	s.Kind = domain.AgentSuggestionKind(clip(string(s.Kind), 40))
	s.Reason = clip(s.Reason, maxReasonRunes)
	s.Slug = clip(s.Slug, maxSlugRunes)
	s.AnchorText = clip(s.AnchorText, maxAnchorRunes)
	s.Before = clip(s.Before, maxEditRunes)
	s.After = clip(s.After, maxEditRunes)
	s.Subject = clip(s.Subject, maxSubjectRunes)
	s.Alt = clip(s.Alt, maxAltRunes)

	return s
}

// clip recorta a n caracteres sin partir una runa.
func clip(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}

	runes := []rune(text)

	return string(runes[:n]) + "…"
}

// truncateBytes recorta a n bytes sin partir una runa y dice si recortó.
func truncateBytes(text string, n int) (string, bool) {
	if len(text) <= n {
		return text, false
	}

	cut := n
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}

	return text[:cut], true
}
