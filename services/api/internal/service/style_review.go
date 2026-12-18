package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Revisión determinista de estilo y SEO (ADR-035, punto 5). Las reglas, los
// umbrales y su porqué están en docs/editorial/reglas-estilo-seo.md.

// Umbrales de las reglas.
const (
	// TitleMinRunes y TitleMaxRunes acotan el título: Google corta el
	// <title> de la página cerca de los 60 caracteres.
	TitleMinRunes = 30
	TitleMaxRunes = 60
	// ExcerptMinRunes y ExcerptMaxRunes acotan el extracto, que es la meta
	// description del post. El máximo es el del extracto generado.
	ExcerptMinRunes = 70
	ExcerptMaxRunes = ExcerptLength
	// ParagraphMaxWords es el largo máximo de un párrafo.
	ParagraphMaxWords = 150
	// KeywordMinRunes es el largo mínimo de una palabra clave del título.
	KeywordMinRunes = 2
	// TitleKeywordMinShare es la fracción de palabras clave del título que
	// debe aparecer en el primer párrafo.
	TitleKeywordMinShare = 0.5
	// MaxCheckedInternalSlugs acota las lecturas de la base por revisión.
	MaxCheckedInternalSlugs = 50
	// MaxStyleFindings acota la respuesta: el agente tiene un tope por
	// resultado de herramienta (ADR-035, punto 4).
	MaxStyleFindings = 50
)

// Límites de la entrada de un borrador. Título y extracto son los del
// contrato (docs/api/openapi.yaml); el contenido no tiene límite ahí.
const (
	MaxReviewTitleRunes   = 200
	MaxReviewExcerptRunes = 500
	MaxReviewContentRunes = 100_000
)

// Identificadores de las reglas.
const (
	RuleTitleLength          = "title-length"
	RuleExcerptLength        = "excerpt-length"
	RuleHeadingH1            = "heading-h1"
	RuleHeadingSkip          = "heading-skip"
	RuleImageAlt             = "image-alt"
	RuleInternalLinkBroken   = "internal-link-broken"
	RuleParagraphLength      = "paragraph-length"
	RuleTitleKeywordsMissing = "title-keywords-first-paragraph"
)

// FindingSeverity es la gravedad de un hallazgo.
type FindingSeverity string

// Gravedades: error rompe algo (un enlace, la accesibilidad o el esquema de
// la página), warning conviene corregirlo e info es una sugerencia.
const (
	SeverityError   FindingSeverity = "error"
	SeverityWarning FindingSeverity = "warning"
	SeverityInfo    FindingSeverity = "info"
)

// Campos del texto revisado donde está un hallazgo.
const (
	FieldTitle   = "title"
	FieldExcerpt = "excerpt"
	FieldContent = "content"
)

// blogHosts son los hosts del sitio: un enlace absoluto a ellos es interno.
var blogHosts = map[string]bool{"huitzi.xyz": true, "www.huitzi.xyz": true}

// StyleDraft es el texto que se revisa: un borrador o un post publicado.
type StyleDraft struct {
	Title   string
	Excerpt string
	Content string
}

// StyleFinding es un hallazgo de la revisión. Line es la línea del
// contenido, desde 1; es 0 en el título, el extracto o si no aplica.
type StyleFinding struct {
	Rule     string
	Severity FindingSeverity
	Message  string
	Field    string
	Line     int
}

// StyleReview es el resultado de una revisión. Truncated indica que había
// más de MaxStyleFindings hallazgos y se devolvieron los primeros.
type StyleReview struct {
	Findings  []StyleFinding
	Truncated bool
}

// StyleReviewRequest pide revisar un post publicado (Slug) o un borrador
// (Draft), nunca los dos.
type StyleReviewRequest struct {
	Slug  string
	Draft StyleDraft
}

// PublishedPostReader es lo que la revisión necesita de la base: saber si un
// slug es de un post publicado. service.PostService lo cumple.
type PublishedPostReader interface {
	// GetPublished devuelve domain.ErrNotFound si el post no existe o no
	// está publicado.
	GetPublished(ctx context.Context, slug string) (*domain.Post, error)
}

// ReviewStyleSEO revisa el estilo y el SEO de un post publicado o de un
// borrador. Es determinista: sin modelos ni red. Solo lee la base para
// comprobar los enlaces a slugs propios.
func ReviewStyleSEO(ctx context.Context, request StyleReviewRequest, posts PublishedPostReader) (StyleReview, error) {
	draft, err := styleDraftFor(ctx, request, posts)
	if err != nil {
		return StyleReview{}, err
	}

	doc := parseStyleDocument(draft.Content)

	findings := checkStyleSEO(draft.Title, draft.Excerpt, doc)

	broken, err := brokenInternalLinks(ctx, doc.links, posts)
	if err != nil {
		return StyleReview{}, err
	}
	findings = append(findings, broken...)

	sortFindings(findings)

	review := StyleReview{Findings: findings}
	if len(review.Findings) > MaxStyleFindings {
		review.Findings = review.Findings[:MaxStyleFindings]
		review.Truncated = true
	}

	return review, nil
}

