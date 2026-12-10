package main

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/assistant/gemini"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/config"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/mcp"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// agentDeps es lo que el agente toma del resto de la API.
type agentDeps struct {
	client    *mongodb.Client
	posts     *service.PostService
	postRepo  domain.PostRepository
	chunks    domain.ChunkRepository
	assistant *service.AssistantService
	logger    *slog.Logger
}

// newAgent arma el agente editorial (ADR-035), o el desactivado si
// AGENT_ENABLED no es true: entonces no se crea ni el servidor MCP ni el
// cliente de Gemini. config.Load ya comprobó que, encendido, el asistente
// también lo está. close cierra la conexión MCP en memoria.
func newAgent(ctx context.Context, cfg config.Config, deps agentDeps) (*service.AgentService, func() error, error) {
	noop := func() error { return nil }
	if !cfg.Agent.Enabled {
		return service.NewDisabledAgent(), noop, nil
	}

	related, err := newAgentRelatedPosts(ctx, cfg.RAG, deps)
	if err != nil {
		return nil, nil, err
	}

	ideas, err := service.NewCoverIdeaService(deps.posts, deps.assistant)
	if err != nil {
		return nil, nil, fmt.Errorf("create editorial agent: %w", err)
	}

	// El mismo servidor que cmd/mcp, conectado en memoria (ADR-035, punto 2).
	// WithUsageMeta agrega los tokens de la idea de portada al _meta del
	// resultado, para que cuenten en el presupuesto (ADR-035, punto 4).
	server := mcp.NewServer(deps.posts, related, version(), deps.logger, mcp.WithCoverIdeas(ideas), mcp.WithUsageMeta())
	tools, err := agent.ConnectMCP(ctx, server, version())
	if err != nil {
		return nil, nil, fmt.Errorf("create editorial agent: %w", err)
	}

	model, err := newAgentModel(ctx, cfg)
	if err != nil {
		return nil, nil, joinClose(fmt.Errorf("create editorial agent: %w", err), tools)
	}

	runs := mongodb.NewAgentRunRepository(deps.client)
	budget := agentBudget(cfg.Agent)
	orchestrator, err := agent.New(model, tools, agent.Config{
		Model:         cfg.Assistant.GeminiModel,
		FallbackModel: cfg.Assistant.GeminiFallbackModel,
		ThinkingLevel: cfg.Assistant.ThinkingLevel,
		Budget:        budget,
		CallTimeout:   cfg.Assistant.Timeout,
		Recorder:      runs,
		Logger:        deps.logger,
	})
	if err != nil {
		return nil, nil, joinClose(fmt.Errorf("create editorial agent: %w", err), tools)
	}

	agents, err := service.NewAgentService(orchestratorRunner{orchestrator}, runs, deps.postRepo, cfg.Agent.RunsPerDay, time.Now, deps.logger)
	if err != nil {
		return nil, nil, joinClose(fmt.Errorf("create editorial agent: %w", err), tools)
	}

	slog.Info("editorial agent enabled",
		"model", cfg.Assistant.GeminiModel,
		"fallback_model", cfg.Assistant.GeminiFallbackModel,
		"max_turns", budget.MaxTurns,
		"max_tool_calls", budget.MaxToolCalls,
		"max_input_tokens", budget.MaxInputTokens,
		"max_output_tokens", budget.MaxOutputTokens,
		"timeout", budget.MaxDuration,
		"runs_per_day", cfg.Agent.RunsPerDay,
	)

	return agents, tools.Close, nil
}

// newAgentModel crea el modelo del agente: Gemini. El binario de los E2E
// (compilado con -tags e2e) lo cambia por el guion de e2efake al iniciar; el
// de producción no contiene ese paquete.
var newAgentModel = func(ctx context.Context, cfg config.Config) (agent.Model, error) {
	return gemini.NewAgentModel(ctx, gemini.AgentModelConfig{APIKey: cfg.Assistant.GeminiAPIKey.Reveal()})
}

// agentBudget pasa el presupuesto de la configuración al del orquestador.
func agentBudget(cfg config.Agent) domain.AgentBudget {
	return domain.AgentBudget{
		MaxTurns:           cfg.MaxTurns,
		MaxToolCalls:       cfg.MaxToolCalls,
		MaxInputTokens:     cfg.MaxInputTokens,
		MaxOutputTokens:    cfg.MaxOutputTokens,
		MaxDuration:        cfg.Timeout,
		MaxToolResultBytes: cfg.MaxToolResultBytes,
	}
}

// newAgentRelatedPosts arma find_related_posts para el agente como en
// cmd/mcp: con el índice del RAG si está encendido y, si no, con la búsqueda
// por texto.
func newAgentRelatedPosts(ctx context.Context, cfg config.RAG, deps agentDeps) (*service.RelatedPostsService, error) {
	if !cfg.Enabled {
		return service.NewTextRelatedPosts(deps.posts, deps.logger), nil
	}

	embedder, err := gemini.NewEmbedder(ctx, gemini.EmbedderConfig{
		APIKey: cfg.GeminiAPIKey.Reveal(),
		Model:  cfg.EmbeddingModel,
	})
	if err != nil {
		return nil, fmt.Errorf("create editorial agent: create embedder: %w", err)
	}

	related, err := service.NewRelatedPosts(deps.posts, deps.chunks, embedder, service.RelatedConfig{
		MinScore:     cfg.MinScore,
		EmbedTimeout: cfg.EmbedTimeout,
	}, deps.logger)
	if err != nil {
		return nil, fmt.Errorf("create editorial agent: %w", err)
	}

	return related, nil
}

// orchestratorRunner adapta el orquestador al puerto del service, que no
// conoce el paquete agent.
type orchestratorRunner struct {
	orchestrator *agent.Orchestrator
}

func (r orchestratorRunner) Run(ctx context.Context, postID, userID string, draft domain.AgentDraft) (domain.AgentRun, error) {
	run, err := r.orchestrator.Run(ctx, agent.RunRequest{PostID: postID, UserID: userID, Draft: draft})
	if err != nil {
		return run, fmt.Errorf("run editorial agent: %w", err)
	}

	return run, nil
}

// joinClose cierra la conexión MCP después de un error al arrancar.
func joinClose(err error, tools *agent.MCPTools) error {
	if closeErr := tools.Close(); closeErr != nil {
		return fmt.Errorf("%w (close mcp: %w)", err, closeErr)
	}

	return err
}

// version es la que Go estampa al compilar, como en cmd/mcp; "dev" solo con
// go run o sin información de VCS. El servidor MCP en memoria se presenta con
// ella.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}

	return "dev"
}

// agentWriteTimeout es lo que puede tardar la ruta que lanza el agente: el
// tiempo total de la ejecución. NewRouter le suma el margen para escribir.
func agentWriteTimeout(cfg config.Agent) time.Duration {
	if !cfg.Enabled {
		return 0
	}

	return cfg.Timeout
}
