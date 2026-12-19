package service

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

func TestRelatedTerms(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{name: "minúsculas, sin palabras vacías ni cortas", query: "Cómo orquestar agentes de IA con MCP en Go", want: []string{"orquestar", "agentes", "mcp"}},
		{name: "palabras vacías en inglés", query: "Building the tools for an agent", want: []string{"building", "tools", "agent"}},
		{name: "letras y dígitos, la puntuación separa", query: "Go 1.27: gemini-3.6-flash y ADR-038", want: []string{"gemini", "flash", "adr", "038"}},
		{name: "acentos y ñ son letras", query: "Diseño de la sesión", want: []string{"diseño", "sesión"}},
		{name: "un término repetido cuenta una vez", query: "agentes Agentes AGENTES herramientas", want: []string{"agentes", "herramientas"}},
		{name: "solo palabras vacías o cortas", query: "de la y en el", want: []string{}},
		{name: "como mucho 10, en orden", query: "uno1 dos2 tres3 cuatro4 cinco5 seis6 siete7 ocho8 nueve9 diez10 once11", want: []string{"uno1", "dos2", "tres3", "cuatro4", "cinco5", "seis6", "siete7", "ocho8", "nueve9", "diez10"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, relatedTerms(tt.query))
		})
	}
}

// publishRelated crea un post publicado y adelanta el reloj una hora, para que
// cada post tenga un publishedAt distinto.
func publishRelated(t *testing.T, f postFixture, title, content string, tags ...string) *domain.Post {
	t.Helper()

	post := f.createPost(t, PostInput{Title: title, Content: content, Tags: tags, Status: domain.PostStatusPublished})
	f.clock.Advance(time.Hour)

	return post
}

func TestFindRelatedByTermsOrdersByMatchedTerms(t *testing.T) {
	f := newPostFixture()
	publishRelated(t, f, "Recetas de cocina", "Nada que ver.")
	publishRelated(t, f, "Un agente", "Solo habla de agentes.")
	publishRelated(t, f, "Servidor MCP", "Un servidor MCP en Go para agentes.")
	publishRelated(t, f, "Notas", "Texto sin relación.", "mcp")
	related := NewTextRelatedPosts(f.service, slog.Default())

	// La consulta exacta no aparece en ningún post: antes de ADR-038 daba 0.
	result, err := related.FindRelated(t.Context(), "Cómo construir un servidor MCP para agentes de IA", "", 5)

	require.NoError(t, err)
	assert.Equal(t, RelatedModeText, result.Mode)
	assert.Equal(t, []string{"servidor-mcp", "notas", "un-agente"}, relatedSlugs(result),
		"más términos primero; en el empate, el publicado más recientemente; sin el de 0 términos")
	// Términos: construir, servidor, mcp, agentes.
	assert.InDelta(t, 3.0/4, result.Posts[0].Score, 1e-9)
	assert.InDelta(t, 1.0/4, result.Posts[1].Score, 1e-9)
	assert.InDelta(t, 1.0/4, result.Posts[2].Score, 1e-9)
}

func TestFindRelatedByTermsScoresOneWhenAllTermsMatch(t *testing.T) {
	f := newPostFixture()
	publishRelated(t, f, "Agentes con MCP", "Herramientas.")
	related := NewTextRelatedPosts(f.service, slog.Default())

	result, err := related.FindRelated(t.Context(), "agentes, MCP y herramientas", "", 5)

	require.NoError(t, err)
	require.Len(t, result.Posts, 1)
	assert.InDelta(t, 1.0, result.Posts[0].Score, 0)
}

func TestFindRelatedByTermsRespectsLimitAndExcludeSlug(t *testing.T) {
	f := newPostFixture()
	publishRelated(t, f, "Agentes uno", "x")
	publishRelated(t, f, "Agentes dos", "x")
	current := publishRelated(t, f, "Agentes y MCP", "El borrador.")
	publishRelated(t, f, "Agentes tres", "x")
	related := NewTextRelatedPosts(f.service, slog.Default())

	result, err := related.FindRelated(t.Context(), "agentes MCP", current.Slug, 2)

	require.NoError(t, err)
	assert.Equal(t, []string{"agentes-tres", "agentes-dos"}, relatedSlugs(result))
}

func TestFindRelatedByTermsMatchesTitleExcerptContentAndTags(t *testing.T) {
	f := newPostFixture()
	publishRelated(t, f, "Título con kubernetes", "x")
	f.createPost(t, PostInput{Title: "Extracto", Excerpt: "Habla de terraform.", Content: "x", Status: domain.PostStatusPublished})
	f.clock.Advance(time.Hour)
	publishRelated(t, f, "Contenido", "Usa ansible.")
	publishRelated(t, f, "Etiquetas", "x", "pulumi")
	f.createPost(t, PostInput{Title: "Borrador con kubernetes", Content: "x", Status: domain.PostStatusDraft})
	related := NewTextRelatedPosts(f.service, slog.Default())

	result, err := related.FindRelated(t.Context(), "KUBERNETES terraform Ansible pulumi", "", 10)

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"titulo-con-kubernetes", "extracto", "contenido", "etiquetas"}, relatedSlugs(result),
		"sin mayúsculas, en cada campo, y nunca un borrador")
}

// Sin términos (solo palabras vacías o cortas) se busca la consulta entera,
// como antes de ADR-038.
func TestFindRelatedWithoutTermsSearchesTheWholeQuery(t *testing.T) {
	f := newPostFixture()
	publishRelated(t, f, "Go y la IA", "x")
	publishRelated(t, f, "La IA", "x")
	related := NewTextRelatedPosts(f.service, slog.Default())

	result, err := related.FindRelated(t.Context(), "go y la ia", "", 5)

	require.NoError(t, err)
	assert.Equal(t, RelatedModeText, result.Mode)
	assert.Equal(t, []string{"go-y-la-ia"}, relatedSlugs(result))
	assert.InDelta(t, 1.0, result.Posts[0].Score, 0)
}

// pagedPublished es un publishedPosts que pagina de verdad, del más reciente
// al más antiguo, y cuenta cuántos posts entregó (ADR-015).
type pagedPublished struct {
	publishedPosts
	posts  []*domain.Post
	served int
}

func (p *pagedPublished) ListPublished(_ context.Context, _ string, limit, offset int) (PostPage, error) {
	end := min(offset+limit, len(p.posts))
	if offset >= end {
		return PostPage{Posts: []*domain.Post{}, Total: int64(len(p.posts))}, nil
	}

	p.served += end - offset

	return PostPage{Posts: p.posts[offset:end], Total: int64(len(p.posts))}, nil
}

// Se recorren como mucho maxSearchScan publicados, del más reciente al más
// antiguo, como en SearchPublished: el más antiguo queda fuera.
func TestFindRelatedByTermsScansAtMostTheSearchLimit(t *testing.T) {
	newest := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	posts := []*domain.Post{}
	for i := range maxSearchScan + 1 {
		publishedAt := newest.Add(-time.Duration(i) * time.Minute)
		title := fmt.Sprintf("Relleno %d", i)
		if i == maxSearchScan {
			title = "Post antiguo"
		}
		posts = append(posts, &domain.Post{Slug: fmt.Sprintf("post-%d", i), Title: title, PublishedAt: &publishedAt})
	}
	source := &pagedPublished{posts: posts}
	related := NewTextRelatedPosts(source, slog.Default())

	result, err := related.FindRelated(t.Context(), "antiguo", "", 5)

	require.NoError(t, err)
	assert.Empty(t, result.Posts)
	assert.Equal(t, maxSearchScan, source.served)
}
