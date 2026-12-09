package main

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/config"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// noChunks es un ChunkRepository que el test nunca usa: crear el service no
// lee el índice ni llama a Gemini.
type noChunks struct {
	domain.ChunkRepository
}

func TestNewRelatedPostsChoosesItsMode(t *testing.T) {
	ragOn := config.RAG{Enabled: true, EmbeddingModel: "gemini-embedding-test", MinScore: 0.6, EmbedTimeout: time.Second}
	withKey := ragOn
	withKey.GeminiAPIKey = "AIza-fake-key-for-tests"

	tests := []struct {
		name    string
		cfg     config.RAG
		want    service.RelatedMode
		wantLog string
	}{
		{"rag apagado", config.RAG{}, service.RelatedModeText, "RAG_ENABLED is not true"},
		{"rag sin key", ragOn, service.RelatedModeText, "GEMINI_API_KEY is empty"},
		{"rag con key", withKey, service.RelatedModeEmbeddings, "uses the rag index"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs strings.Builder
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			posts := service.NewPostService(nil, time.Now)

			related, err := newRelatedPosts(t.Context(), tt.cfg, posts, noChunks{}, logger)

			require.NoError(t, err)
			assert.Equal(t, tt.want, related.Mode())
			assert.Contains(t, logs.String(), tt.wantLog)
			assert.NotContains(t, logs.String(), "AIza", "la key nunca va al log")
		})
	}
}
