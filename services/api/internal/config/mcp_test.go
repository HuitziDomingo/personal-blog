package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadMCPNeedsOnlyMongo(t *testing.T) {
	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("MONGO_DB_NAME", "blog")

	cfg, err := LoadMCP()

	require.NoError(t, err)
	assert.Equal(t, "mongodb://localhost:27017", cfg.MongoURI)
	assert.Equal(t, "blog", cfg.MongoDBName)
	assert.False(t, cfg.RAG.Enabled)
	assert.Empty(t, cfg.RAG.GeminiAPIKey)
}

func TestLoadMCPRequiresMongo(t *testing.T) {
	t.Setenv("MONGO_URI", "")
	t.Setenv("MONGO_DB_NAME", "blog")

	_, err := LoadMCP()

	require.EqualError(t, err, "MONGO_URI and MONGO_DB_NAME are required")
}

// En cmd/mcp, el RAG no exige el asistente: solo genera embeddings de consulta.
func TestLoadMCPWithRAGDoesNotNeedTheAssistant(t *testing.T) {
	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("MONGO_DB_NAME", "blog")
	t.Setenv("ASSISTANT_ENABLED", "false")
	t.Setenv("RAG_ENABLED", "true")
	t.Setenv("RAG_MIN_SCORE", "0.7")
	t.Setenv("GEMINI_API_KEY", fakeGeminiKey)

	cfg, err := LoadMCP()

	require.NoError(t, err)
	assert.True(t, cfg.RAG.Enabled)
	assert.InDelta(t, 0.7, cfg.RAG.MinScore, 0)
	assert.Equal(t, fakeGeminiKey, cfg.RAG.GeminiAPIKey.Reveal())
}

func TestLoadMCPRejectsInvalidRAGSettings(t *testing.T) {
	t.Setenv("MONGO_URI", "mongodb://localhost:27017")
	t.Setenv("MONGO_DB_NAME", "blog")
	t.Setenv("RAG_MIN_SCORE", "2")

	_, err := LoadMCP()

	require.ErrorContains(t, err, "RAG_MIN_SCORE")
}
