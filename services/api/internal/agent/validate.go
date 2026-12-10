package agent

import (
	"encoding/json"
	"fmt"
	"slices"
)

// catalog son las herramientas de una ejecución: las que publicó el servidor
// y cuáles de ellas se ofrecen al modelo.
type catalog struct {
	allowed   []string
	published map[string]Tool
	// offered son las que pasan la lista permitida, la anotación de solo
	// lectura y el validador de esquemas, en el orden de la lista permitida.
	offered []Tool
	// excluded explica por qué una herramienta permitida no se ofrece.
	excluded map[string]string
}

func newCatalog(allowed []string, published []Tool) catalog {
	c := catalog{allowed: allowed, published: map[string]Tool{}, excluded: map[string]string{}}
	for _, tool := range published {
		c.published[tool.Name] = tool
	}

	for _, name := range allowed {
		tool, ok := c.published[name]
		switch {
		case !ok:
			c.excluded[name] = "not published by the server"
		case !tool.ReadOnly:
			c.excluded[name] = "not read-only"
		default:
			if err := checkSchema(tool.InputSchema); err != nil {
				c.excluded[name] = err.Error()

				continue
			}
			c.offered = append(c.offered, tool)
		}
	}

	return c
}

func (c catalog) names() []string {
	names := make([]string, 0, len(c.offered))
	for _, tool := range c.offered {
		names = append(names, tool.Name)
	}

	return names
}

// onceTools son las herramientas que se ejecutan como mucho una vez por
// ejecución, con cualquier argumento. propose_cover_idea llama a Gemini con su
// propio tope de salida, y el presupuesto solo se comprueba entre vueltas: con
// una sola llamada, el exceso sobre el presupuesto antes del corte es como
// mucho el de esa llamada (BLOG-210).
var onceTools = map[string]bool{"propose_cover_idea": true}

// callValidator valida cada petición del modelo antes de ejecutarla
// (ADR-035, punto 3.3) y recuerda las llamadas ya hechas.
type callValidator struct {
	catalog catalog
	seen    map[string]bool
	// used son las herramientas de onceTools que ya pasaron la validación.
	used map[string]bool
}

func newCallValidator(c catalog) *callValidator {
	return &callValidator{catalog: c, seen: map[string]bool{}, used: map[string]bool{}}
}

// validate devuelve el motivo del rechazo, o "" si la llamada es válida. El
// motivo vuelve al modelo como error de la función, así que está en inglés y
// no lleva datos.
func (v *callValidator) validate(name string, args map[string]any) string {
	if !slices.Contains(v.catalog.allowed, name) {
		return fmt.Sprintf("tool %q is not allowed in this run", name)
	}

	tool, published := v.catalog.published[name]
	if !published {
		return fmt.Sprintf("tool %q is not available", name)
	}
	// Obligatorio: aunque la lista permitida la incluya y el servidor la
	// publique, una herramienta sin ReadOnlyHint nunca se ejecuta.
	if !tool.ReadOnly {
		return fmt.Sprintf("tool %q is not read-only and cannot be used", name)
	}
	if reason, excluded := v.catalog.excluded[name]; excluded {
		return fmt.Sprintf("tool %q cannot be used: %s", name, reason)
	}

	key, err := callKey(name, args)
	if err != nil {
		return "invalid arguments: " + err.Error()
	}
	if len(key) > maxArgsBytes {
		return fmt.Sprintf("invalid arguments: larger than %d bytes", maxArgsBytes)
	}
	if err := validateArgs(tool.InputSchema, args); err != nil {
		return "invalid arguments: " + err.Error()
	}

	if v.seen[key] {
		return "this exact call was already made in this run; use its result instead of repeating it"
	}
	if onceTools[name] && v.used[name] {
		return fmt.Sprintf("tool %q can be called only once per run; use the result you already have", name)
	}
	v.seen[key] = true
	if onceTools[name] {
		v.used[name] = true
	}

	return ""
}

// callKey identifica una llamada por su nombre y sus argumentos. json.Marshal
// ordena las claves de los mapas, así que el mismo objeto da la misma clave.
func callKey(name string, args map[string]any) (string, error) {
	if args == nil {
		args = map[string]any{}
	}

	raw, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("encode arguments: %w", err)
	}

	return name + " " + string(raw), nil
}
