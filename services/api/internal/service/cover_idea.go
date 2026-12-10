package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// publishedPost es lo que CoverIdeaService necesita de PostService.
type publishedPost interface {
	GetPublished(ctx context.Context, slug string) (*domain.Post, error)
}

// CoverIdeaService propone la idea de portada de un post publicado (ADR-035,
// punto 5): el tema y el texto alternativo de ADR-026, ya validados por
// AssistantService.SuggestCover. Nunca genera ni guarda la imagen: eso lo
// decide el autor desde el panel de portadas.
type CoverIdeaService struct {
	posts     publishedPost
	assistant coverSuggester
}

// NewCoverIdeaService crea el service. Las dos dependencias son obligatorias.
func NewCoverIdeaService(posts publishedPost, assistant coverSuggester) (*CoverIdeaService, error) {
	if posts == nil || assistant == nil {
		return nil, errors.New("cover ideas need posts and an assistant")
	}

	return &CoverIdeaService{posts: posts, assistant: assistant}, nil
}

// ProposeCoverIdea lee el post publicado de slug y pide la idea de portada
// con su título y su contenido, igual que la vista previa del admin. Un post
// que no existe o no está publicado es domain.ErrNotFound, sin llamar al
// asistente.
//
// La idea lleva en Usage los tokens de la llamada al asistente. Si el
// asistente falla después de responder (por ejemplo, con una salida
// inválida), el error viene con un resultado que solo lleva Usage: esos
// tokens también se gastaron y el agente los cuenta (ADR-035, punto 4).
func (s *CoverIdeaService) ProposeCoverIdea(ctx context.Context, slug string) (domain.CoverSuggestion, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" || utf8.RuneCountInString(slug) > MaxSlugLength {
		return domain.CoverSuggestion{}, fmt.Errorf("propose cover idea: %w: slug must have 1 to %d characters", domain.ErrInvalidInput, MaxSlugLength)
	}

	post, err := s.posts.GetPublished(ctx, slug)
	if err != nil {
		return domain.CoverSuggestion{}, fmt.Errorf("propose cover idea: %w", err)
	}

	suggestion, err := s.assistant.SuggestCover(ctx, domain.Draft{Title: post.Title, Content: post.Content})
	if err != nil {
		return domain.CoverSuggestion{Usage: suggestion.Usage}, fmt.Errorf("propose cover idea: %w", err)
	}

	return suggestion, nil
}
