package agent

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Heurística de URLs en la idea de portada (BLOG-199). El tema y el texto
// alternativo terminan en el prompt del generador de imágenes y en el alt de
// la web: una URL ahí es un intento de sacar datos o de meter un enlace por
// prompt injection. Una idea con URL se descarta.
//
// No es una defensa completa (no detecta «evil[.]com» ni dominios con un TLD
// que no está en la lista): la defensa de fondo es que ninguna herramienta
// abre URLs y que León revisa cada sugerencia (ADR-035, punto 7). Las reglas
// están documentadas en docs/development.md, «Validación de las sugerencias».
var (
	// schemeURL: cualquier esquema seguido de «//» (http://, https://,
	// ftp://, file://…) o un URL protocol-relative («//host»).
	schemeURL = regexp.MustCompile(`(?i)(?:\b[a-z][a-z0-9+.\-]*:)?//[a-z0-9]`)
	// opaqueScheme: esquemas sin «//» que ejecutan o incrustan contenido.
	// Exige algo pegado a los dos puntos para no confundir «data: growth».
	opaqueScheme = regexp.MustCompile(`(?i)\b(?:javascript|vbscript|data|file|blob|mailto|tel):[^\s]`)
	// wwwHost: «www.» seguido de un nombre.
	wwwHost = regexp.MustCompile(`(?i)\bwww\.[a-z0-9]`)
	// domainName: etiqueta(s) y un TLD de una lista cerrada, con borde de
	// palabra al final («algo.com», «a.b.xyz», pero no «community»). Los TLD
	// que se parecen a extensiones de archivo o de lenguajes (.js, .py, .md,
	// .rs, .sh, .cc, .ml, .pl, .ts, .go) no están: «Node.js» o «main.rs» son
	// temas legítimos de portada en un blog técnico.
	domainName = regexp.MustCompile(`(?i)\b[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*\.` +
		`(?:com|net|org|io|xyz|dev|app|ai|co|me|info|biz|site|online|link|click|top|page|cloud|tech|store|blog|news|tk|ru|cn|us|uk|eu|es|mx|de|fr|br|ar|jp|ly|gg|tv|ws)\b`)
	// ipv4Host: cuatro números con puntos seguidos de un puerto o una ruta
	// («10.0.0.1:8080», «203.0.113.9/x»). Sin puerto ni ruta parece una
	// versión («1.2.3.4») y no cuenta.
	ipv4Host = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d|/)`)
)

// notDomains son nombres técnicos con forma de dominio que no son URLs.
var notDomains = []string{"asp.net", "ado.net", "vb.net"}

// containsURL dice si el texto parece contener una URL o un dominio.
func containsURL(text string) bool {
	lower := strings.ToLower(text)
	for _, name := range notDomains {
		lower = strings.ReplaceAll(lower, name, " ")
	}

	return schemeURL.MatchString(lower) ||
		opaqueScheme.MatchString(lower) ||
		wwwHost.MatchString(lower) ||
		domainName.MatchString(lower) ||
		ipv4Host.MatchString(lower)
}

// urlSeparators cortan el texto en candidatos: espacios y la puntuación que
// rodea un destino en Markdown ([x](url), <url>, "título") o en código.
func urlSeparator(r rune) bool {
	switch r {
	case '(', ')', '<', '>', '[', ']', '"', '\'', '`':
		return true
	default:
		return unicode.IsSpace(r)
	}
}

// urlsIn devuelve las URLs del texto: las sueltas, los destinos de enlaces
// Markdown ([x](url)) y los autolinks (<url>), todas con la heurística de
// containsURL. Las rutas relativas del mismo sitio («/blog/slug», «#ancla»)
// no cuentan: no salen del blog, y son las que propone un enlace interno.
// A cada candidato se le quita la puntuación final de la frase.
func urlsIn(text string) []string {
	var urls []string
	for _, field := range strings.FieldsFunc(text, urlSeparator) {
		field = strings.TrimRight(field, ".,;:!?")
		if field == "" || strings.HasPrefix(field, "#") || (strings.HasPrefix(field, "/") && !strings.HasPrefix(field, "//")) {
			continue
		}
		if containsURL(field) {
			urls = append(urls, field)
		}
	}

	return urls
}

// newURL devuelve la primera URL de after que no está tal cual en el
// título, el extracto o el contenido del borrador, o "" si no hay. La
// comparación es exacta, sin normalizar mayúsculas ni barras finales: una
// URL que no es idéntica cuenta como nueva, que es el error seguro.
func newURL(after string, draft domain.AgentDraft) string {
	for _, url := range urlsIn(after) {
		if !strings.Contains(draft.Title, url) && !strings.Contains(draft.Excerpt, url) && !strings.Contains(draft.Content, url) {
			return url
		}
	}

	return ""
}
