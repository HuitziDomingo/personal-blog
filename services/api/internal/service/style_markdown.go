package service

import (
	"regexp"
	"strings"
)

// Lectura del Markdown para la revisión de estilo y SEO. Como SplitMarkdown,
// recorre las líneas una vez con el estado del bloque de código abierto, y
// reconoce solo lo que las reglas necesitan: encabezados, bloques de texto,
// imágenes y enlaces. Lo que está dentro de un bloque de código no se revisa.

var (
	// atxHeading es un encabezado # a ######, con hasta 3 espacios de sangría.
	atxHeading = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*))?$`)
	// setextH1 y setextH2 subrayan la línea anterior: === es H1 y --- es H2.
	setextH1 = regexp.MustCompile(`^ {0,3}=+[ \t]*$`)
	setextH2 = regexp.MustCompile(`^ {0,3}-+[ \t]*$`)
	// thematicBreak es ---, *** o ___ (con espacios entre los signos).
	thematicBreak = regexp.MustCompile(`^ {0,3}(?:(?:-[ \t]*){3,}|(?:\*[ \t]*){3,}|(?:_[ \t]*){3,})$`)
	listItem      = regexp.MustCompile(`^ {0,3}(?:[-*+]|\d{1,9}[.)])(?:[ \t]|$)`)
	quoteLine     = regexp.MustCompile(`^ {0,3}>`)
	tableRow      = regexp.MustCompile(`^ {0,3}\|`)
	htmlBlock     = regexp.MustCompile(`^ {0,3}<`)

	// codeSpan es código en línea: su contenido no son imágenes ni enlaces.
	codeSpan = regexp.MustCompile("(`+)[^`]*?(`+)")
	// markdownLink es ![alt](url) o [texto](url); el grupo 1 es «!» en una
	// imagen, el 2 el texto y el 3 la URL.
	markdownLink = regexp.MustCompile(`(!?)\[([^\[\]]*)\]\(\s*<?([^)\s>]*)>?`)
	// markdownRefImage es ![alt][ref] o ![alt]: una imagen sin URL en línea.
	markdownRefImage = regexp.MustCompile(`!\[([^\]]*)\](?:\[[^\]]*\])?`)
	// linkDefinition es [ref]: url, la definición de un enlace por referencia.
	linkDefinition = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:\s*<?([^\s>]+)>?`)
	// autolink es <https://...>.
	autolink = regexp.MustCompile(`<(https?://[^>\s]+)>`)
	// htmlImageTag y htmlAnchorHref son <img ...> y el href de <a ...>.
	htmlImageTag   = regexp.MustCompile(`(?i)<img\b[^>]*>`)
	htmlAltAttr    = regexp.MustCompile(`(?i)\salt\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	htmlAnchorHref = regexp.MustCompile(`(?i)<a\b[^>]*?\shref\s*=\s*["']([^"']+)["']`)
	// inlineMarkup es lo que se quita de un párrafo antes de contar palabras
	// o buscar palabras clave: imágenes, URLs de enlaces y etiquetas HTML.
	inlineImage   = regexp.MustCompile(`!\[[^\]]*\](?:\([^)]*\)|\[[^\]]*\])?`)
	inlineLinkURL = regexp.MustCompile(`\]\([^)]*\)`)
	inlineHTMLTag = regexp.MustCompile(`<[^>]+>`)
)

type blockKind int

const (
	blockParagraph blockKind = iota
	blockList
	blockQuote
	blockTable
	blockHTML
)

// styleHeading es un encabezado del contenido.
type styleHeading struct {
	level int
	text  string
	line  int
}

// styleBlock es un bloque de texto: líneas seguidas sin línea en blanco.
type styleBlock struct {
	kind  blockKind
	lines []string
	line  int
}

func (b styleBlock) text() string { return strings.Join(b.lines, "\n") }

// styleImage es una imagen del contenido; alt es su texto alternativo.
type styleImage struct {
	alt  string
	line int
}

// styleLink es el destino de un enlace del contenido.
type styleLink struct {
	url  string
	line int
}

// styleDocument es lo que las reglas leen del Markdown.
type styleDocument struct {
	headings []styleHeading
	blocks   []styleBlock
	images   []styleImage
	links    []styleLink
}

// parseStyleDocument lee el Markdown de un post. Es una aproximación a
// CommonMark, no un parser completo: las limitaciones están en
// docs/editorial/reglas-estilo-seo.md.
func parseStyleDocument(content string) styleDocument {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")

	var doc styleDocument
	var open *styleBlock
	var fence string      // el delimitador del bloque cercado abierto, o "".
	indentedCode := false // dentro de un bloque de código sangrado.
	lastKind := blockParagraph

	flush := func() {
		if open != nil {
			doc.blocks = append(doc.blocks, *open)
			lastKind = open.kind
			open = nil
		}
	}

	for i, line := range strings.Split(content, "\n") {
		number := i + 1

		if fence != "" {
			if closesFence(line, fence) {
				fence = ""
			}

			continue
		}

		if indentedCode {
			if strings.TrimSpace(line) == "" || isIndentedCode(line) {
				continue
			}
			indentedCode = false
		}

		if opening := openingFence(line); opening != "" {
			flush()
			fence = opening

			continue
		}

		if strings.TrimSpace(line) == "" {
			flush()

			continue
		}

		// Un bloque sangrado tras una línea en blanco es código, salvo que siga
		// a una lista: ahí es la continuación de un elemento.
		if open == nil && isIndentedCode(line) && lastKind != blockList {
			indentedCode = true

			continue
		}

		if open != nil && open.kind == blockParagraph {
			if setextH1.MatchString(line) || setextH2.MatchString(line) {
				level := 2
				if setextH1.MatchString(line) {
					level = 1
				}
				doc.headings = append(doc.headings, styleHeading{level: level, text: strings.TrimSpace(open.text()), line: open.line})
				open = nil

				continue
			}
		}

		if thematicBreak.MatchString(line) {
			flush()

			continue
		}

		if match := atxHeading.FindStringSubmatch(line); match != nil {
			flush()
			doc.headings = append(doc.headings, styleHeading{level: len(match[1]), text: headingText(match[2]), line: number})

			continue
		}

		// Una lista o una cita interrumpen un párrafo sin línea en blanco.
		if open != nil && open.kind == blockParagraph && (listItem.MatchString(line) || quoteLine.MatchString(line)) {
			flush()
		}

		if open == nil {
			open = &styleBlock{kind: classifyBlock(line), line: number}
		}
		open.lines = append(open.lines, line)

		doc.scanInline(line, number)
	}

	flush()

	return doc
}

// isIndentedCode indica si la línea tiene 4 espacios o un tabulador de
// sangría.
func isIndentedCode(line string) bool {
	return strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")
}

// headingText quita los # de cierre opcionales de un encabezado ATX.
func headingText(raw string) string {
	text := strings.TrimSpace(raw)
	trimmed := strings.TrimRight(text, "#")
	if trimmed == "" || strings.HasSuffix(trimmed, " ") || strings.HasSuffix(trimmed, "\t") {
		text = trimmed
	}

	return strings.TrimSpace(text)
}

func classifyBlock(line string) blockKind {
	switch {
	case listItem.MatchString(line):
		return blockList
	case quoteLine.MatchString(line):
		return blockQuote
	case tableRow.MatchString(line):
		return blockTable
	case htmlBlock.MatchString(line):
		return blockHTML
	default:
		return blockParagraph
	}
}

// scanInline anota las imágenes y los enlaces de una línea fuera del código.
func (d *styleDocument) scanInline(line string, number int) {
	line = codeSpan.ReplaceAllString(line, "")

	if match := linkDefinition.FindStringSubmatch(line); match != nil {
		d.links = append(d.links, styleLink{url: match[1], line: number})

		return
	}

	for _, match := range markdownLink.FindAllStringSubmatch(line, -1) {
		if match[1] == "!" {
			d.images = append(d.images, styleImage{alt: match[2], line: number})
		} else {
			d.links = append(d.links, styleLink{url: match[3], line: number})
		}
	}

	// Las imágenes por referencia: las que no tienen URL en línea.
	withoutInline := markdownLink.ReplaceAllString(line, "")
	for _, match := range markdownRefImage.FindAllStringSubmatch(withoutInline, -1) {
		d.images = append(d.images, styleImage{alt: match[1], line: number})
	}

	for _, match := range autolink.FindAllStringSubmatch(line, -1) {
		d.links = append(d.links, styleLink{url: match[1], line: number})
	}

	for _, tag := range htmlImageTag.FindAllString(line, -1) {
		d.images = append(d.images, styleImage{alt: htmlAlt(tag), line: number})
	}

	for _, match := range htmlAnchorHref.FindAllStringSubmatch(line, -1) {
		d.links = append(d.links, styleLink{url: match[1], line: number})
	}
}

// htmlAlt devuelve el alt de una etiqueta <img>, o "" si no tiene.
func htmlAlt(tag string) string {
	match := htmlAltAttr.FindStringSubmatch(tag)
	if match == nil {
		return ""
	}

	return match[1] + match[2] + match[3]
}

// plainText quita de un bloque las imágenes, las URLs de los enlaces y las
// etiquetas HTML, y deja el texto que lee una persona.
func plainText(text string) string {
	text = codeSpan.ReplaceAllStringFunc(text, func(span string) string { return strings.Trim(span, "`") })
	text = inlineImage.ReplaceAllString(text, " ")
	text = inlineLinkURL.ReplaceAllString(text, "]")
	text = inlineHTMLTag.ReplaceAllString(text, " ")

	return text
}
