package domain

import (
	"context"
	"errors"
	"time"
)

// Errores del proveedor de IA para el agente editorial (ADR-035, punto 6). El
// adaptador los envuelve con %w; el orquestador los traduce a un estado de la
// ejecución.
var (
	// ErrProviderUnavailable indica que el modelo no respondió: 503 después de
	// los reintentos de ADR-033, 504 o el timeout de la llamada.
	ErrProviderUnavailable = errors.New("ai provider is unavailable")

	// ErrQuotaExhausted indica un 429: la cuota de la key se agotó. No se
	// reintenta ni se prueba el modelo de respaldo (ADR-034, punto 2). Si el
	// proveedor dijo cuándo volver, viaja en un ProviderRetryAfterError.
	ErrQuotaExhausted = errors.New("ai provider quota exhausted")

	// ErrProviderRejected indica que el proveedor rechazó la petición por otro
	// motivo (un 4xx distinto de 429, un 500 o un error de red).
	ErrProviderRejected = errors.New("ai provider rejected the request")

	// ErrAgentDisabled indica que el agente editorial está apagado
	// (AGENT_ENABLED no es true): sus endpoints responden 503 sin tocar el
	// proveedor ni la base.
	ErrAgentDisabled = errors.New("editorial agent is disabled")

	// ErrAgentDailyLimit indica que el usuario ya lanzó el tope de
	// ejecuciones de las últimas 24 h (ADR-035, punto 4). Viaja en un
	// AgentDailyLimitError, que dice cuándo se libera la siguiente.
	ErrAgentDailyLimit = errors.New("daily agent run limit reached")
)

// AgentDailyWindow es la ventana del tope diario: se cuentan las ejecuciones
// del usuario que empezaron en las últimas 24 h.
const AgentDailyWindow = 24 * time.Hour

// MaxAgentRunsPerDay es el tope diario más alto que acepta la configuración:
// el conteo lee como mucho esa cantidad de inicios.
const MaxAgentRunsPerDay = 100

// AgentDailyLimitError es un ErrAgentDailyLimit con la espera hasta que la
// ejecución más vieja de la ventana salga de ella. La API la devuelve en la
// cabecera Retry-After.
type AgentDailyLimitError struct {
	RetryAfter time.Duration
}

func (e *AgentDailyLimitError) Error() string { return ErrAgentDailyLimit.Error() }

func (e *AgentDailyLimitError) Unwrap() error { return ErrAgentDailyLimit }

// AgentRunStatus es el estado de una ejecución del agente editorial
// (ADR-035, punto 8).
type AgentRunStatus string

// Estados de una ejecución.
const (
	AgentRunRunning             AgentRunStatus = "running"
	AgentRunDone                AgentRunStatus = "done"
	AgentRunCut                 AgentRunStatus = "cut"
	AgentRunProviderUnavailable AgentRunStatus = "provider_unavailable"
	AgentRunQuotaExhausted      AgentRunStatus = "quota_exhausted"
	AgentRunFailed              AgentRunStatus = "failed"
)

// AgentCutReason dice qué límite del presupuesto cortó la ejecución.
type AgentCutReason string

// Límites que pueden cortar una ejecución.
const (
	AgentCutTurns        AgentCutReason = "turns"
	AgentCutToolCalls    AgentCutReason = "tool_calls"
	AgentCutInputTokens  AgentCutReason = "input_tokens"
	AgentCutOutputTokens AgentCutReason = "output_tokens"
	AgentCutTime         AgentCutReason = "time"
)

// AgentDraft es el borrador que revisa el agente. Viaja como JSON en el
// mensaje del usuario, nunca en las instrucciones (ADR-035, punto 7).
type AgentDraft struct {
	Slug    string
	Title   string
	Excerpt string
	Tags    []string
	Content string
}

// AgentBudget son los límites de una ejecución (ADR-035, punto 4).
type AgentBudget struct {
	// MaxTurns son las llamadas al modelo con herramientas; el turno de cierre
	// va aparte.
	MaxTurns        int
	MaxToolCalls    int
	MaxInputTokens  int
	MaxOutputTokens int
	MaxDuration     time.Duration
	// MaxToolResultBytes recorta el resultado de cada herramienta.
	MaxToolResultBytes int
}

// AgentUsage es el consumo de una ejecución frente a su presupuesto.
type AgentUsage struct {
	Turns        int
	ToolCalls    int
	InputTokens  int
	OutputTokens int
	Duration     time.Duration
}

// AgentStepKind distingue los pasos de la traza.
type AgentStepKind string

// Tipos de paso.
const (
	AgentStepModel AgentStepKind = "model"
	AgentStepTool  AgentStepKind = "tool"
)

