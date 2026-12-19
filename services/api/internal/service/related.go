package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Límites de FindRelated (ADR-035, punto 5).
const (
	// DefaultRelatedLimit es cuántos posts relacionados se devuelven si no se
	// pide un número.
	DefaultRelatedLimit = 5
	// MaxRelatedLimit es cuántos se devuelven como mucho.
	MaxRelatedLimit = 20
)

// RelatedMode es cómo se encontraron los posts relacionados, y por lo tanto
// qué significa su puntaje.
type RelatedMode string

const (
	// RelatedModeEmbeddings usa el índice del RAG (ADR-027): el puntaje es la
	// similitud coseno del fragmento más parecido del post, entre MinScore y 1.
	RelatedModeEmbeddings RelatedMode = "embeddings"
	// RelatedModeText busca los términos de la consulta (ADR-038): el puntaje
	// es la fracción de términos que contiene el post, de 0 a 1, y el orden es
	// de más términos a menos y, en un empate, del publicado más recientemente
	// al más antiguo.
	RelatedModeText RelatedMode = "text"
)

// wholeQueryScore es el puntaje de un post encontrado por la consulta entera,
// cuando la consulta no tiene términos: la contiene, sin grados.
const wholeQueryScore = 1.0

// RelatedPost es un post publicado parecido a la consulta, con su puntaje.
type RelatedPost struct {
	Post  *domain.Post
	Score float64
}

// RelatedResult son los posts relacionados, del más parecido al menos, y el
// modo con que se encontraron.
type RelatedResult struct {
	Mode  RelatedMode
	Posts []RelatedPost
}

// RelatedConfig configura la búsqueda con embeddings.
type RelatedConfig struct {
	// MinScore es la similitud coseno mínima de un post, la misma del RAG
	// (RAG_MIN_SCORE).
	MinScore float64
	// EmbedTimeout limita la llamada que genera el embedding de la consulta.
	EmbedTimeout time.Duration
}

// publishedPosts es lo que la búsqueda necesita de PostService.
type publishedPosts interface {
	ListPublished(ctx context.Context, tag string, limit, offset int) (PostPage, error)
	GetPublished(ctx context.Context, slug string) (*domain.Post, error)
	SearchPublished(ctx context.Context, query string, limit int) ([]*domain.Post, error)
}

// errNoIndex indica que el índice no tiene fragmentos del modelo actual, por
// ejemplo porque nunca se reindexó.
var errNoIndex = errors.New("the rag index has no chunks for the current model")

// RelatedPostsService busca posts publicados parecidos a un texto (ADR-035,
// punto 5). Con embeddings usa el índice del RAG; sin ellos, o si el índice o
// el proveedor no responden, usa la búsqueda por texto.
type RelatedPostsService struct {
	posts    publishedPosts
	chunks   domain.ChunkRepository
	embedder domain.Embedder
	config   RelatedConfig
	logger   *slog.Logger
}

// NewTextRelatedPosts crea la búsqueda solo por texto: la de RAG_ENABLED=false
// o sin key de Gemini.
func NewTextRelatedPosts(posts publishedPosts, logger *slog.Logger) *RelatedPostsService {
	return &RelatedPostsService{posts: posts, logger: logger}
}

// NewRelatedPosts crea la búsqueda con el índice del RAG y la de texto como
// respaldo. Todas las dependencias son obligatorias.
func NewRelatedPosts(posts publishedPosts, chunks domain.ChunkRepository, embedder domain.Embedder, config RelatedConfig, logger *slog.Logger) (*RelatedPostsService, error) {
	switch {
	case posts == nil || chunks == nil || embedder == nil || logger == nil:
		return nil, errors.New("related posts need posts, chunks, embedder and logger")
	case config.EmbedTimeout <= 0:
		return nil, fmt.Errorf("related posts embed timeout must be positive: %s", config.EmbedTimeout)
	case config.MinScore < 0 || config.MinScore > 1:
		return nil, fmt.Errorf("related posts min score must be between 0 and 1: %v", config.MinScore)
	}

	return &RelatedPostsService{posts: posts, chunks: chunks, embedder: embedder, config: config, logger: logger}, nil
}

