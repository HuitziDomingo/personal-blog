//go:build e2e

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent/e2efake"
)

// Con -tags e2e el agente usa el guion, aunque haya una key de Gemini.
func TestE2EBuildUsesTheScriptedModel(t *testing.T) {
	cfg := loadTestConfig(t)
	cfg.Assistant.GeminiAPIKey = "not-a-real-key"

	model, err := newAgentModel(t.Context(), cfg)

	require.NoError(t, err)
	assert.IsType(t, e2efake.Model{}, model)
}
