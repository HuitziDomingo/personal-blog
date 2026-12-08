package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// failingChunks es un ChunkRepository cuyo ListByModel falla (ADR-015).
type failingChunks struct {
	domain.ChunkRepository
	err error
}

func (f failingChunks) ListByModel(context.Context, string) ([]domain.Chunk, error) {
	return nil, f.err
}

func newRelated(t *testing.T, f *ragFixture, minScore float64) *RelatedPostsService {
	t.Helper()

	related, err := NewRelatedPosts(f.posts, f.chunks, f.embedder, RelatedConfig{MinScore: minScore, EmbedTimeout: time.Second},
		slog.New(slog.NewJSONHandler(f.logs, nil)))
	require.NoError(t, err)

	return related
}

func relatedSlugs(result RelatedResult) []string {
	slugs := []string{}
	for _, post := range result.Posts {
		slugs = append(slugs, post.Post.Slug)
	}

	return slugs
}

func TestNewRelatedPostsValidatesItsConfig(t *testing.T) {
	posts, chunks, embedder := NewPostService(newFakePostRepository(), time.Now), newFakeChunkRepository(), &fakeEmbedder{model: "m"}
	ok := RelatedConfig{MinScore: 0.6, EmbedTimeout: time.Second}

	_, err := NewRelatedPosts(posts, chunks, embedder, ok, slog.Default())
	require.NoError(t, err)

	_, err = NewRelatedPosts(posts, chunks, nil, ok, slog.Default())
	require.Error(t, err)

	_, err = NewRelatedPosts(posts, chunks, embedder, RelatedConfig{MinScore: 1.5, EmbedTimeout: time.Second}, slog.Default())
	require.Error(t, err)

	_, err = NewRelatedPosts(posts, chunks, embedder, RelatedConfig{MinScore: 0.6}, slog.Default())
	require.Error(t, err)
}

func TestFindRelatedWithEmbeddings(t *testing.T) {
	f := newRAGFixture(t, 0.2)
	agents := f.publish(t, "orquestar-agentes", "Orquestar agentes", "Un orquestador coordina agentes con herramientas.")
	f.publish(t, "recetas", "Recetas de pan", "Harina, agua, sal y levadura.")
	f.publish(t, "actual", "Borrador actual", "Orquestador de agentes con herramientas propias.")
	related := newRelated(t, f, 0.2)

	result, err := related.FindRelated(t.Context(), "  el orquestador coordina agentes y herramientas  ", "actual", 0)

	require.NoError(t, err)
	assert.Equal(t, RelatedModeEmbeddings, result.Mode)
	require.Len(t, result.Posts, 1, "el post actual se excluye y el de recetas no supera el umbral")
	assert.Equal(t, agents.Slug, result.Posts[0].Post.Slug)
	assert.Equal(t, agents.Excerpt, result.Posts[0].Post.Excerpt)
	assert.Greater(t, result.Posts[0].Score, 0.2)
	assert.LessOrEqual(t, result.Posts[0].Score, 1.0)
	assert.Equal(t, []string{"el orquestador coordina agentes y herramientas"}, f.embedder.queries)
}

// Un post con varios fragmentos aparece una vez, con el puntaje de su mejor
// fragmento.
func TestFindRelatedWithEmbeddingsKeepsTheBestChunkPerPost(t *testing.T) {
	f := newRAGFixture(t, 0.1)
	long := f.publish(t, "largo", "Largo", "Intro.\n\n## Agentes\n\nAgentes y herramientas.\n\n## Agentes otra vez\n\nAgentes y orquestador.")
	f.publish(t, "corto", "Corto", "Agentes.")
	related := newRelated(t, f, 0.1)

	result, err := related.FindRelated(t.Context(), "agentes herramientas", "", 5)

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{long.Slug, "corto"}, relatedSlugs(result))
	assert.GreaterOrEqual(t, result.Posts[0].Score, result.Posts[1].Score, "del más parecido al menos")
	require.Greater(t, len(f.chunks.chunksOf(long.ID)), 1)
}

func TestFindRelatedWithEmbeddingsRespectsTheLimit(t *testing.T) {
	f := newRAGFixture(t, 0.1)
	for i := range 4 {
		f.publish(t, fmt.Sprintf("agentes-%d", i), fmt.Sprintf("Agentes %d", i), "Agentes y herramientas.")
	}
	related := newRelated(t, f, 0.1)

	result, err := related.FindRelated(t.Context(), "agentes", "", 2)

	require.NoError(t, err)
	assert.Len(t, result.Posts, 2)
}

// Un post que sigue en el índice pero ya no está publicado no se devuelve.
func TestFindRelatedWithEmbeddingsSkipsPostsThatAreNoLongerPublished(t *testing.T) {
	f := newRAGFixture(t, 0.1)
	published := f.publish(t, "publicado", "Agentes", "Agentes y herramientas.")
	require.NoError(t, f.chunks.ReplacePostChunks(t.Context(), "huerfano", []domain.Chunk{{
		PostID: "huerfano", Slug: "huerfano", PostTitle: "Agentes", Text: "Agentes y herramientas.",
		Embedding: wordVector("Agentes y herramientas."), Model: f.embedder.Model(),
	}}))
	related := newRelated(t, f, 0.1)

	result, err := related.FindRelated(t.Context(), "agentes herramientas", "", 5)

	require.NoError(t, err)
	assert.Equal(t, []string{published.Slug}, relatedSlugs(result))
}