// Mode es el modo que intenta primero.
func (s *RelatedPostsService) Mode() RelatedMode {
	if s.embedder != nil {
		return RelatedModeEmbeddings
	}

	return RelatedModeText
}

// FindRelated devuelve hasta limit posts publicados parecidos a query, sin el
// de excludeSlug (el post que se está editando). limit es DefaultRelatedLimit
// si es 0.
func (s *RelatedPostsService) FindRelated(ctx context.Context, query, excludeSlug string, limit int) (RelatedResult, error) {
	query = strings.TrimSpace(query)
	excludeSlug = strings.TrimSpace(excludeSlug)

	if limit == 0 {
		limit = DefaultRelatedLimit
	}

	switch {
	case query == "" || utf8.RuneCountInString(query) > MaxSearchQueryLength:
		return RelatedResult{}, fmt.Errorf("find related posts: %w: query must have 1 to %d characters", domain.ErrInvalidInput, MaxSearchQueryLength)
	case utf8.RuneCountInString(excludeSlug) > MaxSlugLength:
		return RelatedResult{}, fmt.Errorf("find related posts: %w: excludeSlug must have at most %d characters", domain.ErrInvalidInput, MaxSlugLength)
	case limit < 1 || limit > MaxRelatedLimit:
		return RelatedResult{}, fmt.Errorf("find related posts: %w: limit must be between 1 and %d", domain.ErrInvalidInput, MaxRelatedLimit)
	}

	if s.embedder != nil {
		result, err := s.findByEmbeddings(ctx, query, excludeSlug, limit)
		switch {
		case err == nil:
			return result, nil
		case errors.Is(err, errNoIndex),
			errors.Is(err, domain.ErrAssistantUnavailable),
			errors.Is(err, domain.ErrAssistantInvalidOutput):
			// Sin índice o sin proveedor (cuota, timeout) se responde igual,
			// por texto: el modo del resultado lo dice.
			s.logger.WarnContext(ctx, "find related posts fell back to text search", "reason", err.Error())
		default:
			return RelatedResult{}, fmt.Errorf("find related posts: %w", err)
		}
	}

	return s.findByText(ctx, query, excludeSlug, limit)
}

// findByEmbeddings compara la consulta con todos los fragmentos del modelo
// actual (TopChunks, ADR-027, punto 7) y se queda con el mejor fragmento de
// cada post. Lee cada post por su slug para el extracto y para no devolver
// uno que dejó de estar publicado y sigue en el índice.
func (s *RelatedPostsService) findByEmbeddings(ctx context.Context, query, excludeSlug string, limit int) (RelatedResult, error) {
	stored, err := s.chunks.ListByModel(ctx, s.embedder.Model())
	if err != nil {
		return RelatedResult{}, fmt.Errorf("load chunks: %w", err)
	}

	if len(stored) == 0 {
		return RelatedResult{}, errNoIndex
	}

	vector, err := embedQuery(ctx, s.embedder, s.config.EmbedTimeout, query)
	if err != nil {
		return RelatedResult{}, err
	}

	result := RelatedResult{Mode: RelatedModeEmbeddings, Posts: []RelatedPost{}}
	seen := map[string]struct{}{excludeSlug: {}}

	for _, chunk := range TopChunks(vector, stored, "", s.config.MinScore, len(stored)) {
		if _, ok := seen[chunk.Slug]; ok {
			continue
		}

		seen[chunk.Slug] = struct{}{}

		post, err := s.posts.GetPublished(ctx, chunk.Slug)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}

		if err != nil {
			return RelatedResult{}, fmt.Errorf("load related post: %w", err)
		}

		result.Posts = append(result.Posts, RelatedPost{Post: post, Score: chunk.Score})
		if len(result.Posts) == limit {
			break
		}
	}

	return result, nil
}

