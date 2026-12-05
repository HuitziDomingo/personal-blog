package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// usefulConfig es una configuración sin avisos.
func usefulConfig() Config {
	return Config{
		AllowedOrigins: []string{"http://localhost:4200"},
		MaxBodyBytes:   defaultMaxBodyBytes,
		LogFormat:      LogFormatText,
		GinMode:        GinModeDebug,
	}
}

func TestWarningsEmptyForAUsefulConfig(t *testing.T) {
	assert.Empty(t, usefulConfig().Warnings())
}

func TestWarningsWhenAllowedOriginsIsEmpty(t *testing.T) {
	cfg := usefulConfig()
	cfg.AllowedOrigins = nil

	warnings := cfg.Warnings()

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "ALLOWED_ORIGINS is empty")
	assert.Contains(t, warnings[0], "no browser can log in or change state")
}

func TestWarningsWhenAnAllowedOriginNeverMatches(t *testing.T) {
	cfg := usefulConfig()
	cfg.AllowedOrigins = []string{"https://Admin.huitzi.xyz", "https://admin.huitzi.xyz:443", "http://localhost:80", "https://admin.huitzi.xyz", "http://localhost:4200"}

	warnings := cfg.Warnings()

	require.Len(t, warnings, 3)
	assert.Contains(t, warnings[0], `"https://Admin.huitzi.xyz" never matches`)
	assert.Contains(t, warnings[0], `"https://admin.huitzi.xyz"`)
	assert.Contains(t, warnings[1], `"https://admin.huitzi.xyz:443" never matches`)
	assert.Contains(t, warnings[2], `"http://localhost"`)
}

func TestWarningsAccumulate(t *testing.T) {
	cfg := usefulConfig()
	cfg.AllowedOrigins = nil
	cfg.MaxBodyBytes = 1
	cfg.LogFormat = LogFormatJSON
	cfg.GinMode = GinModeRelease

	warnings := cfg.Warnings()

	require.Len(t, warnings, 3)
	assert.Contains(t, warnings[0], "ALLOWED_ORIGINS is empty")
	assert.Contains(t, warnings[1], "MAX_BODY_BYTES")
	assert.Contains(t, warnings[2], "TRUSTED_PROXIES")
}

func TestWarningsWhenOnlyHalfOfTheInitialAdminIsSet(t *testing.T) {
	const email = "admin@huitzi.xyz"
	const password = "correct-horse-battery"

	cfg := usefulConfig()
	cfg.InitialAdminEmail = email
	warnings := cfg.Warnings()
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "INITIAL_ADMIN_PASSWORD is empty")
	assert.NotContains(t, warnings[0], email)

	cfg = usefulConfig()
	cfg.InitialAdminPassword = password
	warnings = cfg.Warnings()
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "INITIAL_ADMIN_EMAIL is empty")
	assert.NotContains(t, warnings[0], password)

	cfg.InitialAdminEmail = email
	assert.Empty(t, cfg.Warnings())
}

func TestWarningsWhenMaxBodyBytesIsTooSmallForPosts(t *testing.T) {
	cfg := usefulConfig()
	cfg.MaxBodyBytes = 4096

	warnings := cfg.Warnings()

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "MAX_BODY_BYTES is 4096 bytes")

	cfg.MaxBodyBytes = minUsefulBodyBytes
	assert.Empty(t, cfg.Warnings())
}

func TestWarningsWhenReleaseModeHasNoTrustedProxies(t *testing.T) {
	cfg := usefulConfig()
	cfg.GinMode = GinModeRelease

	warnings := cfg.Warnings()

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "TRUSTED_PROXIES is empty in release mode")

	cfg.TrustedProxies = []string{"169.254.1.1"}
	assert.Empty(t, cfg.Warnings())
}

