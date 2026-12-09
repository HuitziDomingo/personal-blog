package main

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const e2eModelPackage = "github.com/HuitziDomingo/personal-blog/services/api/internal/agent/e2efake"

// deps son los paquetes que enlaza el binario de la API, con o sin el tag
// e2e. El -tags es explícito: no hereda uno de GOFLAGS ni el de esta corrida.
func deps(t *testing.T, e2e bool) []string {
	t.Helper()

	tags := "-tags="
	if e2e {
		tags = "-tags=e2e"
	}

	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", tags, ".").Output()
	require.NoError(t, err)

	return strings.Fields(string(out))
}

// El modelo con guion de los E2E (BLOG-207) solo entra con -tags e2e: el
// binario de producción, el de la imagen Docker, no lo contiene. El caso con
// el tag prueba que la comprobación no pasa por no encontrar nada.
func TestOnlyTheE2EBuildLinksTheScriptedModel(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}

	assert.NotContains(t, deps(t, false), e2eModelPackage)
	assert.Contains(t, deps(t, true), e2eModelPackage)
}
