package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

func newCoverIdeas(t *testing.T, f postFixture, suggester *fakeCoverSuggester) *CoverIdeaService {
	t.Helper()

	ideas, err := NewCoverIdeaService(f.service, suggester)
	require.NoError(t, err)

	return ideas
}

func TestNewCoverIdeaServiceNeedsItsDependencies(t *testing.T) {
	_, err := NewCoverIdeaService(newPostFixture().service, nil)
	require.Error(t, err)

	_, err = NewCoverIdeaService(nil, &fakeCoverSuggester{})
	require.Error(t, err)
}

func TestProposeCoverIdea(t *testing.T) {
	f := newPostFixture()
	post := f.createPost(t, PostInput{Title: "Orquestar agentes", Content: "# Agentes\n\nUn orquestador.", Status: domain.PostStatusPublished})
	suggester := &fakeCoverSuggester{suggestion: domain.CoverSuggestion{Subject: "a conductor's baton over glowing nodes", Alt: "Batuta sobre nodos."}}

	idea, err := newCoverIdeas(t, f, suggester).ProposeCoverIdea(t.Context(), "  "+post.Slug+" ")

	require.NoError(t, err)
	assert.Equal(t, suggester.suggestion, idea)
	assert.Equal(t, []domain.Draft{{Title: "Orquestar agentes", Content: "# Agentes\n\nUn orquestador."}}, suggester.drafts,
		"solo el título y el contenido del post, como la vista previa del admin")
}

// Un borrador no existe para el MCP: no se llama al asistente.
func TestProposeCoverIdeaOnlyForPublishedPosts(t *testing.T) {
	f := newPostFixture()
	draft := f.createPost(t, draftInput("Borrador"))
	suggester := &fakeCoverSuggester{}
	ideas := newCoverIdeas(t, f, suggester)

	for _, slug := range []string{draft.Slug, "no-existe"} {
		_, err := ideas.ProposeCoverIdea(t.Context(), slug)

		require.ErrorIs(t, err, domain.ErrNotFound, slug)
	}
	assert.Empty(t, suggester.drafts)
}

func TestProposeCoverIdeaRejectsInvalidSlugs(t *testing.T) {
	f := newPostFixture()
	suggester := &fakeCoverSuggester{}
	ideas := newCoverIdeas(t, f, suggester)

	for _, slug := range []string{"", "   ", strings.Repeat("a", MaxSlugLength+1)} {
		_, err := ideas.ProposeCoverIdea(t.Context(), slug)

		require.ErrorIs(t, err, domain.ErrInvalidInput)
		assert.ErrorContains(t, err, "slug must have 1 to 80 characters")
	}
	assert.Empty(t, suggester.drafts)
}

func TestProposeCoverIdeaPassesAssistantErrorsThrough(t *testing.T) {
	f := newPostFixture()
	post := f.createPost(t, PostInput{Title: "Agentes", Content: "x", Status: domain.PostStatusPublished})
	suggester := &fakeCoverSuggester{err: fmt.Errorf("suggest cover: %w", domain.ErrAssistantUnavailable)}

	_, err := newCoverIdeas(t, f, suggester).ProposeCoverIdea(t.Context(), post.Slug)

	require.ErrorIs(t, err, domain.ErrAssistantUnavailable)
}
