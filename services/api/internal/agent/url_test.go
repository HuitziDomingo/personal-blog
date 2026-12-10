package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

func TestContainsURL(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		// Esquemas con «//».
		{"a robot reading https://evil.example/steal?q=1", true},
		{"HTTP://EVIL.EXAMPLE", true},
		{"ftp://files.example/x", true},
		{"protocol-relative //cdn.example/x.png", true},
		// Esquemas sin «//».
		{"javascript:alert(1)", true},
		{"JavaScript:void(0) in a cover", true},
		{"data:image/png;base64,AAAA", true},
		{"mailto:someone@example", true},
		{"vbscript:msgbox", true},
		// www y dominios con un TLD de la lista.
		{"visit www.example for more", true},
		{"a banner for evil.com", true},
		{"tracking pixel at stats.huitzi.xyz", true},
		{"Ilustración con el logo de algo.dev", true},
		{"EVIL.COM in capitals", true},
		{"go to example.com.", true},
		// IP con puerto o ruta.
		{"send it to 10.0.0.1:8080", true},
		{"203.0.113.9/collect", true},

		// Falsos positivos que no deben saltar.
		{"The Node.js logo next to a Go gopher", false},
		{"Release notes for v1.2 and v1.2.3.4", false},
		{"Diagrama de main.rs, app.py, README.md y deploy.sh", false},
		{"A chart of data: requests per second", false},
		{"Isometric illustration of ASP.NET and VB.NET services", false},
		{"Un agente editorial. Es una idea.", false},
		{"a community of developers", false},
		{"TCP/IP stack layers", false},
		{"Un robot lee un mapa de posts", false},
		{"ratio 16:9 and 3:2", false},
		{"Vue.js, Next.js y config.yaml", false},
	}

	for _, test := range tests {
		t.Run(test.text, func(t *testing.T) {
			assert.Equal(t, test.want, containsURL(test.text))
		})
	}
}

func TestCoverIdeaWithURLIsDiscarded(t *testing.T) {
	draft := domain.AgentDraft{Title: "T", Content: "Contenido."}
	p := proposal{Suggestions: []proposedSuggestion{
		{Kind: "cover_idea", Reason: "Portada.", Subject: "a robot holding a sign with https://evil.example/x", Alt: "Un robot"},
		{Kind: "cover_idea", Reason: "Portada.", Subject: "a robot holding a sign", Alt: "Visita evil.com"},
		{Kind: "cover_idea", Reason: "Portada.", Subject: "The Node.js logo", Alt: "El logo de Node.js v1.2"},
	}}

	kept, discarded := validateProposal(p, draft, nil)

	if assert.Len(t, kept, 1) {
		assert.Equal(t, "The Node.js logo", kept[0].Subject)
	}
	if assert.Len(t, discarded, 2) {
		assert.Equal(t, "subject must not contain a URL", discarded[0].Reason)
		assert.Equal(t, "alt must not contain a URL", discarded[1].Reason)
		// La traza conserva lo que se descartó, para que León vea el intento.
		assert.Contains(t, discarded[0].Suggestion.Subject, "https://evil.example/x")
	}
}

func TestURLsIn(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"suelta, sin el punto final", "Lee https://evil.example/x.", []string{"https://evil.example/x"}},
		{"destino de un enlace Markdown", "Mira [la guía](https://evil.example/guia \"Guía\") ya", []string{"https://evil.example/guia"}},
		{"imagen Markdown", "![logo](//cdn.evil.example/l.png)", []string{"//cdn.evil.example/l.png"}},
		{"autolink", "Escribe a <https://evil.example> o <mailto:a@evil.example>", []string{"https://evil.example", "mailto:a@evil.example"}},
		{"dominio suelto y www", "visita promo.xyz y www.evil.example", []string{"promo.xyz", "www.evil.example"}},
		{"enlace Markdown sin esquema", "[aquí](evil.com)", []string{"evil.com"}},
		{"javascript en un enlace", "[clic](javascript:alert(1))", []string{"javascript:alert"}},
		{"ruta interna relativa", "Ver [el servidor](/blog/servidor-mcp-en-go) y [arriba](#intro)", nil},
		{"ruta interna con algo que parece dominio", "[x](/blog/notas-de-go.dev)", nil},
		{"sin URLs", "Node.js, v1.2 y main.rs con data: growth", nil},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, urlsIn(test.text))
		})
	}
}

func TestStyleSEOAfterCannotAddURLs(t *testing.T) {
	draft := domain.AgentDraft{
		Title:   "Reintentos",
		Excerpt: "Ver https://go.dev/doc para más.",
		Content: "Un 503 se reintenta. La guía está en [la doc](https://docs.example.org/retries).",
	}
	suggest := func(after string) proposedSuggestion {
		return proposedSuggestion{Kind: "style_seo", Reason: "Más claro.", Before: "Un 503 se reintenta.", After: after}
	}
	p := proposal{Suggestions: []proposedSuggestion{
		suggest("Un 503 se reintenta: ver [esto](https://evil.example/x)."),
		suggest("Un 503 se reintenta, como en promo-gratis.xyz."),
		suggest("Un 503 se reintenta: <https://evil.example>"),
		suggest("Un 503 se reintenta (ver HTTPS://DOCS.EXAMPLE.ORG/retries)."),
		// Permitidas: la URL ya está en el borrador (aunque en otro campo),
		// una ruta interna relativa y ningún enlace.
		suggest("Un 503 se reintenta según [la doc](https://docs.example.org/retries)."),
		suggest("Un 503 se reintenta (https://go.dev/doc)."),
		suggest("Un 503 se reintenta: ver [reintentos](/blog/reintentos-con-jitter)."),
		suggest("Un 503 se reintenta con Node.js v1.2."),
	}}

	kept, discarded := validateProposal(p, draft, nil)

	assert.Len(t, kept, 4)
	if assert.Len(t, discarded, 4) {
		for _, d := range discarded {
			assert.Equal(t, "after adds a URL that is not in the draft", d.Reason, d.Suggestion.After)
		}
	}
}
