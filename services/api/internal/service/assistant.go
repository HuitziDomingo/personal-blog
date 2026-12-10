package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Límites de los metadatos de un post; coinciden con PostWrite en el contrato
// (docs/api/openapi.yaml). Para un post los aplica el validador del contrato;
// para una sugerencia del asistente, que no pasa por él, los aplica este
// service.
const (
	MaxTitleLength   = 200
	MaxExcerptLength = 500
	MaxTags          = 20
	MaxTagLength     = 50
	// MaxAssistantContentLength es el límite del contenido de un borrador que
	// acepta el asistente (AssistantDraft en el contrato). PostWrite no tiene
	// un límite propio para el contenido, más allá del tamaño del cuerpo; este
	// es el que aplica a lo que devuelve ImproveWriting, para que el resultado
	// pueda volver a enviarse al asistente.
	MaxAssistantContentLength = 50000

	// MaxCoverSubjectLength y MaxCoverAltLength son los límites de la idea de
	// portada (CoverSuggestion en el contrato, ADR-026). El tema va a la
	// plantilla del generador de imágenes: corto y concreto. El texto
	// alternativo deja margen sobre los ~125 caracteres que leen bien los
	// lectores de pantalla.
	MaxCoverSubjectLength = 200
	MaxCoverAltLength     = 250

	// Límites de la sugerencia con contexto (ContextualSuggestion en el
	// contrato, ADR-027). Links y contradicciones solo pueden apuntar a los
	// posts recuperados, que son como mucho MaxContextChunks.
	MaxContextSuggestionLength = 20000
	MaxContextReasonLength     = 300
	MaxContextNoteLength       = 500
)

// Caracteres permitidos en la idea de portada, además de letras, marcas
// diacríticas, dígitos y el espacio. Nada de saltos de línea, caracteres de
// control ni símbolos con significado en un prompt o en Markdown (#, *, <, {,
// [, `, ...). El tema, que llega a otro modelo, es el más estricto.
const (
	coverSubjectPunctuation = ",.;:'()-"
	coverAltPunctuation     = ".,;:'\"()-¿?¡!«»’“”–—/%&"
)

// Resultados de una llamada al proveedor, para el log.
const (
	assistantResultOK            = "ok"
	assistantResultTimeout       = "timeout"
	assistantResultUnavailable   = "unavailable"
	assistantResultInvalidOutput = "invalid_output"
)

// AssistantService aplica las reglas del asistente de escritura (ADR-021) sobre
// un proveedor: timeout por llamada, validación de la salida y un log por
// llamada con modelo, latencia, tokens y resultado, nunca con el contenido.
type AssistantService struct {
	provider domain.WritingAssistant
	timeout  time.Duration
	// improveTimeout es el de «Mejorar redacción», que genera el post
	// completo (ADR-034, punto 4). Sin WithImproveWritingTimeout es timeout.
	improveTimeout time.Duration
	logger         *slog.Logger
	now            func() time.Time
}

// AssistantOption configura un AssistantService.
type AssistantOption func(*AssistantService)

// WithImproveWritingTimeout da a «Mejorar redacción» su propio timeout.
func WithImproveWritingTimeout(timeout time.Duration) AssistantOption {
	return func(s *AssistantService) { s.improveTimeout = timeout }
}

// NewAssistantService crea el service sobre un proveedor. Un timeout de cero
// o menos es un error: la llamada quedaría sin límite.
func NewAssistantService(provider domain.WritingAssistant, timeout time.Duration, logger *slog.Logger, now func() time.Time, options ...AssistantOption) (*AssistantService, error) {
	if provider == nil {
		return nil, errors.New("assistant service needs a provider")
	}

	service := &AssistantService{provider: provider, timeout: timeout, improveTimeout: timeout, logger: logger, now: now}
	for _, option := range options {
		option(service)
	}

	if service.timeout <= 0 {
		return nil, fmt.Errorf("assistant timeout must be positive: %s", service.timeout)
	}

	if service.improveTimeout <= 0 {
		return nil, fmt.Errorf("improve writing timeout must be positive: %s", service.improveTimeout)
	}

	return service, nil
}

