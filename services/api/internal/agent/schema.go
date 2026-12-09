package agent

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"unicode/utf8"
)

// Topes de largo de los argumentos del modelo, además de su esquema (ADR-035,
// punto 7): son entrada no confiable, como una petición HTTP. El string más
// largo que acepta una herramienta es el contenido de un borrador en
// review_style_seo (100 000 caracteres).
const (
	maxArgStringRunes = 100_000
	maxArgsBytes      = 128 << 10
	maxSchemaDepth    = 8
)

// Palabras del JSON Schema que el validador entiende. Las de anotación no
// restringen nada; las de validación se comprueban todas. Una herramienta cuyo
// esquema usa otra palabra no se ofrece al modelo: sin poder validar sus
// argumentos, el orquestador no la puede llamar (falla cerrado).
var (
	annotationKeywords = []string{"$schema", "$id", "title", "description", "default", "examples"}
	validationKeywords = []string{
		"type", "properties", "required", "additionalProperties", "items", "enum",
		"minLength", "maxLength", "minimum", "maximum", "minItems", "maxItems",
	}
)

// checkSchema dice si el validador entiende todo el esquema.
func checkSchema(schema map[string]any) error {
	return checkSchemaAt("", schema, 0)
}

func checkSchemaAt(path string, schema map[string]any, depth int) error {
	if depth > maxSchemaDepth {
		return fmt.Errorf("%s: schema is nested too deep", where(path))
	}

	for keyword, value := range schema {
		switch {
		case slices.Contains(annotationKeywords, keyword):
		case keyword == "properties":
			properties, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("%s: properties must be an object", where(path))
			}
			for name, property := range properties {
				sub, ok := property.(map[string]any)
				if !ok {
					return fmt.Errorf("%s: property schema must be an object", where(path+"."+name))
				}
				if err := checkSchemaAt(path+"."+name, sub, depth+1); err != nil {
					return err
				}
			}
		case keyword == "items":
			sub, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("%s: items must be a schema object", where(path))
			}
			if err := checkSchemaAt(path+"[]", sub, depth+1); err != nil {
				return err
			}
		case keyword == "additionalProperties":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("%s: only boolean additionalProperties is supported", where(path))
			}
		case slices.Contains(validationKeywords, keyword):
		default:
			return fmt.Errorf("%s: unsupported schema keyword %q", where(path), keyword)
		}
	}

	return nil
}

// validateArgs comprueba los argumentos de una llamada contra el esquema de la
// herramienta y los topes de largo.
func validateArgs(schema map[string]any, args map[string]any) error {
	if args == nil {
		args = map[string]any{}
	}

	return validateValue("", schema, args)
}

func validateValue(path string, schema map[string]any, value any) error {
	if types, ok := schema["type"]; ok {
		if err := checkType(path, types, value); err != nil {
			return err
		}
	}

	if enum, ok := schema["enum"].([]any); ok && !slices.ContainsFunc(enum, func(option any) bool { return equalJSON(option, value) }) {
		return fmt.Errorf("%s: value is not one of the allowed values", where(path))
	}

	switch v := value.(type) {
	case string:
		return checkString(path, schema, v)
	case []any:
		return checkArray(path, schema, v)
	case map[string]any:
		return checkObject(path, schema, v)
	default:
		if number, ok := asNumber(value); ok {
			return checkNumber(path, schema, number)
		}
	}

	return nil
}

func checkString(path string, schema map[string]any, value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("%s: string is not valid UTF-8", where(path))
	}

	length := utf8.RuneCountInString(value)
	if length > maxArgStringRunes {
		return fmt.Errorf("%s: string is longer than %d characters", where(path), maxArgStringRunes)
	}
	if limit, ok := intKeyword(schema, "maxLength"); ok && length > limit {
		return fmt.Errorf("%s: string is longer than %d characters", where(path), limit)
	}
	if limit, ok := intKeyword(schema, "minLength"); ok && length < limit {
		return fmt.Errorf("%s: string is shorter than %d characters", where(path), limit)
	}

	return nil
}