// Con los comentarios encendidos, el aviso dice además que todos los lectores
// comparten el límite de envíos: con 3 cada 10 min, un solo spammer los calla.
func TestWarningsWhenCommentsAreOnWithoutTrustedProxies(t *testing.T) {
	cfg := usefulConfig()
	cfg.GinMode = GinModeRelease
	cfg.Comments = Comments{Enabled: true, RateLimitMax: 3, RateLimitWindow: 10 * time.Minute}

	warnings := cfg.Warnings()

	require.Len(t, warnings, 2)
	assert.Contains(t, warnings[1], "all readers share one comment limit of 3 every 10m0s")

	cfg.TrustedProxies = []string{"169.254.0.0/16"}
	assert.Empty(t, cfg.Warnings())
}

func TestWarningsWhenJSONLogsRunGinInDebugMode(t *testing.T) {
	cfg := usefulConfig()
	cfg.LogFormat = LogFormatJSON

	warnings := cfg.Warnings()

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "GIN_MODE=debug with LOG_FORMAT=json")
}

func TestWarningsNeverIncludeSecrets(t *testing.T) {
	// Credenciales de mentira para comprobar que no aparecen en los avisos.
	mongoURI := "mongodb://user:" + "mongo-secret" + "@db:27017"
	cfg := Config{
		MongoURI:             mongoURI,
		JWTSecret:            []byte(testJWTSecret),
		InitialAdminPassword: "correct-horse-battery",
		MaxBodyBytes:         1,
		LogFormat:            LogFormatJSON,
		GinMode:              GinModeDebug,
	}

	all := strings.Join(cfg.Warnings(), "\n")

	assert.NotEmpty(t, all)
	for _, secret := range []string{"mongo-secret", testJWTSecret, "correct-horse-battery"} {
		assert.NotContains(t, all, secret)
	}
}

func TestLoadLogFormat(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, LogFormatText, cfg.LogFormat)

	t.Setenv("LOG_FORMAT", "json")
	cfg, err = Load()
	require.NoError(t, err)
	assert.Equal(t, LogFormatJSON, cfg.LogFormat)

	t.Setenv("LOG_FORMAT", "yaml")
	_, err = Load()
	require.EqualError(t, err, `invalid LOG_FORMAT "yaml": must be text or json`)
}

func TestLoadGinModeDefaultsFromTheLogFormat(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, GinModeDebug, cfg.GinMode)

	t.Setenv("LOG_FORMAT", "json")
	cfg, err = Load()
	require.NoError(t, err)
	assert.Equal(t, GinModeRelease, cfg.GinMode)

	t.Setenv("GIN_MODE", "debug")
	cfg, err = Load()
	require.NoError(t, err)
	assert.Equal(t, GinModeDebug, cfg.GinMode)

	t.Setenv("GIN_MODE", "prod")
	_, err = Load()
	require.EqualError(t, err, `invalid GIN_MODE "prod": must be debug, release or test`)
}

func TestWarningsForTheAssistantFallbackAndImproveTimeout(t *testing.T) {
	enabled := func() Config {
		cfg := usefulConfig()
		cfg.Assistant = Assistant{Enabled: true, GeminiModel: "gemini-test", Timeout: 30 * time.Second, ImproveTimeout: 90 * time.Second}

		return cfg
	}

	t.Run("respaldo distinto, sin aviso", func(t *testing.T) {
		cfg := enabled()
		cfg.Assistant.GeminiFallbackModel = "gemini-test-lite"

		assert.Empty(t, cfg.Warnings())
	})

	t.Run("respaldo igual al principal", func(t *testing.T) {
		cfg := enabled()
		cfg.Assistant.GeminiFallbackModel = "gemini-test"

		warnings := cfg.Warnings()

		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "GEMINI_FALLBACK_MODEL is the same as GEMINI_MODEL")
	})

	t.Run("mejorar redacción con menos tiempo que el resto", func(t *testing.T) {
		cfg := enabled()
		cfg.Assistant.ImproveTimeout = 10 * time.Second

		warnings := cfg.Warnings()

		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "ASSISTANT_IMPROVE_TIMEOUT_SECONDS (10s) is shorter than ASSISTANT_TIMEOUT_SECONDS (30s)")
	})
}