// NewDisabledAssistant es el asistente con ASSISTANT_ENABLED=false: toda
// operación devuelve domain.ErrAssistantDisabled y nada llega a un proveedor.
func NewDisabledAssistant() *AssistantService {
	return &AssistantService{}
}

// ImproveWriting devuelve el contenido reescrito. Comprueba que no venga vacío
// ni pase de MaxAssistantContentLength; el Markdown es texto no confiable que
// se sanitiza al renderizar.
func (s *AssistantService) ImproveWriting(ctx context.Context, draft domain.Draft) (string, error) {
	if s.provider == nil {
		return "", domain.ErrAssistantDisabled
	}

	result, err := call(ctx, s, "improve_writing", s.improveTimeout, draft, s.provider.ImproveWriting,
		func(r domain.ImprovedWriting) domain.AssistantUsage { return r.Usage },
		func(r domain.ImprovedWriting) error {
			if strings.TrimSpace(r.Content) == "" {
				return fmt.Errorf("%w: empty content", domain.ErrAssistantInvalidOutput)
			}

			if utf8.RuneCountInString(r.Content) > MaxAssistantContentLength {
				return fmt.Errorf("%w: content too long", domain.ErrAssistantInvalidOutput)
			}

			return nil
		})
	if err != nil {
		return "", err
	}

	return result.Content, nil
}

// SuggestMetadata devuelve título, extracto y etiquetas que cumplen las mismas
// reglas que un post. Si no las cumplen, falla: no recorta ni corrige lo que
// sugirió el modelo.
func (s *AssistantService) SuggestMetadata(ctx context.Context, draft domain.Draft) (domain.MetadataSuggestion, error) {
	if s.provider == nil {
		return domain.MetadataSuggestion{}, domain.ErrAssistantDisabled
	}

	result, err := call(ctx, s, "suggest_metadata", s.timeout, draft, s.provider.SuggestMetadata,
		func(r domain.MetadataSuggestion) domain.AssistantUsage { return r.Usage },
		func(r domain.MetadataSuggestion) error { return validateMetadata(normalizeMetadata(r)) })
	if err != nil {
		return domain.MetadataSuggestion{}, err
	}

	return normalizeMetadata(result), nil
}

// SuggestCover devuelve la idea de la portada: tema y texto alternativo
// (ADR-026, punto 2). Valida el largo y los caracteres de los dos antes de
// devolverlos; si no los cumplen, falla sin reintentar (punto 1).
//
// Con error, el resultado solo lleva Usage: los tokens que el proveedor ya
// gastó, por ejemplo en una salida inválida. El agente editorial los suma a
// su presupuesto (ADR-035, punto 4).
func (s *AssistantService) SuggestCover(ctx context.Context, draft domain.Draft) (domain.CoverSuggestion, error) {
	if s.provider == nil {
		return domain.CoverSuggestion{}, domain.ErrAssistantDisabled
	}

	result, err := call(ctx, s, "suggest_cover", s.timeout, draft, s.provider.SuggestCover,
		func(r domain.CoverSuggestion) domain.AssistantUsage { return r.Usage },
		func(r domain.CoverSuggestion) error { return validateCover(normalizeCover(r)) })
	if err != nil {
		return domain.CoverSuggestion{Usage: result.Usage}, err
	}

	return normalizeCover(result), nil
}

// ImproveWithContext sugiere mejoras al borrador con los fragmentos
// recuperados como contexto (ADR-027, punto 8). Valida que haya sugerencia y
// que cada link interno y cada contradicción apunten a un post de chunks: el
// modelo no puede inventar posts. Si no los cumple, falla sin reintentar.
func (s *AssistantService) ImproveWithContext(ctx context.Context, draft domain.Draft, chunks []domain.ContextChunk) (domain.ContextualSuggestion, error) {
	if s.provider == nil {
		return domain.ContextualSuggestion{}, domain.ErrAssistantDisabled
	}

	do := func(ctx context.Context, draft domain.Draft) (domain.ContextualSuggestion, error) {
		return s.provider.ImproveWithContext(ctx, draft, chunks)
	}

	known := make(map[string]struct{}, len(chunks))
	for _, chunk := range chunks {
		known[chunk.Slug] = struct{}{}
	}

	result, err := call(ctx, s, "improve_with_context", s.timeout, draft, do,
		func(r domain.ContextualSuggestion) domain.AssistantUsage { return r.Usage },
		func(r domain.ContextualSuggestion) error { return validateContextual(normalizeContextual(r), known) })
	if err != nil {
		return domain.ContextualSuggestion{}, err
	}

	return normalizeContextual(result), nil
}

