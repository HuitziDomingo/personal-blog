package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// La revisión del agente incluye una idea de portada (BLOG-219): la regla va
// en la lista de reglas del agente, con el límite de una llamada (BLOG-214).
func TestSystemInstructionAsksForOneCoverIdea(t *testing.T) {
	assert.Contains(t, systemInstruction, "Reglas:\n- La revisión incluye una idea de portada: pide propose_cover_idea una sola vez, con el slug del borrador")
	assert.Contains(t, systemInstruction, `devuelve su resultado como sugerencia "cover_idea"`)
	assert.Contains(t, systemInstruction, "Si la herramienta falla, sigue sin ella.\n- Pide solo las herramientas que necesites")
	assert.Equal(t, 1, strings.Count(systemInstruction, "pide propose_cover_idea"))
}

// El workflow fijo del eval no pide herramientas: su mensaje de sistema no
// cambia con la regla, para que la comparación siga midiendo lo mismo.
func TestBaselineInstructionHasNoCoverIdeaRule(t *testing.T) {
	assert.NotContains(t, baselineInstruction, coverIdeaRule)
	assert.Contains(t, baselineInstruction, "Reglas:\n- Pide solo las herramientas que necesites")
	assert.True(t, strings.HasPrefix(baselineInstruction, instructionTools+instructionRules))
}
