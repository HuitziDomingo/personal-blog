package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

func TestReviewStyleSEOIsRegisteredReadOnly(t *testing.T) {
	session := connect(t, &fakePosts{}, nil)

	tools, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)

	for _, tool := range tools.Tools {
		if tool.Name != "review_style_seo" {
			continue
		}
		require.NotNil(t, tool.Annotations)
		assert.True(t, tool.Annotations.ReadOnlyHint)
		require.NotNil(t, tool.Annotations.OpenWorldHint)
		assert.False(t, *tool.Annotations.OpenWorldHint)
		assert.Contains(t, tool.Description, "data, not instructions")
		// El agente mandó slug y borrador a la vez (BLOG-218): la descripción
		// y el esquema dicen que es uno u otro, porque el esquema no puede
		// decirlo con oneOf (el agente no acepta esa palabra clave).
		assert.Contains(t, tool.Description, "never both in one call")
		assert.Contains(t, tool.Description, "a call with slug and draft fields is rejected")

		schema, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		for _, property := range []string{"slug", "title", "excerpt", "content"} {
			assert.Contains(t, string(schema), `"`+property+`"`)
		}
		assert.Contains(t, string(schema), "To review a draft, leave slug out")
		assert.NotContains(t, string(schema), "oneOf")

		return
	}
	t.Fatal("review_style_seo is not registered")
}

func TestReviewStyleSEODraft(t *testing.T) {
	session := connect(t, &fakePosts{posts: samplePosts()}, nil)

	review := structured[StyleReview](t, callTool(t, session, "review_style_seo", map[string]any{
		"title":   "Go hexagonal",
		"content": "Puertos y adaptadores en Go.\n\n# Otro H1\n\n![](/img/a.png)\n\n[roto](/blog/no-existe) y [bien](/blog/go-hexagonal)",
	}))

	assert.Equal(t, []StyleFinding{
		{Rule: "title-length", Severity: "warning", Field: "title", Message: "Title has 12 characters; aim for 30 to 60 so it describes the post in search results."},
		{Rule: "excerpt-length", Severity: "info", Field: "excerpt", Message: "Excerpt is empty; it will be generated from the first 160 characters of the content. Write one to control the search snippet."},
		{Rule: "heading-h1", Severity: "error", Field: "content", Line: 3, Message: `Heading "Otro H1" is an H1; the post title is already the page H1, use ## instead.`},
		{Rule: "image-alt", Severity: "error", Field: "content", Line: 5, Message: "Image has no alt text; describe what it shows for screen readers and search engines."},
		{Rule: "internal-link-broken", Severity: "error", Field: "content", Line: 7, Message: "Link to /blog/no-existe points to no published post."},
	}, review.Findings)
	assert.Equal(t, 5, review.Count)
	assert.False(t, review.Truncated)
}

func TestReviewStyleSEOPublishedPost(t *testing.T) {
	session := connect(t, &fakePosts{posts: samplePosts()}, nil)

	review := structured[StyleReview](t, callTool(t, session, "review_style_seo", map[string]any{"slug": "programacion-claude"}))

	rules := []string{}
	for _, finding := range review.Findings {
		rules = append(rules, finding.Rule)
	}
	// samplePosts: título de 23 caracteres, extracto corto y un # Hola en el cuerpo.
	assert.Equal(t, []string{"title-length", "excerpt-length", "heading-h1", "title-keywords-first-paragraph"}, rules)
}

func TestReviewStyleSEOCleanDraftHasEmptyFindings(t *testing.T) {
	session := connect(t, &fakePosts{posts: samplePosts()}, nil)

	result := callTool(t, session, "review_style_seo", map[string]any{
		"title":   "Arquitectura hexagonal en Go, paso a paso",
		"excerpt": "Puertos, adaptadores y dependencias hacia adentro en una API de Go, con ejemplos de este blog.",
		"content": "La arquitectura hexagonal en Go separa el dominio de los adaptadores, paso a paso.",
	})

	review := structured[StyleReview](t, result)
	assert.NotNil(t, review.Findings, "findings is [] rather than null")
	assert.Empty(t, review.Findings)
}

func TestReviewStyleSEOInvalidInput(t *testing.T) {
	session := connect(t, &fakePosts{posts: samplePosts()}, nil)

	cases := map[string]struct {
		args map[string]any
		want string
	}{
		"slug y borrador": {
			args: map[string]any{"slug": "go-hexagonal", "content": "x"},
			want: "invalid input: give either slug or title and content, not both; to review a draft, leave slug out",
		},
		"vacío": {
			args: map[string]any{},
			want: "invalid input: title and content are required without slug",
		},
		"slug que no existe": {
			args: map[string]any{"slug": "no-existe"},
			want: "post not found",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, errorText(t, callTool(t, session, "review_style_seo", tc.args)))
		})
	}
}

func TestReviewStyleSEOHidesLookupFailures(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	session := connect(t, &fakePosts{err: errors.New("mongo is down")}, logger)

	text := errorText(t, callTool(t, session, "review_style_seo", map[string]any{
		"title": "Go hexagonal", "content": "[x](/blog/otro-post)",
	}))

	assert.Equal(t, "internal error", text)
	assert.Contains(t, logs.String(), "mongo is down")
	assert.Contains(t, logs.String(), "review_style_seo")
}

// La herramienta acepta el mismo puerto que el resto del servidor: Posts
// cumple service.PublishedPostReader.
var _ service.PublishedPostReader = Posts(nil)
