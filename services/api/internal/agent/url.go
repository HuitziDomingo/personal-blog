package agent

import (
	"regexp"
	"strings"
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