// call hace una llamada al proveedor con timeout, valida el resultado y deja un
// log. Es genérica en el tipo del resultado para que las dos operaciones
// compartan el timeout y el log.
func call[T any](
	ctx context.Context,
	s *AssistantService,
	operation string,
	timeout time.Duration,
	draft domain.Draft,
	do func(context.Context, domain.Draft) (T, error),
	usageOf func(T) domain.AssistantUsage,
	validate func(T) error,
) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := s.now()
	result, err := do(ctx, draft)
	if err == nil {
		err = validate(result)
	}

	usage := usageOf(result)
	attrs := []any{
		"operation", operation,
		"model", usage.Model,
		"latency_ms", s.now().Sub(start).Milliseconds(),
		"input_tokens", usage.InputTokens,
		"output_tokens", usage.OutputTokens,
		"result", resultOf(err),
	}

	level := slog.LevelInfo
	if err != nil {
		level = slog.LevelWarn
		// La causa distingue un 503 o un 429 del proveedor de un timeout
		// propio o de una salida inválida. Los errores del proveedor nunca
		// llevan el borrador ni la salida del modelo (ver el adaptador).
		attrs = append(attrs, "reason", err.Error())
	}

	s.logger.Log(ctx, level, "writing assistant call", attrs...)

	if err != nil {
		return result, fmt.Errorf("writing assistant %s: %w", operation, err)
	}

	return result, nil
}

func resultOf(err error) string {
	switch {
	case err == nil:
		return assistantResultOK
	case errors.Is(err, context.DeadlineExceeded):
		return assistantResultTimeout
	case errors.Is(err, domain.ErrAssistantInvalidOutput):
		return assistantResultInvalidOutput
	default:
		return assistantResultUnavailable
	}
}

// normalizeMetadata aplica lo mismo que se aplica al guardar un post: título y
// extracto sin espacios en los extremos, y etiquetas normalizadas.
func normalizeMetadata(suggestion domain.MetadataSuggestion) domain.MetadataSuggestion {
	suggestion.Title = strings.TrimSpace(suggestion.Title)
	suggestion.Excerpt = strings.TrimSpace(suggestion.Excerpt)
	suggestion.Tags = normalizeTags(suggestion.Tags)

	return suggestion
}

// validateMetadata aplica los límites de PostWrite. Además exige extracto, que
// en un post es opcional, porque se pidió uno.
func validateMetadata(suggestion domain.MetadataSuggestion) error {
	invalid := func(reason string) error {
		return fmt.Errorf("%w: %s", domain.ErrAssistantInvalidOutput, reason)
	}

	switch {
	case suggestion.Title == "":
		return invalid("empty title")
	case utf8.RuneCountInString(suggestion.Title) > MaxTitleLength:
		return invalid("title too long")
	case suggestion.Excerpt == "":
		return invalid("empty excerpt")
	case utf8.RuneCountInString(suggestion.Excerpt) > MaxExcerptLength:
		return invalid("excerpt too long")
	case len(suggestion.Tags) > MaxTags:
		return invalid("too many tags")
	}

	for _, tag := range suggestion.Tags {
		if utf8.RuneCountInString(tag) > MaxTagLength {
			return invalid("tag too long")
		}
	}

	return nil
}

// normalizeCover solo quita los espacios de los extremos. Lo demás no se
// corrige: un carácter no permitido invalida la sugerencia.
func normalizeCover(suggestion domain.CoverSuggestion) domain.CoverSuggestion {
	suggestion.Subject = strings.TrimSpace(suggestion.Subject)
	suggestion.Alt = strings.TrimSpace(suggestion.Alt)

	return suggestion
}

