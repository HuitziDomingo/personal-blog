// Package gemini implementa domain.WritingAssistant (ADR-021) y
// domain.CommentModerator (ADR-022) con la API de Gemini y el SDK oficial
// google.golang.org/genai.
package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Config configura el adaptador. BaseURL y HTTPClient solo se usan en los
// tests, para apuntar a un servidor local con respuestas grabadas.
type Config struct {
	APIKey string
	Model  string
	// FallbackModel es el modelo de respaldo (ADR-034): si Model agota sus
	// reintentos con 503, responde 504 o se queda sin su parte del tiempo, se
	// prueba una vez con este. Vacío o igual a Model, no hay respaldo.
	FallbackModel string
	// ThinkingLevel limita el razonamiento del modelo: MINIMAL, LOW, MEDIUM o
	// HIGH. Vacío deja el del modelo.
	ThinkingLevel string
	// MaxOutputTokens limita la salida, razonamiento incluido. Cero deja el
	// límite del modelo.
	MaxOutputTokens int32
	BaseURL         string
	HTTPClient      *http.Client

	// retry es la política de reintentos; nil es la de ADR-033. Solo los
	// tests la cambian, para no esperar segundos.
	retry *retryPolicy
}

// Assistant llama a Gemini: una petición por operación, sin herramientas. Un
// 503 o un error de red transitorio se reintenta hasta 2 veces dentro del
// timeout de la operación (ADR-033). Con modelo de respaldo, un fallo por
// saturación o por tiempo del principal se prueba una vez con él (ADR-034).
type Assistant struct {
	models    *genai.Models
	model     string
	fallback  string
	thinking  *genai.ThinkingConfig
	maxOutput int32
}

var (
	_ domain.WritingAssistant = (*Assistant)(nil)
	_ domain.CommentModerator = (*Assistant)(nil)
)

// New crea el cliente. No hace ninguna llamada a la red.
func New(ctx context.Context, cfg Config) (*Assistant, error) {
	if cfg.APIKey == "" || cfg.Model == "" {
		return nil, errors.New("gemini: api key and model are required")
	}

	noRetries := int32(1)
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey: cfg.APIKey,
		// Explícito: sin Backend, el SDK elige Vertex AI si el entorno tiene
		// GOOGLE_GENAI_USE_VERTEXAI.
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: retryingClient(cfg.HTTPClient, cfg.retry),
		HTTPOptions: genai.HTTPOptions{
			BaseURL: cfg.BaseURL,
			// Los reintentos del SDK, apagados: los hace retryTransport, con
			// la política de ADR-033. Hoy es el valor por defecto con
			// RetryOptions nil; explícito, no depende de que siga así.
			RetryOptions: &genai.HTTPRetryOptions{Attempts: &noRetries},
		},
	})
	if err != nil {
		// Algunos errores de NewClient imprimen la configuración con %#v,
		// API key incluida.
		return nil, fmt.Errorf("gemini: create client: %s", redact(err.Error(), cfg.APIKey))
	}

	assistant := &Assistant{models: client.Models, model: cfg.Model, maxOutput: cfg.MaxOutputTokens}
	if cfg.FallbackModel != cfg.Model {
		assistant.fallback = cfg.FallbackModel
	}
	if cfg.ThinkingLevel != "" {
		assistant.thinking = &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevel(cfg.ThinkingLevel)}
	}

	return assistant, nil
}

// ImproveWriting pide el contenido reescrito.
func (a *Assistant) ImproveWriting(ctx context.Context, draft domain.Draft) (domain.ImprovedWriting, error) {
	var output struct {
		Content string `json:"content"`
	}

	usage, err := a.generate(ctx, improveInstruction, improveSchema, draftData(draft), &output)
	if err != nil {
		return domain.ImprovedWriting{Usage: usage}, err
	}

	return domain.ImprovedWriting{Content: output.Content, Usage: usage}, nil
}

// SuggestMetadata pide título, extracto y etiquetas. El service los valida.
func (a *Assistant) SuggestMetadata(ctx context.Context, draft domain.Draft) (domain.MetadataSuggestion, error) {
	var output struct {
		Title   string   `json:"title"`
		Excerpt string   `json:"excerpt"`
		Tags    []string `json:"tags"`
	}

	usage, err := a.generate(ctx, metadataInstruction, metadataSchema, draftData(draft), &output)
	if err != nil {
		return domain.MetadataSuggestion{Usage: usage}, err
	}

	return domain.MetadataSuggestion{Title: output.Title, Excerpt: output.Excerpt, Tags: output.Tags, Usage: usage}, nil
}

