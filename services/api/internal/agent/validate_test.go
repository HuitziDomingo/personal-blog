package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

func TestValidateArgs(t *testing.T) {
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []any{"slug"},
		"properties": map[string]any{
			"slug":  map[string]any{"type": "string", "maxLength": 5.0},
			"limit": map[string]any{"type": "integer", "minimum": 1.0, "maximum": 20.0},
			"tags":  map[string]any{"type": "array", "maxItems": 2.0, "items": map[string]any{"type": "string"}},
			"mode":  map[string]any{"type": []any{"null", "string"}, "enum": []any{"a", "b", nil}},
		},
	}

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"válidos", map[string]any{"slug": "abc", "limit": 3.0, "tags": []any{"x"}, "mode": "a"}, ""},
		{"null permitido", map[string]any{"slug": "abc", "mode": nil}, ""},
		{"sin args", nil, "arguments.slug: missing required property"},
		{"largo", map[string]any{"slug": "abcdef"}, "arguments.slug: string is longer than 5 characters"},
		{"mínimo", map[string]any{"slug": "a", "limit": 0.0}, "arguments.limit: must be at least 1"},
		{"máximo", map[string]any{"slug": "a", "limit": 21.0}, "arguments.limit: must be at most 20"},
		{"items", map[string]any{"slug": "a", "tags": []any{"x", 1.0}}, "arguments.tags[1]: must be of type [string]"},
		{"demasiados items", map[string]any{"slug": "a", "tags": []any{"x", "y", "z"}}, "arguments.tags: more than 2 items"},
		{"enum", map[string]any{"slug": "a", "mode": "c"}, "arguments.mode: value is not one of the allowed values"},
		{"enum con objeto", map[string]any{"slug": "a", "mode": map[string]any{"x": 1.0}}, "arguments.mode: must be of type [null string]"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateArgs(schema, tt.args)
			if tt.want == "" {
				require.NoError(t, err)

				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.want, err.Error())
		})
	}
}

func TestToolsWithUnsupportedSchemasAreNotOffered(t *testing.T) {
	published := []Tool{
		{Name: "get_post", ReadOnly: true, InputSchema: map[string]any{"type": "object", "properties": map[string]any{"slug": map[string]any{"type": "string"}}}},
		{Name: "find_related_posts", ReadOnly: true, InputSchema: map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"pattern": "^a"}}}},
		{Name: "review_style_seo", ReadOnly: true, InputSchema: map[string]any{"type": "object", "oneOf": []any{}}},
	}

	c := newCatalog(DefaultAllowedTools, published)

	assert.Equal(t, []string{"get_post"}, c.names())
	assert.Contains(t, c.excluded["find_related_posts"], `unsupported schema keyword "pattern"`)
	assert.Contains(t, c.excluded["review_style_seo"], `unsupported schema keyword "oneOf"`)
	assert.Equal(t, "not published by the server", c.excluded["propose_cover_idea"])

	v := newCallValidator(c)
	assert.Contains(t, v.validate("find_related_posts", map[string]any{"q": "a"}), "cannot be used")
	assert.Contains(t, v.validate("propose_cover_idea", map[string]any{"slug": "a"}), "not available")
}

func TestRepeatedCallKeyIgnoresKeyOrder(t *testing.T) {
	c := newCatalog([]string{"get_post"}, []Tool{{Name: "get_post", ReadOnly: true, InputSchema: map[string]any{"type": "object"}}})
	v := newCallValidator(c)

	assert.Empty(t, v.validate("get_post", map[string]any{"a": 1.0, "b": 2.0}))
	assert.Contains(t, v.validate("get_post", map[string]any{"b": 2.0, "a": 1.0}), "already made")
}

