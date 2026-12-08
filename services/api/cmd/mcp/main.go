// Command mcp es el servidor MCP de solo lectura del blog (ADR-019). Habla por
// stdio con un cliente en la misma máquina y no escucha en la red.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/assistant/gemini"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/config"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/mcp"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

const disconnectTimeout = 5 * time.Second

func main() {
	// stdout es el canal del protocolo: los logs van siempre a stderr.
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if err := run(logger); err != nil {
		logger.Error("mcp server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.LoadMCP()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client, err := mongodb.Connect(ctx, cfg.MongoURI, cfg.MongoDBName)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}

	posts := service.NewPostService(mongodb.NewPostRepository(client), time.Now)

	related, err := newRelatedPosts(ctx, cfg.RAG, posts, mongodb.NewChunkRepository(client), logger)
	if err != nil {
		return errors.Join(err, client.Disconnect(ctx))
	}

	var options []mcp.Option
	if ideas := newCoverIdeas(ctx, posts, logger); ideas != nil {
		options = append(options, mcp.WithCoverIdeas(ideas))
	}

	server := mcp.NewServer(posts, related, version(), logger, options...)

	logger.Info("mcp server ready on stdio")
	runErr := server.Run(ctx, &sdk.StdioTransport{})
	if errors.Is(runErr, context.Canceled) {
		runErr = nil
	}

	disconnectCtx, cancel := context.WithTimeout(context.Background(), disconnectTimeout)
	defer cancel()

	return errors.Join(runErr, client.Disconnect(disconnectCtx))
}

// newRelatedPosts arma find_related_posts (ADR-035, punto 5): con el índice
// del RAG si RAG_ENABLED=true y hay GEMINI_API_KEY, y si no, solo con la
// búsqueda por texto. Sin la key no falla: lo avisa y sigue, porque el
// servidor tiene que funcionar solo con MONGO_URI y MONGO_DB_NAME.
func newRelatedPosts(ctx context.Context, cfg config.RAG, posts *service.PostService, chunks domain.ChunkRepository, logger *slog.Logger) (*service.RelatedPostsService, error) {
	switch {
	case !cfg.Enabled:
		logger.Info("find_related_posts uses text search", "reason", "RAG_ENABLED is not true")

		return service.NewTextRelatedPosts(posts, logger), nil
	case cfg.GeminiAPIKey == "":
		logger.Warn("find_related_posts uses text search", "reason", "RAG_ENABLED is true but GEMINI_API_KEY is empty")

		return service.NewTextRelatedPosts(posts, logger), nil
	}

	embedder, err := gemini.NewEmbedder(ctx, gemini.EmbedderConfig{
		APIKey: cfg.GeminiAPIKey.Reveal(),
		Model:  cfg.EmbeddingModel,
	})
	if err != nil {
		return nil, fmt.Errorf("create embedder: %w", err)
	}

	related, err := service.NewRelatedPosts(posts, chunks, embedder, service.RelatedConfig{
		MinScore:     cfg.MinScore,
		EmbedTimeout: cfg.EmbedTimeout,
	}, logger)
	if err != nil {
		return nil, fmt.Errorf("create related posts: %w", err)
	}

	logger.Info("find_related_posts uses the rag index", "embedding_model", cfg.EmbeddingModel, "min_score", cfg.MinScore)

	return related, nil
}

// newCoverIdeas arma propose_cover_idea (ADR-035, punto 5) sobre el asistente
// de Gemini (ADR-021, ADR-026), o devuelve nil si ASSISTANT_ENABLED no es true
// o su configuración no es válida: entonces la herramienta no se registra y
// el servidor sigue funcionando solo con MONGO_URI y MONGO_DB_NAME. Nunca usa
// Cloudflare: la herramienta no genera imágenes.
func newCoverIdeas(ctx context.Context, posts *service.PostService, logger *slog.Logger) *service.CoverIdeaService {
	cfg, err := config.LoadAssistant()
	switch {
	case err != nil:
		// El error nombra variables, nunca valores (config.Load).
		logger.Warn("propose_cover_idea is not available", "reason", err.Error())

		return nil
	case !cfg.Enabled:
		logger.Info("propose_cover_idea is not available", "reason", "ASSISTANT_ENABLED is not true")

		return nil
	}

	provider, err := gemini.New(ctx, gemini.Config{
		APIKey:          cfg.GeminiAPIKey.Reveal(),
		Model:           cfg.GeminiModel,
		FallbackModel:   cfg.GeminiFallbackModel,
		ThinkingLevel:   cfg.ThinkingLevel,
		MaxOutputTokens: cfg.MaxOutputTokens,
	})
	if err != nil {
		logger.Warn("propose_cover_idea is not available", "reason", err.Error())

		return nil
	}

	assistant, err := service.NewAssistantService(provider, cfg.Timeout, logger, time.Now)
	if err != nil {
		logger.Warn("propose_cover_idea is not available", "reason", err.Error())

		return nil
	}

	ideas, err := service.NewCoverIdeaService(posts, assistant)
	if err != nil {
		logger.Warn("propose_cover_idea is not available", "reason", err.Error())

		return nil
	}

	logger.Info("propose_cover_idea is available", "model", cfg.GeminiModel, "fallback_model", cfg.GeminiFallbackModel)

	return ideas
}

// version es la que Go estampa al compilar (un tag o una pseudo-versión del
// commit); "dev" solo con go run o sin información de VCS.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}

	return "dev"
}