// SuggestCover pide la idea de la portada: tema y texto alternativo. El
// service valida el largo y los caracteres (ADR-026, punto 7).
func (a *Assistant) SuggestCover(ctx context.Context, draft domain.Draft) (domain.CoverSuggestion, error) {
	var output struct {
		Subject string `json:"subject"`
		Alt     string `json:"alt"`
	}

	usage, err := a.generate(ctx, coverInstruction, coverSchema, draftData(draft), &output)
	if err != nil {
		return domain.CoverSuggestion{Usage: usage}, err
	}

	return domain.CoverSuggestion{Subject: output.Subject, Alt: output.Alt, Usage: usage}, nil
}

// ImproveWithContext pide mejoras al borrador con los fragmentos de posts
// publicados como contexto (ADR-027, punto 8). Los fragmentos viajan como
// datos en el mismo JSON que el borrador, nunca en las instrucciones. El
// esquema limita los slugs de links y contradicciones a los recuperados; el
// service lo vuelve a validar.
func (a *Assistant) ImproveWithContext(ctx context.Context, draft domain.Draft, chunks []domain.ContextChunk) (domain.ContextualSuggestion, error) {
	var output struct {
		Suggestion    string `json:"suggestion"`
		InternalLinks []struct {
			Slug   string `json:"slug"`
			Reason string `json:"reason"`
		} `json:"internalLinks"`
		Contradictions []struct {
			Slug string `json:"slug"`
			Note string `json:"note"`
		} `json:"contradictions"`
	}

	input := contextualData{Draft: draftData(draft), PublishedPosts: make([]chunkData, len(chunks))}
	slugs := make([]string, 0, len(chunks))
	for i, chunk := range chunks {
		input.PublishedPosts[i] = chunkData{Slug: chunk.Slug, Title: chunk.PostTitle, Section: chunk.Section, Text: chunk.Text}
		if !slices.Contains(slugs, chunk.Slug) {
			slugs = append(slugs, chunk.Slug)
		}
	}

	usage, err := a.generate(ctx, contextInstruction, contextSchema(slugs), input, &output)
	if err != nil {
		return domain.ContextualSuggestion{Usage: usage}, err
	}

	suggestion := domain.ContextualSuggestion{Suggestion: output.Suggestion, Usage: usage}
	for _, link := range output.InternalLinks {
		suggestion.InternalLinks = append(suggestion.InternalLinks, domain.InternalLink{Slug: link.Slug, Reason: link.Reason})
	}

	for _, contradiction := range output.Contradictions {
		suggestion.Contradictions = append(suggestion.Contradictions, domain.Contradiction{Slug: contradiction.Slug, Note: contradiction.Note})
	}

	return suggestion, nil
}

// contextualData es lo que ve el modelo en «mejorar con contexto»: el
// borrador y los fragmentos recuperados, todo como datos.
type contextualData struct {
	Draft          draftData   `json:"draft"`
	PublishedPosts []chunkData `json:"publishedPosts"`
}

// chunkData es un fragmento de un post publicado del autor. Solo se indexan
// posts del autor, nunca comentarios (ADR-027, punto 9).
type chunkData struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Section string `json:"section"`
	Text    string `json:"text"`
}

// Classify pide la sugerencia de moderación de un comentario. El service
// valida los enums y aplica la revisión humana obligatoria.
func (a *Assistant) Classify(ctx context.Context, comment domain.CommentForModeration) (domain.ModerationResult, error) {
	var output struct {
		Verdict  string `json:"verdict"`
		Category string `json:"category"`
		Reason   string `json:"reason"`
	}

	usage, err := a.generate(ctx, moderationInstruction, moderationSchema, commentData(comment), &output)
	if err != nil {
		return domain.ModerationResult{Usage: usage}, err
	}

	return domain.ModerationResult{
		Verdict:  domain.ModerationVerdict(output.Verdict),
		Category: domain.ModerationCategory(output.Category),
		Reason:   output.Reason,
		Usage:    usage,
	}, nil
}

// commentData es el comentario como lo ve el clasificador, con el mismo
// tratamiento que draftData: un objeto JSON en el mensaje del usuario,
// separado de las instrucciones.
type commentData struct {
	PostTitle string `json:"postTitle"`
	Name      string `json:"name"`
	Content   string `json:"content"`
}

// draftData es el borrador como lo ve el modelo: un objeto JSON en el mensaje
// del usuario, separado de las instrucciones del sistema. Codificado como
// JSON, ningún texto del borrador puede cerrar el delimitador. Eso no evita la
// prompt injection: el modelo lee el borrador y puede seguir las órdenes que
// traiga. La defensa es que el modelo no tiene herramientas ni datos que
// filtrar, que el service valida la salida y que el autor revisa la sugerencia
// antes de aplicarla (ADR-021).
type draftData struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

