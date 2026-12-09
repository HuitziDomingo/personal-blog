//go:build e2e

package main

import (
	"context"
	"log/slog"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent/e2efake"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/config"
)

// Solo en el binario de los E2E: el agente usa el modelo con guion y nunca
// llama a Gemini (BLOG-207).
func init() {
	newAgentModel = func(context.Context, config.Config) (agent.Model, error) {
		slog.Warn("editorial agent uses the scripted e2e model: this binary is only for E2E tests")

		return e2efake.New(), nil
	}
}
