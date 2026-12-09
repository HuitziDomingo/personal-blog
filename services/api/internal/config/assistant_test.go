package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Key de mentira para comprobar que no aparece en errores ni en logs.
const fakeGeminiKey = "AIza-fake-key-for-tests"

func TestLoadAssistantIsDisabledByDefault(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load()

	require.NoError(t, err)
	assert.False(t, cfg.Assistant.Enabled)
	assert.Equal(t, 30*time.Second, cfg.Assistant.Timeout)
	assert.Equal(t, 90*time.Second, cfg.Assistant.ImproveTimeout)
	assert.Empty(t, cfg.Assistant.GeminiFallbackModel, "sin respaldo por defecto")
	assert.Equal(t, "LOW", cfg.Assistant.ThinkingLevel)
	assert.Equal(t, int32(16384), cfg.Assistant.MaxOutputTokens)
}

func TestLoadAssistantEnabled(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("ASSISTANT_ENABLED", "true")
	t.Setenv("GEMINI_API_KEY", fakeGeminiKey)
	t.Setenv("GEMINI_MODEL", " gemini-test ")
	t.Setenv("GEMINI_FALLBACK_MODEL", " gemini-test-lite ")
	t.Setenv("ASSISTANT_TIMEOUT_SECONDS", "12")
	t.Setenv("ASSISTANT_IMPROVE_TIMEOUT_SECONDS", "45")
	t.Setenv("ASSISTANT_THINKING_LEVEL", " minimal ")
	t.Setenv("ASSISTANT_MAX_OUTPUT_TOKENS", "4096")

	cfg, err := Load()

	require.NoError(t, err)
	assert.True(t, cfg.Assistant.Enabled)
	assert.Equal(t, fakeGeminiKey, cfg.Assistant.GeminiAPIKey.Reveal())
	assert.Equal(t, "gemini-test", cfg.Assistant.GeminiModel)
	assert.Equal(t, "gemini-test-lite", cfg.Assistant.GeminiFallbackModel)
	assert.Equal(t, 12*time.Second, cfg.Assistant.Timeout)
	assert.Equal(t, 45*time.Second, cfg.Assistant.ImproveTimeout)
	assert.Equal(t, "MINIMAL", cfg.Assistant.ThinkingLevel)
	assert.Equal(t, int32(4096), cfg.Assistant.MaxOutputTokens)
}

// Falla cerrado (ADR-021, punto 8): encendido sin key o sin modelo no arranca.
func TestLoadAssistantEnabledWithoutKeyOrModelFails(t *testing.T) {
	t.Run("sin key", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("ASSISTANT_ENABLED", "true")
		t.Setenv("GEMINI_MODEL", "gemini-test")

		_, err := Load()

		require.EqualError(t, err, "ASSISTANT_ENABLED is true but GEMINI_API_KEY is empty")
	})

	t.Run("sin modelo", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("ASSISTANT_ENABLED", "true")
		t.Setenv("GEMINI_API_KEY", fakeGeminiKey)

		_, err := Load()

		require.ErrorContains(t, err, "GEMINI_MODEL is empty")
		assert.NotContains(t, err.Error(), fakeGeminiKey)
	})
}

func TestLoadRejectsInvalidAssistantSettings(t *testing.T) {
	for _, tt := range []struct{ key, value string }{
		{"ASSISTANT_ENABLED", "yes"},
		{"ASSISTANT_TIMEOUT_SECONDS", "0"},
		{"ASSISTANT_IMPROVE_TIMEOUT_SECONDS", "0"},
		{"ASSISTANT_IMPROVE_TIMEOUT_SECONDS", "noventa"},
		{"ASSISTANT_THINKING_LEVEL", "none"},
		{"ASSISTANT_THINKING_LEVEL", "1024"},
		{"ASSISTANT_MAX_OUTPUT_TOKENS", "0"},
		{"ASSISTANT_MAX_OUTPUT_TOKENS", "-1"},
		{"ASSISTANT_MAX_OUTPUT_TOKENS", "4294967296"},
	} {
		key, value := tt.key, tt.value
		t.Run(key+"="+value, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv(key, value)

			_, err := Load()

			require.ErrorContains(t, err, "invalid "+key)
		})
	}
}

func TestSecretIsRedactedInFmtAndSlog(t *testing.T) {
	cfg := Assistant{GeminiAPIKey: Secret(fakeGeminiKey)}

	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "assistant", cfg, "key", cfg.GeminiAPIKey)

	for _, printed := range []string{
		fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg),
		fmt.Sprint(cfg.GeminiAPIKey), logs.String(),
	} {
		assert.NotContains(t, printed, fakeGeminiKey)
	}
	assert.Contains(t, logs.String(), "[REDACTED]")
	assert.Empty(t, Secret("").String())
}

func TestWarningsWhenTheKeyIsSetButTheAssistantIsDisabled(t *testing.T) {
	cfg := usefulConfig()
	cfg.Assistant.GeminiAPIKey = Secret(fakeGeminiKey)

	warnings := cfg.Warnings()

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "ASSISTANT_ENABLED is not true")
	assert.NotContains(t, warnings[0], fakeGeminiKey)

	cfg.Assistant.Enabled = true
	assert.Empty(t, cfg.Warnings())
}

// cmd/mcp lee solo el asistente: no necesita JWT_SECRET ni las demás
// variables de la API.
func TestLoadAssistantAloneDoesNotNeedTheAPIVariables(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("ASSISTANT_ENABLED", "true")
	t.Setenv("GEMINI_API_KEY", fakeGeminiKey)
	t.Setenv("GEMINI_MODEL", "gemini-test")

	assistant, err := LoadAssistant()

	require.NoError(t, err)
	assert.True(t, assistant.Enabled)
	assert.Equal(t, "gemini-test", assistant.GeminiModel)
}