func styleDraftFor(ctx context.Context, request StyleReviewRequest, posts PublishedPostReader) (StyleDraft, error) {
	draft := request.Draft
	hasDraft := draft.Title != "" || draft.Excerpt != "" || draft.Content != ""

	switch {
	case request.Slug != "" && hasDraft:
		return StyleDraft{}, fmt.Errorf("review style: %w: give either slug or title and content, not both; to review a draft, leave slug out", domain.ErrInvalidInput)
	case request.Slug != "":
		post, err := posts.GetPublished(ctx, request.Slug)
		if err != nil {
			return StyleDraft{}, fmt.Errorf("review style: %w", err)
		}

		return StyleDraft{Title: post.Title, Excerpt: post.Excerpt, Content: post.Content}, nil
	}

	if strings.TrimSpace(draft.Title) == "" || strings.TrimSpace(draft.Content) == "" {
		return StyleDraft{}, fmt.Errorf("review style: %w: title and content are required without slug", domain.ErrInvalidInput)
	}
	if utf8.RuneCountInString(draft.Title) > MaxReviewTitleRunes {
		return StyleDraft{}, fmt.Errorf("review style: %w: title must have at most %d characters", domain.ErrInvalidInput, MaxReviewTitleRunes)
	}
	if utf8.RuneCountInString(draft.Excerpt) > MaxReviewExcerptRunes {
		return StyleDraft{}, fmt.Errorf("review style: %w: excerpt must have at most %d characters", domain.ErrInvalidInput, MaxReviewExcerptRunes)
	}
	if utf8.RuneCountInString(draft.Content) > MaxReviewContentRunes {
		return StyleDraft{}, fmt.Errorf("review style: %w: content must have at most %d characters", domain.ErrInvalidInput, MaxReviewContentRunes)
	}

	return draft, nil
}

// checkStyleSEO aplica las reglas que no necesitan la base. Es una función
// pura: el mismo texto da siempre los mismos hallazgos.
func checkStyleSEO(title, excerpt string, doc styleDocument) []StyleFinding {
	var findings []StyleFinding
	findings = append(findings, checkTitleLength(title)...)
	findings = append(findings, checkExcerptLength(excerpt)...)
	findings = append(findings, checkHeadings(doc.headings)...)
	findings = append(findings, checkImageAlt(doc.images)...)
	findings = append(findings, checkParagraphLength(doc.blocks)...)
	findings = append(findings, checkTitleKeywords(title, doc.blocks)...)

	return findings
}

func checkTitleLength(title string) []StyleFinding {
	length := utf8.RuneCountInString(strings.TrimSpace(title))

	switch {
	case length < TitleMinRunes:
		return []StyleFinding{{
			Rule: RuleTitleLength, Severity: SeverityWarning, Field: FieldTitle,
			Message: fmt.Sprintf("Title has %d characters; aim for %d to %d so it describes the post in search results.", length, TitleMinRunes, TitleMaxRunes),
		}}
	case length > TitleMaxRunes:
		return []StyleFinding{{
			Rule: RuleTitleLength, Severity: SeverityWarning, Field: FieldTitle,
			Message: fmt.Sprintf("Title has %d characters; search results cut it after about %d.", length, TitleMaxRunes),
		}}
	default:
		return nil
	}
}

func checkExcerptLength(excerpt string) []StyleFinding {
	length := utf8.RuneCountInString(strings.TrimSpace(excerpt))

	switch {
	case length == 0:
		return []StyleFinding{{
			Rule: RuleExcerptLength, Severity: SeverityInfo, Field: FieldExcerpt,
			Message: fmt.Sprintf("Excerpt is empty; it will be generated from the first %d characters of the content. Write one to control the search snippet.", ExcerptLength),
		}}
	case length < ExcerptMinRunes:
		return []StyleFinding{{
			Rule: RuleExcerptLength, Severity: SeverityWarning, Field: FieldExcerpt,
			Message: fmt.Sprintf("Excerpt has %d characters; aim for %d to %d, it is the meta description.", length, ExcerptMinRunes, ExcerptMaxRunes),
		}}
	case length > ExcerptMaxRunes:
		return []StyleFinding{{
			Rule: RuleExcerptLength, Severity: SeverityWarning, Field: FieldExcerpt,
			Message: fmt.Sprintf("Excerpt has %d characters; search results cut the meta description after about %d.", length, ExcerptMaxRunes),
		}}
	default:
		return nil
	}
}