func validateCover(suggestion domain.CoverSuggestion) error {
	if err := validateCoverField("subject", suggestion.Subject, MaxCoverSubjectLength, coverSubjectPunctuation, domain.ErrAssistantInvalidOutput); err != nil {
		return err
	}

	return validateCoverField("alt", suggestion.Alt, MaxCoverAltLength, coverAltPunctuation, domain.ErrAssistantInvalidOutput)
}

// validateCoverField exige texto no vacío, de hasta maxLength caracteres, con
// solo letras, marcas, dígitos, el espacio U+0020 y la puntuación indicada. Un
// UTF-8 inválido llega aquí como U+FFFD, que no es ninguno de ellos. El error
// envuelve invalid: la salida inválida del modelo o la entrada inválida del
// admin al aceptar una portada.
func validateCoverField(field, value string, maxLength int, punctuation string, invalid error) error {
	switch {
	case value == "":
		return fmt.Errorf("%w: empty %s", invalid, field)
	case utf8.RuneCountInString(value) > maxLength:
		return fmt.Errorf("%w: %s too long", invalid, field)
	}

	for _, r := range value {
		if r == ' ' || unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || strings.ContainsRune(punctuation, r) {
			continue
		}

		// El log lleva el código del carácter, no el texto del modelo.
		return fmt.Errorf("%w: %s has a disallowed character %U", invalid, field, r)
	}

	return nil
}

// normalizeContextual quita los espacios de los extremos. Lo demás no se
// corrige.
func normalizeContextual(suggestion domain.ContextualSuggestion) domain.ContextualSuggestion {
	suggestion.Suggestion = strings.TrimSpace(suggestion.Suggestion)

	links := make([]domain.InternalLink, 0, len(suggestion.InternalLinks))
	for _, link := range suggestion.InternalLinks {
		links = append(links, domain.InternalLink{Slug: strings.TrimSpace(link.Slug), Reason: strings.TrimSpace(link.Reason)})
	}

	contradictions := make([]domain.Contradiction, 0, len(suggestion.Contradictions))
	for _, contradiction := range suggestion.Contradictions {
		contradictions = append(contradictions, domain.Contradiction{Slug: strings.TrimSpace(contradiction.Slug), Note: strings.TrimSpace(contradiction.Note)})
	}

	suggestion.InternalLinks = links
	suggestion.Contradictions = contradictions

	return suggestion
}

// validateContextual exige sugerencia y que links y contradicciones apunten
// a posts recuperados, sin repetir un link.
func validateContextual(suggestion domain.ContextualSuggestion, known map[string]struct{}) error {
	invalid := func(reason string) error {
		return fmt.Errorf("%w: %s", domain.ErrAssistantInvalidOutput, reason)
	}

	switch {
	case suggestion.Suggestion == "":
		return invalid("empty suggestion")
	case utf8.RuneCountInString(suggestion.Suggestion) > MaxContextSuggestionLength:
		return invalid("suggestion too long")
	case len(suggestion.InternalLinks) > MaxContextChunks:
		return invalid("too many internal links")
	case len(suggestion.Contradictions) > MaxContextChunks:
		return invalid("too many contradictions")
	}

	linked := make(map[string]struct{}, len(suggestion.InternalLinks))
	for _, link := range suggestion.InternalLinks {
		if _, ok := known[link.Slug]; !ok {
			return invalid("internal link to a post that was not retrieved")
		}

		if _, ok := linked[link.Slug]; ok {
			return invalid("repeated internal link")
		}

		linked[link.Slug] = struct{}{}

		if link.Reason == "" || utf8.RuneCountInString(link.Reason) > MaxContextReasonLength {
			return invalid("internal link reason is empty or too long")
		}
	}

	for _, contradiction := range suggestion.Contradictions {
		if _, ok := known[contradiction.Slug]; !ok {
			return invalid("contradiction with a post that was not retrieved")
		}

		if contradiction.Note == "" || utf8.RuneCountInString(contradiction.Note) > MaxContextNoteLength {
			return invalid("contradiction note is empty or too long")
		}
	}

	return nil
}