func TestValidateProposal(t *testing.T) {
	slugs := map[string]bool{"mcp-en-go": true, "agentes-con-mcp": true}
	p := proposal{Suggestions: []proposedSuggestion{
		{Kind: "internal_link", Reason: "ok", Slug: "mcp-en-go", AnchorText: "protocolo MCP"},
		{Kind: "internal_link", Reason: "a sí mismo", Slug: "agentes-con-mcp", AnchorText: "protocolo MCP"},
		{Kind: "internal_link", Reason: "ancla inventada", Slug: "mcp-en-go", AnchorText: "texto que no está"},
		{Kind: "style_seo", Reason: "título", Before: "Agentes con MCP", After: "Agentes de IA con MCP"},
		{Kind: "style_seo", Reason: "igual", Before: "Agentes", After: "Agentes"},
		{Kind: "style_seo", Reason: "inventado", Before: "no existe", After: "x"},
		{Kind: "cover_idea", Reason: "portada", Subject: "a robot", Alt: ""},
		{Kind: "publish", Reason: "fuera de la lista"},
		{Kind: "style_seo", Before: "Agentes", After: "Los agentes"},
	}}

	kept, discarded := validateProposal(p, testDraft, slugs)

	require.Len(t, kept, 2)
	assert.Equal(t, domain.AgentSuggestionInternalLink, kept[0].Kind)
	assert.Equal(t, domain.AgentSuggestionStyleSEO, kept[1].Kind)
	reasons := make([]string, 0, len(discarded))
	for _, d := range discarded {
		reasons = append(reasons, d.Reason)
	}
	assert.Equal(t, []string{
		"a post cannot link to itself",
		"anchorText does not exist in the draft content",
		"after is the same as before",
		"before does not exist in the draft",
		"alt must have 1 to 300 characters",
		"unknown suggestion kind",
		"reason must have 1 to 500 characters",
	}, reasons)
}

func TestValidateProposalCapsTheNumberOfSuggestions(t *testing.T) {
	var p proposal
	for range maxSuggestions + 3 {
		p.Suggestions = append(p.Suggestions, proposedSuggestion{Kind: "cover_idea", Reason: "r", Subject: "s", Alt: "a"})
	}

	kept, discarded := validateProposal(p, testDraft, nil)

	assert.Len(t, kept, maxSuggestions)
	assert.Len(t, discarded, 3)
}

func TestTruncateBytesNeverSplitsARune(t *testing.T) {
	text, truncated := truncateBytes("añb", 2)

	assert.True(t, truncated)
	assert.Equal(t, "a", text)

	text, truncated = truncateBytes("corto", 10)
	assert.False(t, truncated)
	assert.Equal(t, "corto", text)
}

func TestMCPToolsListsAnnotationsAndCloses(t *testing.T) {
	tools := blogTools(t, &fakePosts{})

	list, err := tools.List(t.Context())

	require.NoError(t, err)
	require.NotEmpty(t, list)
	for _, tool := range list {
		assert.True(t, tool.ReadOnly, tool.Name)
		assert.Equal(t, "object", tool.InputSchema["type"], tool.Name)
	}
	require.NoError(t, tools.Close())
}

func TestOnceToolRejectsASecondCallWithOtherArguments(t *testing.T) {
	schema := map[string]any{"type": "object"}
	c := newCatalog([]string{"propose_cover_idea", "get_post"}, []Tool{
		{Name: "propose_cover_idea", ReadOnly: true, InputSchema: schema},
		{Name: "get_post", ReadOnly: true, InputSchema: schema},
	})
	v := newCallValidator(c)

	assert.Empty(t, v.validate("propose_cover_idea", map[string]any{"slug": "a"}))
	assert.Contains(t, v.validate("propose_cover_idea", map[string]any{"slug": "b"}), "only once per run")
	assert.Contains(t, v.validate("propose_cover_idea", map[string]any{"slug": "a"}), "already made", "la idéntica conserva su motivo")

	assert.Empty(t, v.validate("get_post", map[string]any{"slug": "a"}))
	assert.Empty(t, v.validate("get_post", map[string]any{"slug": "b"}), "el resto no tiene ese límite")
}

func TestOnceToolInvalidCallDoesNotUseTheTurn(t *testing.T) {
	c := newCatalog([]string{"propose_cover_idea"}, []Tool{{
		Name: "propose_cover_idea", ReadOnly: true,
		InputSchema: map[string]any{"type": "object", "required": []any{"slug"}, "properties": map[string]any{"slug": map[string]any{"type": "string"}}},
	}})
	v := newCallValidator(c)

	assert.Contains(t, v.validate("propose_cover_idea", map[string]any{}), "invalid arguments")
	assert.Empty(t, v.validate("propose_cover_idea", map[string]any{"slug": "a"}), "una petición inválida no gasta la única llamada")
}