// generate hace la llamada y decodifica la salida estructurada en output. input
// es el dato del usuario (draftData o commentData), que viaja como JSON. Los
// errores nunca llevan el texto del SDK: algunos incluyen el cuerpo de la
// respuesta, es decir, la salida del modelo.
func (a *Assistant) generate(ctx context.Context, instruction string, schema map[string]any, input any, output any) (domain.AssistantUsage, error) {
	usage := domain.AssistantUsage{Model: a.model}

	data, err := json.Marshal(input)
	if err != nil {
		return usage, fmt.Errorf("gemini: encode input: %w", err)
	}

	response, model, err := a.generateContent(ctx, []*genai.Content{
		genai.NewContentFromText(string(data), genai.RoleUser),
	}, &genai.GenerateContentConfig{
		SystemInstruction:  genai.NewContentFromText(instruction, genai.RoleUser),
		ResponseMIMEType:   "application/json",
		ResponseJsonSchema: schema,
		ThinkingConfig:     a.thinking,
		MaxOutputTokens:    a.maxOutput,
	})
	if err != nil {
		return domain.AssistantUsage{Model: model}, err
	}

	usage = usageOf(response, model)

	if response.PromptFeedback != nil && response.PromptFeedback.BlockReason != "" {
		return usage, fmt.Errorf("%w: prompt blocked: %s", domain.ErrAssistantInvalidOutput, response.PromptFeedback.BlockReason)
	}

	if len(response.Candidates) == 0 {
		return usage, fmt.Errorf("%w: no candidates", domain.ErrAssistantInvalidOutput)
	}

	// Una salida cortada (MAX_TOKENS) o filtrada (SAFETY) no es JSON completo
	// o no es la respuesta pedida.
	if reason := response.Candidates[0].FinishReason; reason != genai.FinishReasonStop {
		return usage, fmt.Errorf("%w: finish reason %s", domain.ErrAssistantInvalidOutput, reason)
	}

	if err := json.Unmarshal([]byte(response.Text()), output); err != nil {
		return usage, fmt.Errorf("%w: output is not the requested JSON", domain.ErrAssistantInvalidOutput)
	}

	return usage, nil
}

// retryingClient devuelve una copia del cliente HTTP con retryTransport
// delante de su transporte. No modifica el cliente que recibe.
func retryingClient(httpClient *http.Client, policy *retryPolicy) *http.Client {
	client := &http.Client{}
	if httpClient != nil {
		copied := *httpClient
		client = &copied
	}

	retry := defaultRetryPolicy()
	if policy != nil {
		retry = *policy
	}

	client.Transport = newRetryTransport(client.Transport, retry)

	return client
}

// providerError clasifica un error del SDK sin copiar su texto. Un 429 con
// Retry-After lleva esa espera en un domain.ProviderRetryAfterError.
func providerError(ctx context.Context, call *callInfo, err error) error {
	var apiErr genai.APIError
	switch {
	case errors.As(err, &apiErr) && apiErr.Code == http.StatusTooManyRequests && call != nil && call.retryAfter > 0:
		return &domain.ProviderRetryAfterError{
			Err:        fmt.Errorf("%w: gemini responded %d %s", domain.ErrAssistantUnavailable, apiErr.Code, apiErr.Status),
			RetryAfter: call.retryAfter,
		}
	case ctx.Err() != nil:
		return fmt.Errorf("%w: %w", domain.ErrAssistantUnavailable, ctx.Err())
	case errors.As(err, &apiErr) && apiErr.Code == http.StatusGatewayTimeout:
		// El SDK manda el deadline del contexto en x-server-timeout y Gemini
		// corta la llamada un poco antes de que venza: es el timeout propio,
		// aplicado del lado de Google.
		return fmt.Errorf("%w: %w: gemini responded %d %s", domain.ErrAssistantUnavailable, context.DeadlineExceeded, apiErr.Code, apiErr.Status)
	case errors.As(err, &apiErr):
		// Code y Status (por ejemplo 429 RESOURCE_EXHAUSTED al agotar la
		// cuota) no llevan datos del borrador; Message y Details podrían.
		return fmt.Errorf("%w: gemini responded %d %s", domain.ErrAssistantUnavailable, apiErr.Code, apiErr.Status)
	default:
		return fmt.Errorf("%w: request to gemini failed", domain.ErrAssistantUnavailable)
	}
}

func usageOf(response *genai.GenerateContentResponse, model string) domain.AssistantUsage {
	usage := domain.AssistantUsage{Model: model}
	if response.ModelVersion != "" {
		usage.Model = response.ModelVersion
	}

	if metadata := response.UsageMetadata; metadata != nil {
		usage.InputTokens = int(metadata.PromptTokenCount)
		// Los tokens de razonamiento también cuentan para la cuota.
		usage.OutputTokens = int(metadata.CandidatesTokenCount + metadata.ThoughtsTokenCount)
	}

	return usage
}

func redact(text, secret string) string {
	if secret == "" {
		return text
	}

	return strings.ReplaceAll(text, secret, "[REDACTED]")
}