// checkHeadings revisa la jerarquía. La web pinta el título del post como el
// único H1, así que el contenido empieza en H2 y no salta niveles.
func checkHeadings(headings []styleHeading) []StyleFinding {
	var findings []StyleFinding
	previous := 1 // el título del post.

	for _, heading := range headings {
		if heading.level == 1 {
			findings = append(findings, StyleFinding{
				Rule: RuleHeadingH1, Severity: SeverityError, Field: FieldContent, Line: heading.line,
				Message: fmt.Sprintf("Heading %q is an H1; the post title is already the page H1, use ## instead.", heading.text),
			})
		} else if heading.level > previous+1 {
			findings = append(findings, StyleFinding{
				Rule: RuleHeadingSkip, Severity: SeverityWarning, Field: FieldContent, Line: heading.line,
				Message: fmt.Sprintf("Heading %q is an H%d after an H%d; it skips a level.", heading.text, heading.level, previous),
			})
		}
		previous = heading.level
	}

	return findings
}

func checkImageAlt(images []styleImage) []StyleFinding {
	var findings []StyleFinding
	for _, image := range images {
		if strings.TrimSpace(image.alt) == "" {
			findings = append(findings, StyleFinding{
				Rule: RuleImageAlt, Severity: SeverityError, Field: FieldContent, Line: image.line,
				Message: "Image has no alt text; describe what it shows for screen readers and search engines.",
			})
		}
	}

	return findings
}

func checkParagraphLength(blocks []styleBlock) []StyleFinding {
	var findings []StyleFinding
	for _, block := range blocks {
		if block.kind != blockParagraph {
			continue
		}
		words := len(strings.Fields(plainText(block.text())))
		if words > ParagraphMaxWords {
			findings = append(findings, StyleFinding{
				Rule: RuleParagraphLength, Severity: SeverityWarning, Field: FieldContent, Line: block.line,
				Message: fmt.Sprintf("Paragraph has %d words; split paragraphs longer than %d.", words, ParagraphMaxWords),
			})
		}
	}

	return findings
}

// checkTitleKeywords comprueba que el primer párrafo de texto repita las
// palabras clave del título.
func checkTitleKeywords(title string, blocks []styleBlock) []StyleFinding {
	keywords := keywordsOf(title)
	if len(keywords) == 0 {
		return nil
	}

	first, ok := firstParagraph(blocks)
	if !ok {
		return []StyleFinding{{
			Rule: RuleTitleKeywordsMissing, Severity: SeverityWarning, Field: FieldContent,
			Message: "Content has no text paragraph to introduce the title keywords.",
		}}
	}

	present := map[string]bool{}
	for _, token := range keywordsOf(plainText(first.text())) {
		present[keywordStem(token)] = true
	}

	var missing []string
	for _, keyword := range keywords {
		if !present[keywordStem(keyword)] {
			missing = append(missing, keyword)
		}
	}

	needed := int(math.Ceil(float64(len(keywords)) * TitleKeywordMinShare))
	if len(keywords)-len(missing) >= needed {
		return nil
	}

	return []StyleFinding{{
		Rule: RuleTitleKeywordsMissing, Severity: SeverityWarning, Field: FieldContent, Line: first.line,
		Message: fmt.Sprintf("First paragraph has %d of %d title keywords; missing: %s.", len(keywords)-len(missing), len(keywords), strings.Join(missing, ", ")),
	}}
}

// firstParagraph es el primer bloque de párrafo con texto (una imagen sola no
// cuenta).
func firstParagraph(blocks []styleBlock) (styleBlock, bool) {
	for _, block := range blocks {
		if block.kind == blockParagraph && len(keywordsOf(plainText(block.text()))) > 0 {
			return block, true
		}
	}

	return styleBlock{}, false
}

// keywordStopwords son palabras sin significado propio, en español y en
// inglés: no cuentan como palabras clave. Ya vienen sin acentos.
var keywordStopwords = map[string]bool{
	"a": true, "al": true, "como": true, "con": true, "cual": true, "cuando": true, "de": true, "del": true,
	"donde": true, "e": true, "el": true, "ella": true, "en": true, "entre": true, "era": true, "es": true,
	"esa": true, "ese": true, "eso": true, "esta": true, "este": true, "esto": true, "estas": true, "estos": true,
	"la": true, "las": true, "le": true, "les": true, "lo": true, "los": true, "mas": true, "mi": true, "mis": true,
	"muy": true, "ni": true, "no": true, "o": true, "para": true, "pero": true, "por": true, "que": true,
	"se": true, "si": true, "sin": true, "sobre": true, "son": true, "su": true, "sus": true, "tu": true,
	"tus": true, "u": true, "un": true, "una": true, "unas": true, "uno": true, "unos": true, "y": true, "ya": true,
	"an": true, "and": true, "for": true, "how": true, "in": true, "is": true, "of": true, "on": true,
	"or": true, "the": true, "to": true, "what": true, "why": true, "with": true,
}

