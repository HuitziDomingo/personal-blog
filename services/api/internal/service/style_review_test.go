package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// fakeStylePosts es el doble de PublishedPostReader (ADR-015): los posts
// publicados por slug, las lecturas hechas y un error forzado opcional.
type fakeStylePosts struct {
	posts map[string]*domain.Post
	reads []string
	err   error
}

func (f *fakeStylePosts) GetPublished(_ context.Context, slug string) (*domain.Post, error) {
	f.reads = append(f.reads, slug)
	if f.err != nil {
		return nil, f.err
	}
	if post, ok := f.posts[slug]; ok {
		return post, nil
	}

	return nil, fmt.Errorf("get published post: %w", domain.ErrNotFound)
}

func newFakePublishedPosts() *fakeStylePosts {
	return &fakeStylePosts{posts: map[string]*domain.Post{
		"go-hexagonal": {Slug: "go-hexagonal", Title: "Go hexagonal", Content: "Puertos.", Status: domain.PostStatusPublished},
	}}
}

const (
	cleanTitle   = "Orquestación de agentes de IA con Go"
	cleanExcerpt = "Cómo diseñé un orquestador de agentes en Go con tool calling, límites de pasos y revisión humana."
	cleanContent = "La orquestación de agentes de IA en Go empieza por un ciclo pequeño.\n\n" +
		"## Contexto\n\nTexto con [un post](/blog/go-hexagonal).\n\n" +
		"![Diagrama del ciclo](/img/ciclo.png)\n\n### Detalle\n\nMás texto."
)

func cleanDraft() StyleDraft {
	return StyleDraft{Title: cleanTitle, Excerpt: cleanExcerpt, Content: cleanContent}
}

func reviewDraft(t *testing.T, draft StyleDraft) []StyleFinding {
	t.Helper()

	review, err := ReviewStyleSEO(t.Context(), StyleReviewRequest{Draft: draft}, newFakePublishedPosts())
	require.NoError(t, err)

	return review.Findings
}

func findingsOf(findings []StyleFinding, rule string) []StyleFinding {
	var out []StyleFinding
	for _, finding := range findings {
		if finding.Rule == rule {
			out = append(out, finding)
		}
	}

	return out
}

func words(n int) string {
	return strings.TrimSpace(strings.Repeat("palabra ", n))
}

func TestReviewCleanDraftHasNoFindings(t *testing.T) {
	assert.Empty(t, reviewDraft(t, cleanDraft()))
}

func TestRuleTitleLength(t *testing.T) {
	for name, title := range map[string]string{
		"corto": "Agentes en Go",
		"largo": "Orquestación de agentes de IA con Go: ciclo, límites, trazas y revisión humana",
	} {
		t.Run(name, func(t *testing.T) {
			draft := cleanDraft()
			draft.Title = title

			found := findingsOf(reviewDraft(t, draft), RuleTitleLength)

			require.Len(t, found, 1)
			assert.Equal(t, SeverityWarning, found[0].Severity)
			assert.Equal(t, FieldTitle, found[0].Field)
		})
	}

	t.Run("en el rango", func(t *testing.T) {
		draft := cleanDraft()
		draft.Title = strings.Repeat("a", TitleMaxRunes-1) + "á" // cuenta caracteres, no bytes.

		assert.Empty(t, findingsOf(reviewDraft(t, draft), RuleTitleLength))
	})
}

func TestRuleExcerptLength(t *testing.T) {
	cases := map[string]struct {
		excerpt  string
		severity FindingSeverity
	}{
		"vacío": {excerpt: "", severity: SeverityInfo},
		"corto": {excerpt: "Agentes en Go.", severity: SeverityWarning},
		"largo": {excerpt: strings.Repeat("x", ExcerptMaxRunes+1), severity: SeverityWarning},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			draft := cleanDraft()
			draft.Excerpt = tc.excerpt

			found := findingsOf(reviewDraft(t, draft), RuleExcerptLength)

			require.Len(t, found, 1)
			assert.Equal(t, tc.severity, found[0].Severity)
			assert.Equal(t, FieldExcerpt, found[0].Field)
		})
	}

	t.Run("en el rango", func(t *testing.T) {
		assert.Empty(t, findingsOf(reviewDraft(t, cleanDraft()), RuleExcerptLength))
	})
}