// AgentStep es un paso de la traza: una llamada al modelo o a una herramienta.
// Guarda resúmenes recortados, nunca el post completo ni el razonamiento
// interno del modelo (ADR-035, punto 8).
type AgentStep struct {
	Number int
	Kind   AgentStepKind
	// Model es el modelo de la llamada (pasos de modelo).
	Model string
	// Closing marca el turno de cierre, sin herramientas.
	Closing bool
	// Decision es el texto visible con que el modelo justificó el paso.
	Decision      string
	FunctionCalls int
	InputTokens   int
	OutputTokens  int

	// Tool, Args y Result describen un paso de herramienta. Args va recortado.
	// Result es un resumen del resultado, nunca su contenido: tamaño, número
	// de resultados y slugs, recortado. ResultBytes es el tamaño completo.
	Tool        string
	Args        string
	Result      string
	ResultBytes int
	// Truncated indica que el resultado se recortó antes de llegar al modelo.
	Truncated bool
	// Rejected es el motivo por el que el orquestador no ejecutó la petición.
	Rejected string

	// Error es el fallo de la herramienta o del modelo, sin datos privados.
	Error    string
	Duration time.Duration
}

// AgentSuggestionKind es la lista cerrada de sugerencias (ADR-035, punto 1).
type AgentSuggestionKind string

// Tipos de sugerencia: enlace interno, ajuste de estilo o SEO e idea de
// portada.
const (
	AgentSuggestionInternalLink AgentSuggestionKind = "internal_link"
	AgentSuggestionStyleSEO     AgentSuggestionKind = "style_seo"
	AgentSuggestionCoverIdea    AgentSuggestionKind = "cover_idea"
)

// AgentSuggestion es una sugerencia validada. Los campos que usa dependen del
// tipo: un enlace usa Slug y AnchorText; un ajuste, Before y After; una idea de
// portada, Subject y Alt.
type AgentSuggestion struct {
	Kind       AgentSuggestionKind
	Reason     string
	Slug       string
	AnchorText string
	Before     string
	After      string
	Subject    string
	Alt        string
}

// AgentDiscarded es una sugerencia del modelo que no pasó la validación, con
// el motivo. Queda en la traza (ADR-035, punto 3.5).
type AgentDiscarded struct {
	Suggestion AgentSuggestion
	Reason     string
}

// AgentRunRetention es cuánto se guarda una ejecución (ADR-035, punto 8):
// después la borra el índice TTL de expires_at. Una traza vieja no tiene valor,
// porque el post ya cambió.
const AgentRunRetention = 30 * 24 * time.Hour

// AgentRun es una ejecución: estado, consumo, traza y sugerencias. Se guarda
// en agent_runs al empezar, paso a paso y al terminar (ADR-035, punto 8).
type AgentRun struct {
	// ID lo asigna el repositorio al crear la ejecución.
	ID string
	// PostID es el post revisado; UserID, quien lanzó la ejecución.
	PostID string
	UserID string
	Status AgentRunStatus
	// CutReason dice qué límite se alcanzó cuando Status es cut.
	CutReason AgentCutReason
	// Model es el único modelo de la ejecución (ADR-035, punto 6).
	Model       string
	Budget      AgentBudget
	Usage       AgentUsage
	Steps       []AgentStep
	Summary     string
	Suggestions []AgentSuggestion
	Discarded   []AgentDiscarded
	// RetryAfter es la espera que pidió el proveedor con un 429.
	RetryAfter time.Duration
	StartedAt  time.Time
	FinishedAt time.Time
	// ExpiresAt es StartedAt más AgentRunRetention.
	ExpiresAt time.Time
}

// AgentRunRepository guarda las ejecuciones del agente (ADR-035, punto 8). La
// traza se escribe paso a paso: una ejecución interrumpida queda visible
// hasta donde llegó.
type AgentRunRepository interface {
	// Create guarda la ejecución al empezar y le asigna un ID.
	Create(ctx context.Context, run *AgentRun) error
	// AppendStep agrega un paso al final de la traza.
	AppendStep(ctx context.Context, runID string, step AgentStep) error
	// Finish guarda el estado final: estado, consumo, sugerencias y la
	// traza completa.
	Finish(ctx context.Context, run *AgentRun) error
	// GetByID devuelve una ejecución con su traza, o ErrNotFound.
	GetByID(ctx context.Context, id string) (*AgentRun, error)
	// ListByPost devuelve las últimas ejecuciones de un post, de la más
	// nueva a la más vieja, sin los pasos de la traza.
	ListByPost(ctx context.Context, postID string, limit int) ([]*AgentRun, error)
	// StartedByUserSince devuelve cuándo empezaron las ejecuciones del
	// usuario desde since, de la más vieja a la más nueva, hasta limit. Sirve
	// al tope diario: cuenta todas, terminen como terminen.
	StartedByUserSince(ctx context.Context, userID string, since time.Time, limit int) ([]time.Time, error)
}