// keywordsOf divide un texto en palabras clave: minúsculas y sin acentos,
// cortado en todo lo que no sea letra ni número, sin stopwords ni palabras
// de menos de KeywordMinRunes caracteres, sin repetir y en orden.
func keywordsOf(text string) []string {
	folded := strings.ToLower(removeMarks(text))
	tokens := strings.FieldsFunc(folded, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })

	seen := map[string]bool{}
	var keywords []string
	for _, token := range tokens {
		if utf8.RuneCountInString(token) < KeywordMinRunes || keywordStopwords[token] || seen[token] {
			continue
		}
		seen[token] = true
		keywords = append(keywords, token)
	}

	return keywords
}

// keywordStem iguala singular y plural sin un stemmer: quita una «es» o una
// «s» final a las palabras largas («agentes» y «agente» quedan en «agent»).
func keywordStem(word string) string {
	length := utf8.RuneCountInString(word)
	switch {
	case length > 4 && strings.HasSuffix(word, "es"):
		word = strings.TrimSuffix(word, "es")
	case length > 3 && strings.HasSuffix(word, "s"):
		word = strings.TrimSuffix(word, "s")
	}

	return strings.TrimSuffix(word, "e")
}

// brokenInternalLinks comprueba los enlaces a /blog/<slug>: el slug tiene
// que ser de un post publicado. Lee la base una vez por slug distinto, como
// mucho MaxCheckedInternalSlugs veces.
func brokenInternalLinks(ctx context.Context, links []styleLink, posts PublishedPostReader) ([]StyleFinding, error) {
	exists := map[string]bool{}
	var findings []StyleFinding
	unchecked, firstUnchecked := 0, 0

	for _, link := range links {
		slug, ok := internalSlug(link.url)
		if !ok {
			continue
		}

		found, checked := exists[slug]
		if !checked {
			if len(exists) >= MaxCheckedInternalSlugs {
				if unchecked == 0 {
					firstUnchecked = link.line
				}
				unchecked++

				continue
			}

			var err error
			found, err = isPublishedSlug(ctx, slug, posts)
			if err != nil {
				return nil, err
			}
			exists[slug] = found
		}

		if !found {
			findings = append(findings, StyleFinding{
				Rule: RuleInternalLinkBroken, Severity: SeverityError, Field: FieldContent, Line: link.line,
				Message: fmt.Sprintf("Link to /blog/%s points to no published post.", slug),
			})
		}
	}

	if unchecked > 0 {
		findings = append(findings, StyleFinding{
			Rule: RuleInternalLinkBroken, Severity: SeverityInfo, Field: FieldContent, Line: firstUnchecked,
			Message: fmt.Sprintf("%d links to other posts were not checked; only the first %d distinct slugs are.", unchecked, MaxCheckedInternalSlugs),
		})
	}

	return findings, nil
}

func isPublishedSlug(ctx context.Context, slug string, posts PublishedPostReader) (bool, error) {
	if len(slug) > MaxSlugLength || !slugPattern.MatchString(slug) {
		return false, nil
	}

	_, err := posts.GetPublished(ctx, slug)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, domain.ErrNotFound):
		return false, nil
	default:
		return false, fmt.Errorf("check internal link %q: %w", slug, err)
	}
}

// internalSlug devuelve el slug de un enlace a un post del blog: /blog/<slug>
// relativo al sitio o con el host del sitio. /blog y /blog/page/N son
// listados, no posts.
func internalSlug(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	if parsed.Host != "" && !blogHosts[strings.ToLower(parsed.Hostname())] {
		return "", false
	}
	if parsed.Host == "" && (parsed.Scheme != "" || !strings.HasPrefix(parsed.Path, "/")) {
		return "", false
	}

	rest, ok := strings.CutPrefix(strings.TrimSuffix(parsed.Path, "/"), "/blog/")
	if !ok || rest == "" || strings.Contains(rest, "/") || rest == "page" {
		return "", false
	}

	return rest, true
}

// sortFindings ordena por campo (título, extracto, contenido) y línea, y deja
// en su orden los que empatan.
func sortFindings(findings []StyleFinding) {
	order := map[string]int{FieldTitle: 0, FieldExcerpt: 1, FieldContent: 2}
	slices.SortStableFunc(findings, func(a, b StyleFinding) int {
		return cmp.Or(cmp.Compare(order[a.Field], order[b.Field]), cmp.Compare(a.Line, b.Line))
	})
}