func TestRuleHeadingH1(t *testing.T) {
	draft := cleanDraft()
	draft.Content = cleanContent + "\n\n# Otro título\n\nTexto.\n\nSetext\n======\n\n```md\n# En código\n```"

	found := findingsOf(reviewDraft(t, draft), RuleHeadingH1)

	require.Len(t, found, 2)
	assert.Equal(t, SeverityError, found[0].Severity)
	assert.Equal(t, 13, found[0].Line)
	assert.Contains(t, found[0].Message, `"Otro título"`)
	assert.Equal(t, 17, found[1].Line)

	t.Run("sin H1", func(t *testing.T) {
		assert.Empty(t, findingsOf(reviewDraft(t, cleanDraft()), RuleHeadingH1))
	})
}

func TestRuleHeadingSkip(t *testing.T) {
	draft := cleanDraft()
	draft.Content = "La orquestación de agentes de IA en Go.\n\n### Empieza en H3\n\nTexto.\n\n## Bien\n\n#### Salta a H4 ####\n\nTexto."

	found := findingsOf(reviewDraft(t, draft), RuleHeadingSkip)

	require.Len(t, found, 2)
	assert.Equal(t, 3, found[0].Line)
	assert.Contains(t, found[0].Message, "H3 after an H1")
	assert.Equal(t, 9, found[1].Line)
	assert.Contains(t, found[1].Message, `"Salta a H4"`)

	t.Run("sin saltos", func(t *testing.T) {
		draft := cleanDraft()
		draft.Content = cleanContent + "\n\n#### Nivel 4\n\n## Vuelve a H2\n\nSubtítulo setext\n---"

		assert.Empty(t, findingsOf(reviewDraft(t, draft), RuleHeadingSkip))
	})
}

func TestRuleImageAlt(t *testing.T) {
	draft := cleanDraft()
	draft.Content = cleanContent + "\n\n![](/img/a.png)\n\n![  ][ref]\n\n<img src=\"/img/b.png\">\n\n" +
		"[![](/img/badge.svg)](https://example.com)\n\n`![](no-es-imagen.png)`\n\n    ![](sangrado.png)\n\n```\n![](cercado.png)\n```"

	found := findingsOf(reviewDraft(t, draft), RuleImageAlt)

	lines := []int{}
	for _, finding := range found {
		lines = append(lines, finding.Line)
		assert.Equal(t, SeverityError, finding.Severity)
	}
	assert.Equal(t, []int{13, 15, 17, 19}, lines)

	t.Run("con alt", func(t *testing.T) {
		draft := cleanDraft()
		draft.Content = cleanContent + "\n\n<img src=\"/img/b.png\" alt=\"Un gato\">\n\n![Logo][ref]"

		assert.Empty(t, findingsOf(reviewDraft(t, draft), RuleImageAlt))
	})
}

func TestRuleInternalLinkBroken(t *testing.T) {
	posts := newFakePublishedPosts()
	draft := cleanDraft()
	draft.Content = cleanContent + "\n\n" +
		"[roto](/blog/no-existe) y [otra vez](https://huitzi.xyz/blog/no-existe/#parte)\n\n" +
		"[inválido](/blog/No_Valido) <a href=\"https://www.huitzi.xyz/blog/borrado\">html</a>\n\n" +
		"[ref]: /blog/tambien-roto\n\n" +
		"[listado](/blog) [página](/blog/page/2) [externo](https://example.com/blog/x) [relativo](blog/x) [cv](/cv)\n\n" +
		"`[código](/blog/en-codigo)`"

	review, err := ReviewStyleSEO(t.Context(), StyleReviewRequest{Draft: draft}, posts)
	require.NoError(t, err)

	found := findingsOf(review.Findings, RuleInternalLinkBroken)
	messages := []string{}
	for _, finding := range found {
		assert.Equal(t, SeverityError, finding.Severity)
		messages = append(messages, fmt.Sprintf("%d %s", finding.Line, finding.Message))
	}
	assert.Equal(t, []string{
		"13 Link to /blog/no-existe points to no published post.",
		"13 Link to /blog/no-existe points to no published post.",
		"15 Link to /blog/No_Valido points to no published post.",
		"15 Link to /blog/borrado points to no published post.",
		"17 Link to /blog/tambien-roto points to no published post.",
	}, messages)
	// Una lectura por slug distinto y ninguna para un slug inválido.
	assert.Equal(t, []string{"go-hexagonal", "no-existe", "borrado", "tambien-roto"}, posts.reads)

	t.Run("enlace a un post publicado", func(t *testing.T) {
		assert.Empty(t, findingsOf(reviewDraft(t, cleanDraft()), RuleInternalLinkBroken))
	})
}