func checkNumber(path string, schema map[string]any, value float64) error {
	if limit, ok := asNumber(schema["minimum"]); ok && value < limit {
		return fmt.Errorf("%s: must be at least %v", where(path), limit)
	}
	if limit, ok := asNumber(schema["maximum"]); ok && value > limit {
		return fmt.Errorf("%s: must be at most %v", where(path), limit)
	}

	return nil
}

func checkArray(path string, schema map[string]any, values []any) error {
	if limit, ok := intKeyword(schema, "maxItems"); ok && len(values) > limit {
		return fmt.Errorf("%s: more than %d items", where(path), limit)
	}
	if limit, ok := intKeyword(schema, "minItems"); ok && len(values) < limit {
		return fmt.Errorf("%s: fewer than %d items", where(path), limit)
	}

	items, ok := schema["items"].(map[string]any)
	if !ok {
		return nil
	}
	for i, item := range values {
		if err := validateValue(fmt.Sprintf("%s[%d]", path, i), items, item); err != nil {
			return err
		}
	}

	return nil
}

func checkObject(path string, schema map[string]any, object map[string]any) error {
	properties, _ := schema["properties"].(map[string]any)

	if required, ok := schema["required"].([]any); ok {
		for _, name := range required {
			key, _ := name.(string)
			if _, present := object[key]; !present {
				return fmt.Errorf("%s: missing required property", where(path+"."+key))
			}
		}
	}

	// Orden fijo: el mismo argumento inválido da siempre el mismo mensaje.
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		property, known := properties[key].(map[string]any)
		if !known {
			if allowed, ok := schema["additionalProperties"].(bool); ok && !allowed {
				return fmt.Errorf("%s: unexpected property", where(path+"."+key))
			}

			continue
		}
		if err := validateValue(path+"."+key, property, object[key]); err != nil {
			return err
		}
	}

	return nil
}

// checkType acepta "type" como un nombre o como una lista de nombres.
func checkType(path string, types any, value any) error {
	var names []string
	switch t := types.(type) {
	case string:
		names = []string{t}
	case []any:
		for _, name := range t {
			if s, ok := name.(string); ok {
				names = append(names, s)
			}
		}
	default:
		return fmt.Errorf("%s: invalid type in schema", where(path))
	}

	if slices.ContainsFunc(names, func(name string) bool { return hasType(name, value) }) {
		return nil
	}

	return fmt.Errorf("%s: must be of type %v", where(path), names)
}

func hasType(name string, value any) bool {
	switch name {
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "null":
		return value == nil
	case "number":
		_, ok := asNumber(value)
		return ok
	case "integer":
		number, ok := asNumber(value)
		return ok && number == math.Trunc(number) && !math.IsInf(number, 0)
	default:
		return false
	}
}

// asNumber lee un número. Los argumentos que llegan de JSON son float64; los
// enteros aparecen en los tests y en los esquemas escritos en Go.
func asNumber(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, !math.IsNaN(n)
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func intKeyword(schema map[string]any, keyword string) (int, bool) {
	number, ok := asNumber(schema[keyword])
	if !ok {
		return 0, false
	}

	return int(number), true
}

// equalJSON compara valores escalares de enum. Nunca usa == con dos any: con
// un mapa o un slice dentro, esa comparación entra en pánico.
func equalJSON(option, value any) bool {
	switch o := option.(type) {
	case string:
		v, ok := value.(string)
		return ok && o == v
	case bool:
		v, ok := value.(bool)
		return ok && o == v
	case nil:
		return value == nil
	}

	if x, ok := asNumber(option); ok {
		y, ok := asNumber(value)
		return ok && x == y
	}

	return false
}

func where(path string) string {
	if path == "" {
		return "arguments"
	}

	return "arguments" + path
}