// findByText busca por los términos de la consulta (ADR-038). Si la consulta
// no tiene términos (solo palabras vacías o cortas), busca la consulta entera
// con SearchPublished, la búsqueda de search_posts.
func (s *RelatedPostsService) findByText(ctx context.Context, query, excludeSlug string, limit int) (RelatedResult, error) {
	terms := relatedTerms(query)
	if len(terms) == 0 {
		return s.findByWholeQuery(ctx, query, excludeSlug, limit)
	}

	type match struct {
		post  *domain.Post
		count int
	}

	matches := []match{}

	err := s.scanPublished(ctx, func(post *domain.Post) {
		if post.Slug == excludeSlug {
			return
		}

		fields := make([]string, 0, 3+len(post.Tags))
		for _, field := range append([]string{post.Title, post.Excerpt, post.Content}, post.Tags...) {
			fields = append(fields, strings.ToLower(field))
		}

		if count := matchedTerms(fields, terms); count > 0 {
			matches = append(matches, match{post: post, count: count})
		}
	})
	if err != nil {
		return RelatedResult{}, fmt.Errorf("find related posts: %w", err)
	}

	slices.SortStableFunc(matches, func(a, b match) int {
		if a.count != b.count {
			return cmp.Compare(b.count, a.count)
		}

		return comparePublishedDesc(a.post, b.post)
	})

	result := RelatedResult{Mode: RelatedModeText, Posts: []RelatedPost{}}
	for _, m := range matches[:min(limit, len(matches))] {
		result.Posts = append(result.Posts, RelatedPost{Post: m.post, Score: float64(m.count) / float64(len(terms))})
	}

	return result, nil
}

// comparePublishedDesc ordena del publicado más recientemente al más antiguo;
// un post sin fecha va al final.
func comparePublishedDesc(a, b *domain.Post) int {
	switch {
	case a.PublishedAt == nil && b.PublishedAt == nil:
		return 0
	case a.PublishedAt == nil:
		return 1
	case b.PublishedAt == nil:
		return -1
	default:
		return b.PublishedAt.Compare(*a.PublishedAt)
	}
}

// scanPublished recorre los posts publicados, como mucho maxSearchScan, el
// mismo tope que SearchPublished. Filtra en memoria, sin construir consultas
// de MongoDB con texto del usuario (ADR-010, punto 1; ADR-038, punto 5).
func (s *RelatedPostsService) scanPublished(ctx context.Context, visit func(*domain.Post)) error {
	for offset := 0; offset < maxSearchScan; offset += MaxPostLimit {
		page, err := s.posts.ListPublished(ctx, "", MaxPostLimit, offset)
		if err != nil {
			return fmt.Errorf("list published posts: %w", err)
		}

		for _, post := range page.Posts {
			visit(post)
		}

		if len(page.Posts) == 0 || int64(offset+len(page.Posts)) >= page.Total {
			return nil
		}
	}

	return nil
}

// findByWholeQuery usa SearchPublished, la búsqueda de search_posts. Pide uno
// de más por si el post excluido está entre los encontrados.
func (s *RelatedPostsService) findByWholeQuery(ctx context.Context, query, excludeSlug string, limit int) (RelatedResult, error) {
	posts, err := s.posts.SearchPublished(ctx, query, limit+1)
	if err != nil {
		return RelatedResult{}, fmt.Errorf("find related posts: %w", err)
	}

	result := RelatedResult{Mode: RelatedModeText, Posts: []RelatedPost{}}
	for _, post := range posts {
		if post.Slug == excludeSlug {
			continue
		}

		result.Posts = append(result.Posts, RelatedPost{Post: post, Score: wholeQueryScore})
		if len(result.Posts) == limit {
			break
		}
	}

	return result, nil
}