func TestRuleInternalLinkBrokenCapsLookups(t *testing.T) {
	posts := newFakePublishedPosts()
	var links strings.Builder
	for i := range MaxCheckedInternalSlugs + 2 {
		fmt.Fprintf(&links, "[p](/blog/post-%d)\n", i)
	}
	draft := cleanDraft()
	draft.Content = cleanContent + "\n\n" + links.String()

	review, err := ReviewStyleSEO(t.Context(), StyleReviewRequest{Draft: draft}, posts)
	require.NoError(t, err)

	assert.Len(t, posts.reads, MaxCheckedInternalSlugs)
	var info []StyleFinding
	for _, finding := range findingsOf(review.Findings, RuleInternalLinkBroken) {
		if finding.Severity == SeverityInfo {
			info = append(info, finding)
		}
	}
	// cleanContent ya enlaza a go-hexagonal: quedan 49 slots para post-N.
	require.Len(t, info, 1)
	assert.Equal(t, "3 links to other posts were not checked; only the first 50 distinct slugs are.", info[0].Message)
	assert.Equal(t, 13+MaxCheckedInternalSlugs-1, info[0].Line)
}

func TestRuleInternalLinkLookupFailure(t *testing.T) {
	posts := newFakePublishedPosts()
	posts.err = errors.New("connection reset")

	_, err := ReviewStyleSEO(t.Context(), StyleReviewRequest{Draft: cleanDraft()}, posts)

	require.Error(t, err)
	assert.NotErrorIs(t, err, domain.ErrNotFound)
	assert.Contains(t, err.Error(), "connection reset")
}

func TestRuleParagraphLength(t *testing.T) {
	draft := cleanDraft()
	draft.Content = cleanContent + "\n\n" + words(ParagraphMaxWords+1) + "\n\n- " + words(ParagraphMaxWords+10) +
		"\n\n```\n" + words(ParagraphMaxWords+10) + "\n```"

	found := findingsOf(reviewDraft(t, draft), RuleParagraphLength)

	require.Len(t, found, 1)
	assert.Equal(t, 13, found[0].Line)
	assert.Contains(t, found[0].Message, fmt.Sprintf("%d words", ParagraphMaxWords+1))

	t.Run("en el límite", func(t *testing.T) {
		draft := cleanDraft()
		// Las URLs de los enlaces no cuentan como palabras.
		draft.Content = cleanContent + "\n\n" + words(ParagraphMaxWords-1) + " [enlace](https://example.com/una/url/larga)"

		assert.Empty(t, findingsOf(reviewDraft(t, draft), RuleParagraphLength))
	})
}

func TestRuleTitleKeywordsInFirstParagraph(t *testing.T) {
	draft := cleanDraft()
	draft.Content = "![Portada](/img/p.png)\n\nUn texto que habla de otra cosa con Go.\n\n## Más\n\nOrquestación de agentes de IA."

	found := findingsOf(reviewDraft(t, draft), RuleTitleKeywordsMissing)

	require.Len(t, found, 1)
	assert.Equal(t, SeverityWarning, found[0].Severity)
	assert.Equal(t, 3, found[0].Line)
	assert.Equal(t, "First paragraph has 1 of 4 title keywords; missing: orquestacion, agentes, ia.", found[0].Message)

	t.Run("sin párrafo de texto", func(t *testing.T) {
		draft := cleanDraft()
		draft.Content = "## Solo un encabezado\n\n- una lista"

		found := findingsOf(reviewDraft(t, draft), RuleTitleKeywordsMissing)

		require.Len(t, found, 1)
		assert.Contains(t, found[0].Message, "no text paragraph")
	})

	t.Run("sin acentos, mayúsculas ni plural", func(t *testing.T) {
		draft := cleanDraft()
		draft.Content = "ORQUESTACION de un AGENTE con go."

		assert.Empty(t, findingsOf(reviewDraft(t, draft), RuleTitleKeywordsMissing))
	})
}

