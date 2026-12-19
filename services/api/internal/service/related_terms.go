package service

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Términos de la búsqueda por texto de FindRelated (ADR-038, punto 2).
const (
	// minRelatedTermLength es el largo mínimo de un término, en runas.
	minRelatedTermLength = 3
	// maxRelatedTerms es cuántos términos de la consulta se usan como mucho.
	maxRelatedTerms = 10
)

// relatedStopwords son las palabras vacías que no cuentan como término: una
// lista cerrada en español y en inglés. Las de menos de 3 caracteres ya se
// descartan por largo y no hace falta listarlas.
var relatedStopwords = setOf(
	// Español.
	"los", "las", "del", "una", "uno", "unos", "unas", "por", "para", "con", "sin", "sobre",
	"entre", "hacia", "hasta", "desde", "contra", "ante", "bajo", "tras", "durante", "mediante",
	"según", "segun", "que", "qué", "como", "cómo", "cual", "cuál", "cuales", "cuáles", "quien",
	"quién", "quienes", "cuando", "cuándo", "donde", "dónde", "porque", "pero", "sino", "aunque",
	"pues", "entonces", "más", "mas", "menos", "muy", "también", "tambien", "solo", "sólo",
	"este", "esta", "esto", "estos", "estas", "ese", "esa", "eso", "esos", "esas", "aquel",
	"aquella", "aquellos", "aquellas", "sus", "mis", "tus", "nuestro", "nuestra", "nuestros",
	"nuestras", "nos", "les", "ella", "ellas", "ellos", "usted", "ustedes", "ser", "son", "sea",
	"fue", "era", "está", "están", "estar", "hay", "han", "has", "hemos", "tiene", "tienen",
	"otro", "otra", "otros", "otras", "cada", "todo", "toda", "todos", "todas", "mismo", "misma",
	"algo", "alguno", "alguna", "algunos", "algunas", "nada", "así", "asi",
	// Inglés.
	"the", "and", "for", "nor", "but", "with", "without", "about", "from", "into", "onto",
	"over", "under", "between", "through", "during", "before", "after", "than", "then", "that",
	"this", "these", "those", "there", "here", "what", "which", "who", "whom", "whose", "how",
	"why", "when", "where", "are", "was", "were", "been", "being", "has", "have", "had",
	"does", "did", "doing", "not", "can", "will", "would", "should", "could", "you", "your",
	"its", "our", "their", "they", "them", "his", "her", "she", "him", "also", "just", "very",
	"too", "any", "all", "some", "each", "other", "more", "most", "such", "only", "own", "same",
	"both", "out", "off",
)

func setOf(words ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(words))
	for _, word := range words {
		set[word] = struct{}{}
	}

	return set
}

// relatedTerms parte la consulta en los términos que busca FindRelated
// (ADR-038, punto 2): en minúsculas, palabras de letras y dígitos, sin
// palabras vacías ni de menos de 3 caracteres, sin repetidos y como mucho
// maxRelatedTerms, en el orden de la consulta.
func relatedTerms(query string) []string {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	terms := []string{}
	seen := map[string]struct{}{}

	for _, word := range words {
		if utf8.RuneCountInString(word) < minRelatedTermLength {
			continue
		}

		if _, stop := relatedStopwords[word]; stop {
			continue
		}

		if _, repeated := seen[word]; repeated {
			continue
		}

		seen[word] = struct{}{}

		terms = append(terms, word)
		if len(terms) == maxRelatedTerms {
			break
		}
	}

	return terms
}

// matchedTerms cuenta cuántos términos distintos aparecen en el título, el
// extracto, el contenido o las etiquetas del post, sin distinguir mayúsculas
// (como matches, la búsqueda de search_posts).
func matchedTerms(fields []string, terms []string) int {
	count := 0

	for _, term := range terms {
		for _, field := range fields {
			if strings.Contains(field, term) {
				count++

				break
			}
		}
	}

	return count
}
