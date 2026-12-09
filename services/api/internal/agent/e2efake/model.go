//go:build e2e

// Package e2efake es un agent.Model con guion fijo para los E2E (BLOG-207):
// el orquestador, las herramientas MCP y el service son los reales, y solo el
// modelo es falso. Nunca llama a la red.
//
// Solo existe en el binario compilado con -tags e2e: el de producción y la
// imagen Docker no lo contienen, y no hay variable de entorno que lo active.
package e2efake

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Marcadores del título del borrador que eligen el final de la ejecución.
// Sin marcador, la ejecución termina en done con sugerencias.
const (
	// MarkerCut pide herramientas en cada vuelta hasta agotar MaxTurns: el
	// orquestador hace el turno de cierre y la ejecución termina en cut.
	MarkerCut = "[e2e:cut]"
	// MarkerQuota responde un 429 con Retry-After: quota_exhausted.
	MarkerQuota = "[e2e:quota]"
	// MarkerUnavailable responde un 503 tras los reintentos, también en el
	// modelo de respaldo: provider_unavailable.
	MarkerUnavailable = "[e2e:unavailable]"
	// MarkerFailed responde un rechazo del proveedor: failed.
	MarkerFailed = "[e2e:failed]"
)

// QuotaRetryAfter es el Retry-After del 429 simulado.
const QuotaRetryAfter = 42 * time.Second

// bytesPerToken estima los tokens del usageMetadata simulado.
const bytesPerToken = 4

// Model es el modelo con guion. No guarda estado: cada respuesta se deriva
// de la petición (el borrador, las respuestas de herramientas y el modo de
// tool calling), así que es determinista y seguro entre goroutines.
type Model struct{}

var _ agent.Model = Model{}

// New crea el modelo con guion.
func New() Model {
	return Model{}
}

// Generate responde según el guion.
func (Model) Generate(ctx context.Context, req agent.ModelRequest) (*genai.GenerateContentResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrProviderUnavailable, err)
	}

	d, err := readDraft(req.Contents)
	if err != nil {
		return nil, fmt.Errorf("%w: e2e model: %w", domain.ErrProviderRejected, err)
	}

	switch {
	case strings.Contains(d.Title, MarkerQuota):
		return nil, &domain.ProviderRetryAfterError{
			Err:        fmt.Errorf("%w: e2e model responded 429 RESOURCE_EXHAUSTED", domain.ErrQuotaExhausted),
			RetryAfter: QuotaRetryAfter,
		}
	case strings.Contains(d.Title, MarkerUnavailable):
		return nil, fmt.Errorf("%w: e2e model responded 503 UNAVAILABLE", domain.ErrProviderUnavailable)
	case strings.Contains(d.Title, MarkerFailed):
		return nil, fmt.Errorf("%w: e2e model responded 400 INVALID_ARGUMENT", domain.ErrProviderRejected)
	}

	turns := modelTurns(req.Contents)
	switch {
	case closing(req.Config):
		return respond(req.Contents, proposalPart(d, toolOutputs(req.Contents))), nil
	case turns == 0:
		return respond(req.Contents,
			genai.NewPartFromText("Busco posts relacionados y reviso el estilo del borrador."),
			genai.NewPartFromFunctionCall("find_related_posts", relatedArgs(d, 0)),
			genai.NewPartFromFunctionCall("review_style_seo", map[string]any{
				"title": d.Title, "excerpt": d.Excerpt, "content": d.Content,
			}),
		), nil
	case strings.Contains(d.Title, MarkerCut):
		// Siempre pide otra herramienta: el orquestador corta por vueltas.
		return respond(req.Contents,
			genai.NewPartFromText("Sigo buscando posts relacionados."),
			genai.NewPartFromFunctionCall("find_related_posts", relatedArgs(d, turns)),
		), nil
	default:
		return respond(req.Contents, proposalPart(d, toolOutputs(req.Contents))), nil
	}
}

// draft es el borrador tal como lo manda el orquestador en el primer
// mensaje del usuario.
type draft struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Excerpt string   `json:"excerpt"`
	Tags    []string `json:"tags"`
	Content string   `json:"content"`
}

func readDraft(contents []*genai.Content) (draft, error) {
	if len(contents) == 0 || contents[0] == nil || len(contents[0].Parts) == 0 || contents[0].Parts[0] == nil {
		return draft{}, fmt.Errorf("no draft message")
	}

	var d draft
	if err := json.Unmarshal([]byte(contents[0].Parts[0].Text), &d); err != nil {
		return draft{}, fmt.Errorf("decode draft: %w", err)
	}

	return d, nil
}

// modelTurns cuenta las respuestas del modelo que ya están en el historial.
func modelTurns(contents []*genai.Content) int {
	n := 0
	for _, content := range contents {
		if content != nil && content.Role == genai.RoleModel {
			n++
		}
	}

	return n
}

func closing(config *genai.GenerateContentConfig) bool {
	return config == nil || len(config.Tools) == 0 ||
		(config.ToolConfig != nil && config.ToolConfig.FunctionCallingConfig != nil &&
			config.ToolConfig.FunctionCallingConfig.Mode == genai.FunctionCallingConfigModeNone)
}

// relatedArgs busca por la primera etiqueta (o el título): en modo texto, el
// post relacionado tiene que contenerla. limit cambia en cada vuelta para que
// el orquestador no rechace la llamada por repetida.
func relatedArgs(d draft, turn int) map[string]any {
	return map[string]any{
		"query":       query(d),
		"excludeSlug": d.Slug,
		"limit":       min(turn+1, 20),
	}
}

