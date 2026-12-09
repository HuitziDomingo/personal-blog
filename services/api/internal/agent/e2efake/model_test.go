//go:build e2e

package e2efake_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent/e2efake"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/mcp"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// El guion corre contra el orquestador real y el servidor MCP real del
// blog, sobre posts en memoria (ADR-015): así se comprueba que sus
// sugerencias pasan la validación real, como en E2E.

type memoryPosts struct {
	posts []*domain.Post
}

func (m memoryPosts) ListPublished(_ context.Context, _ string, limit, offset int) (service.PostPage, error) {
	return service.PostPage{Posts: m.posts, Total: int64(len(m.posts)), Limit: limit, Offset: offset}, nil
}

func (m memoryPosts) GetPublished(_ context.Context, slug string) (*domain.Post, error) {
	for _, post := range m.posts {
		if post.Slug == slug {
			return post, nil
		}
	}

	return nil, domain.ErrNotFound
}

func (m memoryPosts) SearchPublished(_ context.Context, query string, _ int) ([]*domain.Post, error) {
	out := []*domain.Post{}
	for _, post := range m.posts {
		if strings.Contains(post.Title+" "+post.Content+" "+strings.Join(post.Tags, " "), query) {
			out = append(out, post)
		}
	}

	return out, nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newOrchestrator(t *testing.T) *agent.Orchestrator {
	t.Helper()

	published := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	posts := memoryPosts{posts: []*domain.Post{{
		Slug: "mcp-en-go", Title: "Un servidor MCP en Go", Tags: []string{"mcp"},
		Content: "# Un servidor MCP en Go\n\nEl protocolo mcp publica herramientas.",
		Status:  domain.PostStatusPublished, PublishedAt: &published,
	}}}

	server := mcp.NewServer(posts, service.NewTextRelatedPosts(posts, discardLogger()), "test", discardLogger())
	tools, err := agent.ConnectMCP(t.Context(), server, "test")
	require.NoError(t, err)
	t.Cleanup(func() { _ = tools.Close() })

	orchestrator, err := agent.New(e2efake.New(), tools, agent.Config{
		Model:         "gemini-primary",
		FallbackModel: "gemini-fallback",
		Budget:        agent.DefaultBudget(),
		Logger:        discardLogger(),
	})
	require.NoError(t, err)

	return orchestrator
}

func run(t *testing.T, title string) (domain.AgentRun, error) {
	t.Helper()

	return newOrchestrator(t).Run(t.Context(), agent.RunRequest{
		PostID: "post-1",
		UserID: "user-1",
		Draft: domain.AgentDraft{
			Slug:    "agentes-con-mcp",
			Title:   title,
			Excerpt: "Cómo un agente usa herramientas.",
			Tags:    []string{"mcp"},
			Content: "# Agentes\n\nUn agente usa herramientas del protocolo mcp para leer posts. Luego propone cambios.",
		},
	})
}

func kinds(suggestions []domain.AgentSuggestion) []domain.AgentSuggestionKind {
	out := make([]domain.AgentSuggestionKind, 0, len(suggestions))
	for _, s := range suggestions {
		out = append(out, s.Kind)
	}

	return out
}

var allKinds = []domain.AgentSuggestionKind{
	domain.AgentSuggestionInternalLink, domain.AgentSuggestionStyleSEO, domain.AgentSuggestionCoverIdea,
}

func TestScriptEndsDoneWithTheThreeSuggestionKinds(t *testing.T) {
	result, err := run(t, "Agentes con MCP")

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunDone, result.Status)
	assert.Empty(t, result.Discarded, "every suggestion passes the real validation")
	assert.Equal(t, allKinds, kinds(result.Suggestions))
	assert.Equal(t, "mcp-en-go", result.Suggestions[0].Slug)
	assert.Equal(t, "mcp", result.Suggestions[0].AnchorText)
	assert.Equal(t, "Un agente usa herramientas del protocolo mcp para leer posts.", result.Suggestions[1].Before)

	// Una vuelta con dos herramientas reales y el cierre.
	assert.Equal(t, 2, result.Usage.Turns)
	assert.Equal(t, 2, result.Usage.ToolCalls)
	var tools []string
	for _, step := range result.Steps {
		if step.Kind == domain.AgentStepTool {
			assert.Empty(t, step.Rejected)
			assert.Empty(t, step.Error)
			tools = append(tools, step.Tool)
		}
	}
	assert.Equal(t, []string{"find_related_posts", "review_style_seo"}, tools)
}

func TestCutMarkerRunsOutOfTurnsAndStillCloses(t *testing.T) {
	result, err := run(t, "Agentes "+e2efake.MarkerCut)

	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunCut, result.Status)
	assert.Equal(t, domain.AgentCutTurns, result.CutReason)
	assert.Equal(t, agent.DefaultBudget().MaxTurns+1, result.Usage.Turns, "every turn plus the closing one")
	assert.Equal(t, allKinds, kinds(result.Suggestions))
	for _, step := range result.Steps {
		assert.Empty(t, step.Rejected, "no call is repeated")
	}
}

func TestErrorMarkersEndInTheirStatus(t *testing.T) {
	tests := []struct {
		marker     string
		status     domain.AgentRunStatus
		retryAfter time.Duration
		modelSteps int
	}{
		{e2efake.MarkerQuota, domain.AgentRunQuotaExhausted, e2efake.QuotaRetryAfter, 1},
		// El orquestador prueba una vez el respaldo, que también falla.
		{e2efake.MarkerUnavailable, domain.AgentRunProviderUnavailable, 0, 2},
		{e2efake.MarkerFailed, domain.AgentRunFailed, 0, 1},
	}

	for _, tt := range tests {
		t.Run(tt.marker, func(t *testing.T) {
			result, err := run(t, "Agentes "+tt.marker)

			require.Error(t, err)
			assert.Equal(t, tt.status, result.Status)
			assert.Equal(t, tt.retryAfter, result.RetryAfter)
			assert.Empty(t, result.Suggestions)
			assert.Len(t, result.Steps, tt.modelSteps)
		})
	}
}
