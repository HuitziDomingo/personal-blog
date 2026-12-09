package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/config"
)

func loadTestConfig(t *testing.T) config.Config {
	t.Helper()

	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("MONGO_DB_NAME", "test")
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")

	cfg, err := config.Load()
	require.NoError(t, err)

	return cfg
}

// Los valores por defecto del entorno son el presupuesto de ADR-035, punto 4:
// los mismos que agent.DefaultBudget.
func TestAgentBudgetDefaultsAreTheADR035Budget(t *testing.T) {
	cfg := loadTestConfig(t)

	assert.Equal(t, agent.DefaultBudget(), agentBudget(cfg.Agent))
}

// Apagado, el agente no se crea: ni servidor MCP, ni cliente de Gemini, ni
// WriteTimeout propio.
func TestDisabledAgentIsNotWired(t *testing.T) {
	cfg := loadTestConfig(t)

	agents, closeAgent, err := newAgent(t.Context(), cfg, agentDeps{})

	require.NoError(t, err)
	assert.False(t, agents.Enabled())
	require.NoError(t, closeAgent())
	assert.Zero(t, agentWriteTimeout(cfg.Agent))

	cfg.Agent.Enabled = true
	assert.Equal(t, 120*time.Second, agentWriteTimeout(cfg.Agent))
}