func query(d draft) string {
	for _, tag := range d.Tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			return clip(tag, 200)
		}
	}

	return clip(strings.TrimSpace(d.Title), 200)
}

// outputs son los resultados de herramientas que el modelo vio.
type outputs struct {
	slugs    []string
	findings int
}

func toolOutputs(contents []*genai.Content) outputs {
	var out outputs
	seen := map[string]bool{}

	for _, content := range contents {
		if content == nil {
			continue
		}
		for _, part := range content.Parts {
			if part == nil || part.FunctionResponse == nil {
				continue
			}
			text, ok := part.FunctionResponse.Response["output"].(string)
			if !ok {
				continue
			}

			switch part.FunctionResponse.Name {
			case "find_related_posts":
				var related struct {
					Posts []struct {
						Slug string `json:"slug"`
					} `json:"posts"`
				}
				if json.Unmarshal([]byte(text), &related) != nil {
					continue
				}
				for _, post := range related.Posts {
					if post.Slug != "" && !seen[post.Slug] {
						seen[post.Slug] = true
						out.slugs = append(out.slugs, post.Slug)
					}
				}
			case "review_style_seo":
				var review struct {
					Count int `json:"count"`
				}
				if json.Unmarshal([]byte(text), &review) == nil {
					out.findings = review.Count
				}
			}
		}
	}

	return out
}

// suggestion tiene los nombres del esquema de la propuesta del orquestador.
type suggestion struct {
	Kind       string `json:"kind"`
	Reason     string `json:"reason"`
	Slug       string `json:"slug,omitempty"`
	AnchorText string `json:"anchorText,omitempty"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	Subject    string `json:"subject,omitempty"`
	Alt        string `json:"alt,omitempty"`
}

// proposalPart arma la propuesta final con sugerencias que pasan la
// validación real: el enlace va a un slug que devolvió una herramienta, con
// un ancla que existe en el contenido, y el «antes» de estilo es texto del
// borrador.
func proposalPart(d draft, out outputs) *genai.Part {
	var suggestions []suggestion

	if len(out.slugs) > 0 {
		anchor := query(d)
		if anchor == "" || !strings.Contains(d.Content, anchor) {
			anchor = firstSentence(d.Content)
		}
		if anchor != "" {
			suggestions = append(suggestions, suggestion{
				Kind:       string(domain.AgentSuggestionInternalLink),
				Reason:     "Hay un post publicado sobre el mismo tema: enlazarlo ayuda al lector.",
				Slug:       out.slugs[0],
				AnchorText: anchor,
			})
		}
	}

	if before := firstSentence(d.Content); before != "" {
		suggestions = append(suggestions, suggestion{
			Kind:   string(domain.AgentSuggestionStyleSEO),
			Reason: fmt.Sprintf("La revisión de estilo encontró %d hallazgos; la primera frase puede ser más concreta.", out.findings),
			Before: before,
			After:  strings.TrimSuffix(before, ".") + ", con un ejemplo concreto.",
		})
	}

	title := strings.TrimSpace(d.Title)
	if title == "" {
		title = "este post"
	}
	suggestions = append(suggestions, suggestion{
		Kind:    string(domain.AgentSuggestionCoverIdea),
		Reason:  "Una portada ayuda a reconocer el post en el listado.",
		Subject: "An isometric illustration of connected software agents exchanging documents",
		Alt:     clip("Ilustración de agentes conectados para «"+title+"»", 280),
	})

	data, err := json.Marshal(struct {
		Summary     string       `json:"summary"`
		Suggestions []suggestion `json:"suggestions"`
	}{
		Summary:     fmt.Sprintf("Revisión simulada de E2E con %d sugerencias.", len(suggestions)),
		Suggestions: suggestions,
	})
	if err != nil {
		// Solo hay strings: no falla. Si fallara, el orquestador lo vería
		// como una respuesta que no es el JSON de la propuesta.
		return genai.NewPartFromText("")
	}

	return genai.NewPartFromText(string(data))
}

// firstSentence es la primera frase del primer párrafo que no es un título:
// hasta el primer punto o el final de la línea.
func firstSentence(content string) string {
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, ". "); i >= 0 {
			line = line[:i+1]
		}
		if utf8.RuneCountInString(line) > 200 {
			// Recortado sin «…»: tiene que seguir existiendo en el borrador.
			line = string([]rune(line)[:200])
		}

		return line
	}

	return ""
}

func respond(contents []*genai.Content, parts ...*genai.Part) *genai.GenerateContentResponse {
	prompt := 0
	for _, content := range contents {
		if content == nil {
			continue
		}
		if data, err := json.Marshal(content); err == nil {
			prompt += len(data)
		}
	}

	candidates := 0
	for _, part := range parts {
		candidates += len(part.Text)
		if part.FunctionCall != nil {
			if data, err := json.Marshal(part.FunctionCall); err == nil {
				candidates += len(data)
			}
		}
	}

	return &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{{
			Content:      genai.NewContentFromParts(parts, genai.RoleModel),
			FinishReason: genai.FinishReasonStop,
		}},
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
			PromptTokenCount:     int32(prompt/bytesPerToken + 1),     //nolint:gosec // acotado por el presupuesto del orquestador
			CandidatesTokenCount: int32(candidates/bytesPerToken + 1), //nolint:gosec // idem
		},
	}
}

func clip(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}

	return string([]rune(text)[:n])
}
