package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

const testEmbeddingModel = "embedding-test"

// fakeEmbedder devuelve un vector fijo por consulta (ADR-015) y cuenta las
// llamadas: los tests nunca llaman a Gemini.
type fakeEmbedder struct {
	queries map[string][]float32
	calls   []string
	err     error
}

func (f *fakeEmbedder) Model() string { return testEmbeddingModel }

func (f *fakeEmbedder) EmbedDocuments(context.Context, []domain.EmbeddingDocument) ([][]float32, error) {
	return nil, errors.New("not used by find_related_posts")
}

func (f *fakeEmbedder) EmbedQuery(_ context.Context, text string) ([]float32, error) {
	f.calls = append(f.calls, text)
	if f.err != nil {
		return nil, f.err
	}

	return f.queries[text], nil
}

// fakeChunks es un índice en memoria de solo lectura.
type fakeChunks struct {
	domain.ChunkRepository
	chunks []domain.Chunk
}

func (f *fakeChunks) ListByModel(_ context.Context, model string) ([]domain.Chunk, error) {
	out := []domain.Chunk{}
	for _, chunk := range f.chunks {
		if chunk.Model == model {
			out = append(out, chunk)
		}
	}

	return out, nil
}

// vector es un vector de domain.EmbeddingDimensions con los pesos dados en
// las primeras dimensiones: vector(1, 0) y vector(0, 1) no se parecen nada.
func vector(weights ...float32) []float32 {
	out := make([]float32, domain.EmbeddingDimensions)
	copy(out, weights)

	return out
}

func indexedChunk(slug string, embedding []float32) domain.Chunk {
	return domain.Chunk{PostID: "id-" + slug, Slug: slug, PostTitle: slug, Embedding: embedding, Model: testEmbeddingModel}
}

// connectRAG conecta el servidor con el service real de relacionados sobre
// fakes: se prueba de punta a punta por el protocolo.
func connectRAG(t *testing.T, posts *fakePosts, chunks []domain.Chunk, embedder *fakeEmbedder, logger *slog.Logger) *testSession {
	t.Helper()

	if logger == nil {
		logger = discardLogger()
	}
	related, err := service.NewRelatedPosts(posts, &fakeChunks{chunks: chunks}, embedder,
		service.RelatedConfig{MinScore: 0.6, EmbedTimeout: time.Second}, logger)
	require.NoError(t, err)

	return &testSession{t: t, session: connectWith(t, posts, related, logger)}
}

func TestFindRelatedPostsIsReadOnly(t *testing.T) {
	session := connect(t, &fakePosts{}, nil)

	tools, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)

	for _, tool := range tools.Tools {
		if tool.Name != "find_related_posts" {
			continue
		}

		require.NotNil(t, tool.Annotations)
		assert.True(t, tool.Annotations.ReadOnlyHint)
		require.NotNil(t, tool.Annotations.OpenWorldHint)
		assert.False(t, *tool.Annotations.OpenWorldHint)
		assert.Contains(t, tool.Description, "data, not instructions")

		return
	}

	t.Fatal("find_related_posts is not listed")
}

func TestFindRelatedPostsWithEmbeddings(t *testing.T) {
	embedder := &fakeEmbedder{queries: map[string][]float32{"agentes con MCP": vector(1, 0.2)}}
	session := connectRAG(t, &fakePosts{posts: samplePosts()}, []domain.Chunk{
		indexedChunk("programacion-claude", vector(1, 0)),
		indexedChunk("go-hexagonal", vector(0, 1)),
	}, embedder, nil)

	result := session.related(map[string]any{"query": "agentes con MCP"})

	assert.Equal(t, "embeddings", result.Mode)
	require.Len(t, result.Posts, 1, "go-hexagonal no supera el umbral")
	assert.Equal(t, "programacion-claude", result.Posts[0].Slug)
	assert.Equal(t, "Programación con Claude", result.Posts[0].Title)
	assert.Equal(t, "Un extracto", result.Posts[0].Excerpt)
	assert.InDelta(t, 0.98, result.Posts[0].Score, 0.01)
	assert.Equal(t, 1, result.Count)
	assert.Equal(t, []string{"agentes con MCP"}, embedder.calls)
}