func TestKeywordsDropStopwordsAndFoldAccents(t *testing.T) {
	assert.Equal(t, []string{"orquestacion", "agentes", "ia", "go"}, keywordsOf("Orquestación de los agentes de IA, con Go y la IA"))
	assert.Equal(t, keywordStem("agentes"), keywordStem("agente"))
	assert.Equal(t, keywordStem("redes"), keywordStem("red"))
}

func TestReviewPublishedPostBySlug(t *testing.T) {
	posts := newFakePublishedPosts()

	review, err := ReviewStyleSEO(t.Context(), StyleReviewRequest{Slug: "go-hexagonal"}, posts)

	require.NoError(t, err)
	rules := []string{}
	for _, finding := range review.Findings {
		rules = append(rules, finding.Rule)
	}
	assert.Equal(t, []string{RuleTitleLength, RuleExcerptLength, RuleTitleKeywordsMissing}, rules)
}

func TestReviewInputErrors(t *testing.T) {
	cases := map[string]StyleReviewRequest{
		"slug y borrador":   {Slug: "go-hexagonal", Draft: StyleDraft{Title: "x"}},
		"sin título":        {Draft: StyleDraft{Content: "x"}},
		"sin contenido":     {Draft: StyleDraft{Title: "x", Content: "  "}},
		"título largo":      {Draft: StyleDraft{Title: strings.Repeat("x", MaxReviewTitleRunes+1), Content: "x"}},
		"extracto largo":    {Draft: StyleDraft{Title: "x", Excerpt: strings.Repeat("x", MaxReviewExcerptRunes+1), Content: "x"}},
		"contenido enorme":  {Draft: StyleDraft{Title: "x", Content: strings.Repeat("x", MaxReviewContentRunes+1)}},
		"ni slug ni título": {},
	}
	for name, request := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ReviewStyleSEO(t.Context(), request, newFakePublishedPosts())

			assert.ErrorIs(t, err, domain.ErrInvalidInput)
		})
	}

	t.Run("slug que no existe", func(t *testing.T) {
		_, err := ReviewStyleSEO(t.Context(), StyleReviewRequest{Slug: "no-existe"}, newFakePublishedPosts())

		assert.ErrorIs(t, err, domain.ErrNotFound)
	})
}

func TestReviewTruncatesFindings(t *testing.T) {
	draft := cleanDraft()
	draft.Content = cleanContent + strings.Repeat("\n\n![](/img/x.png)", MaxStyleFindings+5)

	review, err := ReviewStyleSEO(t.Context(), StyleReviewRequest{Draft: draft}, newFakePublishedPosts())

	require.NoError(t, err)
	assert.Len(t, review.Findings, MaxStyleFindings)
	assert.True(t, review.Truncated)
}

func TestReviewOrdersFindingsByFieldAndLine(t *testing.T) {
	draft := StyleDraft{Title: "Corto", Excerpt: "Corto", Content: "# Uno\n\n![](/img/a.png)\n\n[x](/blog/no-existe)"}

	findings := reviewDraft(t, draft)

	got := []string{}
	for _, finding := range findings {
		got = append(got, fmt.Sprintf("%s:%d:%s", finding.Field, finding.Line, finding.Rule))
	}
	assert.Equal(t, []string{
		"title:0:title-length",
		"excerpt:0:excerpt-length",
		"content:0:title-keywords-first-paragraph",
		"content:1:heading-h1",
		"content:3:image-alt",
		"content:5:internal-link-broken",
	}, got)
}
