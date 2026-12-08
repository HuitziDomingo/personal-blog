package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// fakeCoverSuggester es el asistente ya validado (ADR-015): nunca llama a
// Gemini ni a Cloudflare.
type fakeCoverSuggester struct {
	drafts     []domain.Draft
	suggestion domain.CoverSuggestion
	err        error
}

func (f *fakeCoverSuggester) SuggestCover(_ context.Context, draft domain.Draft) (domain.CoverSuggestion, error) {
	f.drafts = append(f.drafts, draft)

	return f.suggestion, f.err
}

// withCoverIdeas registra la herramienta con el service real sobre fakes.
func withCoverIdeas(t *testing.T, posts Posts, suggester *fakeCoverSuggester) Option {
	t.Helper()

	ideas, err := service.NewCoverIdeaService(posts, suggester)
	require.NoError(t, err)

	return WithCoverIdeas(ideas)
}

func toolNames(t *testing.T, posts Posts, options ...Option) map[string]bool {
	t.Helper()

	tools, err := connect(t, posts, nil, options...).ListTools(t.Context(), nil)
	require.NoError(t, err)

	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
		if tool.Name == "propose_cover_idea" {
			require.NotNil(t, tool.Annotations)
			assert.True(t, tool.Annotations.ReadOnlyHint)
			require.NotNil(t, tool.Annotations.OpenWorldHint)
			assert.False(t, *tool.Annotations.OpenWorldHint)
			assert.Contains(t, tool.Description, "never generates")
		}
	}

	return names
}

// Sin la configuración del asistente, la herramienta no se registra: el
// cliente no la ve y no gasta un paso en llamarla.
func TestProposeCoverIdeaIsOnlyListedWhenConfigured(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}

	assert.False(t, toolNames(t, posts)["propose_cover_idea"])
	assert.True(t, toolNames(t, posts, withCoverIdeas(t, posts, &fakeCoverSuggester{}))["propose_cover_idea"])
}

func TestProposeCoverIdeaWithoutConfigurationIsAnUnknownTool(t *testing.T) {
	session := connect(t, &fakePosts{posts: samplePosts()}, nil)

	_, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: "propose_cover_idea", Arguments: map[string]any{"slug": "go-hexagonal"}})

	require.ErrorContains(t, err, "propose_cover_idea")
}

func TestProposeCoverIdea(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	suggester := &fakeCoverSuggester{suggestion: domain.CoverSuggestion{Subject: "hexagonal tiles linked by ports", Alt: "Hexágonos conectados."}}
	session := connect(t, posts, nil, withCoverIdeas(t, posts, suggester))

	idea := structured[CoverIdea](t, callTool(t, session, "propose_cover_idea", map[string]any{"slug": "go-hexagonal"}))

	assert.Equal(t, CoverIdea{Slug: "go-hexagonal", Subject: "hexagonal tiles linked by ports", Alt: "Hexágonos conectados."}, idea)
	assert.Equal(t, []domain.Draft{{Title: "Go hexagonal", Content: "Puertos."}}, suggester.drafts)
}

func TestProposeCoverIdeaErrors(t *testing.T) {
	tests := []struct {
		name string
		slug string
		err  error
		want string
	}{
		{"slug vacío", " ", nil, "invalid input: slug must have 1 to 80 characters"},
		{"slug largo", strings.Repeat("a", 81), nil, "invalid input: slug must have 1 to 80 characters"},
		{"no existe", "no-existe", nil, "post not found"},
		{"proveedor caído", "go-hexagonal", fmt.Errorf("gemini: %w: 503", domain.ErrAssistantUnavailable), "the writing assistant is unavailable; try again later"},
		{"cuota con Retry-After", "go-hexagonal", &domain.ProviderRetryAfterError{Err: fmt.Errorf("gemini: %w: 429", domain.ErrAssistantUnavailable), RetryAfter: 37 * time.Second}, "the writing assistant is unavailable; retry after 37s"},
		{"salida inválida", "go-hexagonal", fmt.Errorf("%w: subject too long", domain.ErrAssistantInvalidOutput), "the writing assistant returned an invalid suggestion; try again"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			posts := &fakePosts{posts: samplePosts()}
			session := connect(t, posts, nil, withCoverIdeas(t, posts, &fakeCoverSuggester{err: tt.err}))

			text := errorText(t, callTool(t, session, "propose_cover_idea", map[string]any{"slug": tt.slug}))

			assert.Equal(t, tt.want, text)
			assert.NotContains(t, text, "gemini")
		})
	}
}

func TestProposeCoverIdeaHidesUnexpectedErrors(t *testing.T) {
	posts := &fakePosts{posts: samplePosts()}
	failing := &fakePosts{err: errors.New("mongo: connection refused")}
	session := connect(t, posts, nil, withCoverIdeas(t, failing, &fakeCoverSuggester{}))

	assert.Equal(t, "internal error", errorText(t, callTool(t, session, "propose_cover_idea", map[string]any{"slug": "go-hexagonal"})))
}