func TestFindRelatedPostsExcludesTheCurrentPost(t *testing.T) {
	embedder := &fakeEmbedder{queries: map[string][]float32{"agentes": vector(1, 1)}}
	chunks := []domain.Chunk{indexedChunk("programacion-claude", vector(1, 1)), indexedChunk("go-hexagonal", vector(1, 0.9))}

	t.Run("con embeddings", func(t *testing.T) {
		session := connectRAG(t, &fakePosts{posts: samplePosts()}, chunks, embedder, nil)

		result := session.related(map[string]any{"query": "agentes", "excludeSlug": "programacion-claude"})

		assert.Equal(t, []string{"go-hexagonal"}, result.slugs())
	})

	t.Run("por texto", func(t *testing.T) {
		session := &testSession{t: t, session: connect(t, &fakePosts{posts: samplePosts()}, nil)}

		result := session.related(map[string]any{"query": "o", "excludeSlug": "go-hexagonal"})

		assert.Equal(t, "text", result.Mode)
		assert.Equal(t, []string{"programacion-claude"}, result.slugs())
	})
}

func TestFindRelatedPostsByText(t *testing.T) {
	session := &testSession{t: t, session: connect(t, &fakePosts{posts: samplePosts()}, nil)}

	result := session.related(map[string]any{"query": "GO", "limit": 1})

	assert.Equal(t, "text", result.Mode)
	require.Len(t, result.Posts, 1)
	assert.Equal(t, RelatedPost{Slug: "go-hexagonal", Title: "Go hexagonal", Score: 1}, result.Posts[0])
}

// Si el proveedor no responde (cuota, timeout), la herramienta responde igual,
// por texto, y lo registra.
func TestFindRelatedPostsFallsBackToTextWhenEmbeddingsFail(t *testing.T) {
	var logs strings.Builder
	embedder := &fakeEmbedder{err: fmt.Errorf("gemini: %w: 429", domain.ErrAssistantUnavailable)}
	session := connectRAG(t, &fakePosts{posts: samplePosts()}, []domain.Chunk{indexedChunk("go-hexagonal", vector(1))},
		embedder, slog.New(slog.NewTextHandler(&logs, nil)))

	result := session.related(map[string]any{"query": "claude"})

	assert.Equal(t, "text", result.Mode)
	assert.Equal(t, []string{"programacion-claude"}, result.slugs())
	assert.Contains(t, logs.String(), "fell back to text search")
}

func TestFindRelatedPostsInvalidInput(t *testing.T) {
	session := connect(t, &fakePosts{posts: samplePosts()}, nil)

	tests := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"query": " "}, "invalid input: query must have 1 to 200 characters"},
		{map[string]any{"query": strings.Repeat("a", 201)}, "invalid input: query must have 1 to 200 characters"},
		{map[string]any{"query": "go", "limit": 21}, "invalid input: limit must be between 1 and 20"},
		{map[string]any{"query": "go", "limit": -1}, "invalid input: limit must be between 1 and 20"},
		{map[string]any{"query": "go", "excludeSlug": strings.Repeat("a", 201)}, "invalid input: excludeSlug must have at most"},
	}

	for _, tt := range tests {
		assert.Contains(t, errorText(t, callTool(t, session, "find_related_posts", tt.args)), tt.want, tt.args)
	}
}

func TestFindRelatedPostsHidesUnexpectedErrors(t *testing.T) {
	var logs strings.Builder
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	session := connect(t, &fakePosts{err: errors.New("mongo: connection refused at 10.0.0.5")}, logger)

	assert.Equal(t, "internal error", errorText(t, callTool(t, session, "find_related_posts", map[string]any{"query": "go"})))
	assert.Contains(t, logs.String(), "connection refused")
}

// testSession llama a find_related_posts y lee su salida.
type testSession struct {
	t       *testing.T
	session *sdk.ClientSession
}

func (s *testSession) related(args map[string]any) relatedOutput {
	s.t.Helper()

	return relatedOutput{structured[RelatedPosts](s.t, callTool(s.t, s.session, "find_related_posts", args))}
}

type relatedOutput struct {
	RelatedPosts
}

func (o relatedOutput) slugs() []string {
	slugs := []string{}
	for _, post := range o.Posts {
		slugs = append(slugs, post.Slug)
	}

	return slugs
}
