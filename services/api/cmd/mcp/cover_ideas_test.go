package main

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

func TestNewCoverIdeasOnlyWithTheAssistant(t *testing.T) {
	const fakeKey = "AIza-fake-key-for-tests"

	tests := []struct {
		name      string
		env       map[string]string
		available bool
		wantLog   string
	}{
		{"solo Mongo", map[string]string{"ASSISTANT_ENABLED": "", "GEMINI_API_KEY": ""}, false, "ASSISTANT_ENABLED is not true"},
		{"encendido sin key", map[string]string{"ASSISTANT_ENABLED": "true", "GEMINI_API_KEY": "", "GEMINI_MODEL": "gemini-test"}, false, "GEMINI_API_KEY is empty"},
		{"valor inválido", map[string]string{"ASSISTANT_ENABLED": "sí"}, false, "invalid ASSISTANT_ENABLED"},
		{"encendido con key y modelo", map[string]string{"ASSISTANT_ENABLED": "true", "GEMINI_API_KEY": fakeKey, "GEMINI_MODEL": "gemini-test"}, true, "propose_cover_idea is available"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			var logs strings.Builder
			logger := slog.New(slog.NewTextHandler(&logs, nil))

			// Crear el cliente de Gemini no hace ninguna petición.
			ideas := newCoverIdeas(t.Context(), service.NewPostService(nil, time.Now), logger)

			assert.Equal(t, tt.available, ideas != nil)
			assert.Contains(t, logs.String(), tt.wantLog)
			assert.NotContains(t, logs.String(), fakeKey, "la key nunca va al log")
		})
	}
}