func TestFindRelatedWithEmbeddingsAndNothingAboveTheThreshold(t *testing.T) {
	f := newRAGFixture(t, 0.9)
	f.publish(t, "recetas", "Recetas", "Harina y agua.")
	related := newRelated(t, f, 0.9)

	result, err := related.FindRelated(t.Context(), "agentes", "", 5)

	require.NoError(t, err)
	assert.Equal(t, RelatedModeEmbeddings, result.Mode)
	assert.Empty(t, result.Posts)
	assert.NotNil(t, result.Posts, "una lista vacía, no nula")
}

func TestFindRelatedByText(t *testing.T) {
	f := newPostFixture()
	f.createPost(t, PostInput{Title: "Agentes uno", Content: "x", Status: domain.PostStatusPublished})
	f.createPost(t, PostInput{Title: "Agentes dos", Content: "x", Status: domain.PostStatusPublished})
	current := f.createPost(t, PostInput{Title: "Agentes actual", Content: "x", Status: domain.PostStatusPublished})
	f.createPost(t, PostInput{Title: "Recetas", Content: "x", Status: domain.PostStatusPublished})
	related := NewTextRelatedPosts(f.service, slog.Default())

	result, err := related.FindRelated(t.Context(), "AGENTES", current.Slug, 2)

	require.NoError(t, err)
	assert.Equal(t, RelatedModeText, related.Mode())
	assert.Equal(t, RelatedModeText, result.Mode)
	assert.ElementsMatch(t, []string{"agentes-uno", "agentes-dos"}, relatedSlugs(result), "dos, sin el actual")
	for _, post := range result.Posts {
		assert.InDelta(t, 1.0, post.Score, 0, "por texto, todo resultado contiene la consulta")
	}
}

// Sin índice no se gasta una llamada al proveedor: se busca por texto.
func TestFindRelatedFallsBackToTextWithoutAnIndex(t *testing.T) {
	f := newRAGFixture(t, 0.2)
	related := newRelated(t, f, 0.2)
	_, err := f.posts.Create(t.Context(), testAuthorID, PostInput{Title: "Agentes", Content: "x", Status: domain.PostStatusPublished})
	require.NoError(t, err)
	f.rag.Wait()
	for _, state := range mustIndexStates(t, f.chunks) {
		require.NoError(t, f.chunks.DeletePostChunks(t.Context(), state.PostID))
	}

	result, err := related.FindRelated(t.Context(), "agentes", "", 5)

	require.NoError(t, err)
	assert.Equal(t, RelatedModeText, result.Mode)
	assert.Equal(t, []string{"agentes"}, relatedSlugs(result))
	assert.Empty(t, f.embedder.queries)
	assert.Contains(t, f.logs.String(), "fell back to text search")
}

func TestFindRelatedFallsBackToTextWhenTheProviderFails(t *testing.T) {
	f := newRAGFixture(t, 0.2)
	f.publish(t, "agentes", "Agentes", "Agentes y herramientas.")
	f.embedder.queryErr = fmt.Errorf("gemini: %w: quota", domain.ErrAssistantUnavailable)
	related := newRelated(t, f, 0.2)

	result, err := related.FindRelated(t.Context(), "agentes", "", 5)

	require.NoError(t, err)
	assert.Equal(t, RelatedModeText, result.Mode)
	assert.Equal(t, []string{"agentes"}, relatedSlugs(result))
	assert.Contains(t, f.logs.String(), "fell back to text search")
}

func TestFindRelatedReturnsUnexpectedErrors(t *testing.T) {
	f := newRAGFixture(t, 0.2)
	related, err := NewRelatedPosts(f.posts, failingChunks{err: errors.New("mongo down")}, f.embedder,
		RelatedConfig{MinScore: 0.2, EmbedTimeout: time.Second}, slog.Default())
	require.NoError(t, err)

	_, err = related.FindRelated(t.Context(), "agentes", "", 5)

	require.ErrorContains(t, err, "mongo down")
	assert.NotErrorIs(t, err, domain.ErrInvalidInput)
}

func TestFindRelatedRejectsInvalidInput(t *testing.T) {
	related := NewTextRelatedPosts(newPostFixture().service, slog.Default())

	tests := []struct {
		name        string
		query       string
		excludeSlug string
		limit       int
		want        string
	}{
		{"consulta vacía", "   ", "", 0, "query must have 1 to 200 characters"},
		{"consulta larga", strings.Repeat("á", MaxSearchQueryLength+1), "", 0, "query must have 1 to 200 characters"},
		{"slug largo", "agentes", strings.Repeat("a", MaxSlugLength+1), 0, "excludeSlug must have at most"},
		{"límite negativo", "agentes", "", -1, "limit must be between 1 and 20"},
		{"límite alto", "agentes", "", MaxRelatedLimit + 1, "limit must be between 1 and 20"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := related.FindRelated(t.Context(), tt.query, tt.excludeSlug, tt.limit)

			require.ErrorIs(t, err, domain.ErrInvalidInput)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func mustIndexStates(t *testing.T, chunks *fakeChunkRepository) []domain.PostIndexState {
	t.Helper()

	states, err := chunks.IndexStates(t.Context())
	require.NoError(t, err)

	return states
}
