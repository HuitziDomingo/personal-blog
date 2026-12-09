package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadAgentIsDisabledByDefaultWithTheADR035Budget(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load()

	require.NoError(t, err)
	assert.Equal(t, Agent{
		Enabled:            false,
		MaxTurns:           8,
		MaxToolCalls:       12,
		MaxInputTokens:     120_000,
		MaxOutputTokens:    16_000,
		Timeout:            120 * time.Second,
		MaxToolResultBytes: 8192,
		RunsPerDay:         20,
	}, cfg.Agent)
	assert.Equal(t, RateLimit{PerMinute: 2, Burst: 2}, cfg.AgentRateLimit)
}

func TestLoadAgentEnabledWithItsOwnBudget(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("ASSISTANT_ENABLED", "true")
	t.Setenv("GEMINI_API_KEY", fakeGeminiKey)
	t.Setenv("GEMINI_MODEL", "gemini-test")
	t.Setenv("AGENT_ENABLED", "true")
	t.Setenv("AGENT_MAX_TURNS", "4")
	t.Setenv("AGENT_MAX_TOOL_CALLS", "6")
	t.Setenv("AGENT_MAX_INPUT_TOKENS", "60000")
	t.Setenv("AGENT_MAX_OUTPUT_TOKENS", "8000")
	t.Setenv("AGENT_TIMEOUT_SECONDS", "90")
	t.Setenv("AGENT_MAX_TOOL_RESULT_BYTES", "4096")
	t.Setenv("RATE_LIMIT_AGENT_PER_MINUTE", "1")
	t.Setenv("RATE_LIMIT_AGENT_BURST", "1")
	t.Setenv("RATE_LIMIT_AGENT_PER_DAY", "5")

	cfg, err := Load()

	require.NoError(t, err)
	assert.Equal(t, Agent{
		Enabled:            true,
		MaxTurns:           4,
		MaxToolCalls:       6,
		MaxInputTokens:     60_000,
		MaxOutputTokens:    8000,
		Timeout:            90 * time.Second,
		MaxToolResultBytes: 4096,
		RunsPerDay:         5,
	}, cfg.Agent)
	assert.Equal(t, RateLimit{PerMinute: 1, Burst: 1}, cfg.AgentRateLimit)
}

func TestLoadAgentRunsPerDayHasACeiling(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("RATE_LIMIT_AGENT_PER_DAY", "101")

	_, err := Load()

	require.EqualError(t, err, "RATE_LIMIT_AGENT_PER_DAY must be at most 100, got 101")
}

func TestLoadAgentNeedsTheAssistant(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("AGENT_ENABLED", "true")

	_, err := Load()

	require.EqualError(t, err, "AGENT_ENABLED is true but the writing assistant is disabled: set ASSISTANT_ENABLED=true")
}

func TestLoadAgentRejectsInvalidValues(t *testing.T) {
	for key, value := range map[string]string{
		"AGENT_ENABLED":               "yes",
		"AGENT_MAX_TURNS":             "0",
		"AGENT_MAX_TOOL_CALLS":        "-1",
		"AGENT_MAX_INPUT_TOKENS":      "many",
		"AGENT_MAX_OUTPUT_TOKENS":     "0",
		"AGENT_TIMEOUT_SECONDS":       "0",
		"AGENT_MAX_TOOL_RESULT_BYTES": "0",
		"RATE_LIMIT_AGENT_PER_DAY":    "0",
	} {
		t.Run(key, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv(key, value)

			_, err := Load()

			require.Error(t, err)
			assert.Contains(t, err.Error(), key)
		})
	}
}
