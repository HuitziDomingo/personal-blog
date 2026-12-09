package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// Tamaño de la lista de ejecuciones de un post. El contrato pone el mismo
// máximo; el repositorio, además, nunca devuelve más de 100.
const (
	DefaultAgentRunList = 10
	MaxAgentRunList     = 50
)

// AgentRunner es el puerto del orquestador del agente editorial (ADR-035):
// ejecuta el ciclo sobre un borrador y devuelve la ejecución con su traza,
// también cuando termina con error. cmd/api lo cumple con internal/agent.
type AgentRunner interface {
	Run(ctx context.Context, postID, userID string, draft domain.AgentDraft) (domain.AgentRun, error)
}

// agentRunReader es lo que el service lee de agent_runs. Las escrituras las
// hace el orquestador con su Recorder.
type agentRunReader interface {
	GetByID(ctx context.Context, id string) (*domain.AgentRun, error)
	ListByPost(ctx context.Context, postID string, limit int) ([]*domain.AgentRun, error)
	StartedByUserSince(ctx context.Context, userID string, since time.Time, limit int) ([]time.Time, error)
}

// agentPosts es lo que el service necesita de los posts: comprobar que el
// post existe y leer su slug.
type agentPosts interface {
	GetByID(ctx context.Context, id string) (*domain.Post, error)
}

// AgentService lanza el agente editorial sobre un post y lee sus
// ejecuciones (ADR-035). Apagado (AGENT_ENABLED=false), todas sus
// operaciones devuelven domain.ErrAgentDisabled sin tocar la base ni el
// proveedor.
type AgentService struct {
	runner     AgentRunner
	runs       agentRunReader
	posts      agentPosts
	runsPerDay int
	now        func() time.Time
	logger     *slog.Logger
}

// NewAgentService crea el service encendido. runsPerDay es el tope de
// ejecuciones por usuario en las últimas 24 h, de 1 a
// domain.MaxAgentRunsPerDay. Todas las dependencias son obligatorias, salvo
// logger (nil es slog.Default()).
func NewAgentService(runner AgentRunner, runs agentRunReader, posts agentPosts, runsPerDay int, now func() time.Time, logger *slog.Logger) (*AgentService, error) {
	if runner == nil || runs == nil || posts == nil || now == nil {
		return nil, errors.New("agent service needs a runner, the agent runs, the posts and a clock")
	}

	if runsPerDay < 1 || runsPerDay > domain.MaxAgentRunsPerDay {
		return nil, fmt.Errorf("agent runs per day must be between 1 and %d, got %d", domain.MaxAgentRunsPerDay, runsPerDay)
	}

	if logger == nil {
		logger = slog.Default()
	}

	return &AgentService{runner: runner, runs: runs, posts: posts, runsPerDay: runsPerDay, now: now, logger: logger}, nil
}

// NewDisabledAgent crea el service apagado.
func NewDisabledAgent() *AgentService {
	return &AgentService{}
}

// Enabled dice si el agente está encendido.
func (s *AgentService) Enabled() bool {
	return s.runner != nil
}

// Launch ejecuta el agente sobre el borrador del post postID y devuelve la
// ejecución terminada. El slug del borrador sale del post guardado: es el que
// find_related_posts excluye de los resultados.
//
// Antes de llamar al modelo comprueba el tope diario contando en agent_runs
// las ejecuciones del usuario de las últimas 24 h (ADR-035, punto 4): el
// conteo es el mismo en todas las instancias y sobrevive a un reinicio. Con
// el tope alcanzado devuelve un *domain.AgentDailyLimitError.
//
// Una ejecución que quedó guardada no es un error, aunque terminara como
// provider_unavailable, quota_exhausted o failed: su estado y su traza dicen
// qué pasó (ADR-035, punto 6). Solo es un error que no se haya podido guardar
// ni siquiera al empezar.
func (s *AgentService) Launch(ctx context.Context, userID, postID string, draft domain.AgentDraft) (domain.AgentRun, error) {
	if !s.Enabled() {
		return domain.AgentRun{}, domain.ErrAgentDisabled
	}

	post, err := s.posts.GetByID(ctx, postID)
	if err != nil {
		return domain.AgentRun{}, fmt.Errorf("launch agent run: %w", err)
	}

	if err := s.checkDailyLimit(ctx, userID); err != nil {
		return domain.AgentRun{}, fmt.Errorf("launch agent run: %w", err)
	}

	draft.Slug = post.Slug

	run, err := s.runner.Run(ctx, post.ID, userID, draft)
	if run.ID == "" {
		if err == nil {
			err = errors.New("the run was not recorded")
		}

		return domain.AgentRun{}, fmt.Errorf("launch agent run: %w", err)
	}

	if err != nil {
		// El orquestador ya registró la ejecución sin contenido; esto deja
		// la causa, que tampoco lleva el borrador ni la key.
		s.logger.WarnContext(ctx, "agent run ended with an error", "run_id", run.ID, "status", run.Status, "error", err)
	}

	return run, nil
}

// checkDailyLimit lee los inicios de las ejecuciones del usuario en la
// ventana, hasta el tope. Si llegan al tope, la siguiente se libera cuando la
// más vieja salga de la ventana.
//
// Dos lanzamientos simultáneos pueden contar lo mismo y pasar los dos: el
// límite por minuto (2) acota ese exceso, y a cambio no hace falta una
// transacción.
func (s *AgentService) checkDailyLimit(ctx context.Context, userID string) error {
	now := s.now()

	starts, err := s.runs.StartedByUserSince(ctx, userID, now.Add(-domain.AgentDailyWindow), s.runsPerDay)
	if err != nil {
		return fmt.Errorf("check daily agent run limit: %w", err)
	}

	if len(starts) < s.runsPerDay {
		return nil
	}

	return &domain.AgentDailyLimitError{RetryAfter: starts[0].Add(domain.AgentDailyWindow).Sub(now)}
}

// Get devuelve una ejecución del post postID con su traza. Una ejecución de
// otro post es domain.ErrNotFound, igual que una que no existe.
func (s *AgentService) Get(ctx context.Context, postID, runID string) (*domain.AgentRun, error) {
	if !s.Enabled() {
		return nil, domain.ErrAgentDisabled
	}

	run, err := s.runs.GetByID(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("get agent run: %w", err)
	}

	if run.PostID != postID {
		return nil, fmt.Errorf("get agent run: %w", domain.ErrNotFound)
	}

	return run, nil
}

// List devuelve las últimas ejecuciones del post, de la más nueva a la más
// vieja y sin la traza. limit fuera de 1 a MaxAgentRunList usa el valor por
// defecto o el máximo. Un post que no existe es domain.ErrNotFound.
func (s *AgentService) List(ctx context.Context, postID string, limit int) ([]*domain.AgentRun, error) {
	if !s.Enabled() {
		return nil, domain.ErrAgentDisabled
	}

	if _, err := s.posts.GetByID(ctx, postID); err != nil {
		return nil, fmt.Errorf("list agent runs: %w", err)
	}

	switch {
	case limit < 1:
		limit = DefaultAgentRunList
	case limit > MaxAgentRunList:
		limit = MaxAgentRunList
	}

	runs, err := s.runs.ListByPost(ctx, postID, limit)
	if err != nil {
		return nil, fmt.Errorf("list agent runs: %w", err)
	}

	return runs, nil
}
