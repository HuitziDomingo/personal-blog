package mongodb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

const (
	agentRunsCollection = "agent_runs"

	// maxAgentRunList es el tope de ListByPost.
	maxAgentRunList = 100
)

var _ domain.AgentRunRepository = (*AgentRunRepository)(nil)

// agentRunDocument es una ejecución del agente editorial (ADR-035, punto 8).
// Los campos van en snake_case, como en el resto de colecciones (ADR-037). Las
// duraciones se guardan en milisegundos. No hay posts completos ni
// razonamiento del modelo: los pasos ya llegan recortados del orquestador.
type agentRunDocument struct {
	ID          bson.ObjectID             `bson:"_id"`
	PostID      string                    `bson:"post_id"`
	UserID      string                    `bson:"user_id"`
	Status      string                    `bson:"status"`
	CutReason   string                    `bson:"cut_reason,omitempty"`
	Model       string                    `bson:"model"`
	Budget      agentBudgetDocument       `bson:"budget"`
	Usage       agentUsageDocument        `bson:"usage"`
	Summary     string                    `bson:"summary,omitempty"`
	Suggestions []agentSuggestionDocument `bson:"suggestions"`
	Discarded   []agentDiscardedDocument  `bson:"discarded"`
	Steps       []agentStepDocument       `bson:"steps"`
	// RetryAfterMS es la espera que pidió el proveedor con un 429.
	RetryAfterMS int64      `bson:"retry_after_ms,omitempty"`
	StartedAt    time.Time  `bson:"started_at"`
	FinishedAt   *time.Time `bson:"finished_at,omitempty"`
	// ExpiresAt lo usa el índice TTL: MongoDB borra el documento al pasar
	// esa fecha (30 días).
	ExpiresAt time.Time `bson:"expires_at"`
}

type agentBudgetDocument struct {
	MaxTurns           int   `bson:"max_turns"`
	MaxToolCalls       int   `bson:"max_tool_calls"`
	MaxInputTokens     int   `bson:"max_input_tokens"`
	MaxOutputTokens    int   `bson:"max_output_tokens"`
	MaxDurationMS      int64 `bson:"max_duration_ms"`
	MaxToolResultBytes int   `bson:"max_tool_result_bytes"`
}

type agentUsageDocument struct {
	Turns        int   `bson:"turns"`
	ToolCalls    int   `bson:"tool_calls"`
	InputTokens  int   `bson:"input_tokens"`
	OutputTokens int   `bson:"output_tokens"`
	DurationMS   int64 `bson:"duration_ms"`
}

type agentStepDocument struct {
	Number        int    `bson:"number"`
	Kind          string `bson:"kind"`
	Model         string `bson:"model,omitempty"`
	Closing       bool   `bson:"closing,omitempty"`
	Decision      string `bson:"decision,omitempty"`
	FunctionCalls int    `bson:"function_calls,omitempty"`
	InputTokens   int    `bson:"input_tokens,omitempty"`
	OutputTokens  int    `bson:"output_tokens,omitempty"`
	Tool          string `bson:"tool,omitempty"`
	Args          string `bson:"args,omitempty"`
	Result        string `bson:"result,omitempty"`
	ResultBytes   int    `bson:"result_bytes,omitempty"`
	Truncated     bool   `bson:"truncated,omitempty"`
	Rejected      string `bson:"rejected,omitempty"`
	Error         string `bson:"error,omitempty"`
	DurationMS    int64  `bson:"duration_ms"`
}

type agentSuggestionDocument struct {
	Kind       string `bson:"kind"`
	Reason     string `bson:"reason"`
	Slug       string `bson:"slug,omitempty"`
	AnchorText string `bson:"anchor_text,omitempty"`
	Before     string `bson:"before,omitempty"`
	After      string `bson:"after,omitempty"`
	Subject    string `bson:"subject,omitempty"`
	Alt        string `bson:"alt,omitempty"`
}

type agentDiscardedDocument struct {
	Suggestion agentSuggestionDocument `bson:"suggestion"`
	Reason     string                  `bson:"reason"`
}

func toAgentRunDocument(run *domain.AgentRun, id bson.ObjectID) agentRunDocument {
	document := agentRunDocument{
		ID:        id,
		PostID:    run.PostID,
		UserID:    run.UserID,
		Status:    string(run.Status),
		CutReason: string(run.CutReason),
		Model:     run.Model,
		Budget: agentBudgetDocument{
			MaxTurns:           run.Budget.MaxTurns,
			MaxToolCalls:       run.Budget.MaxToolCalls,
			MaxInputTokens:     run.Budget.MaxInputTokens,
			MaxOutputTokens:    run.Budget.MaxOutputTokens,
			MaxDurationMS:      run.Budget.MaxDuration.Milliseconds(),
			MaxToolResultBytes: run.Budget.MaxToolResultBytes,
		},
		Usage:        toAgentUsageDocument(run.Usage),
		Summary:      run.Summary,
		Suggestions:  make([]agentSuggestionDocument, 0, len(run.Suggestions)),
		Discarded:    make([]agentDiscardedDocument, 0, len(run.Discarded)),
		Steps:        make([]agentStepDocument, 0, len(run.Steps)),
		RetryAfterMS: run.RetryAfter.Milliseconds(),
		StartedAt:    run.StartedAt,
		ExpiresAt:    run.ExpiresAt,
	}

	if !run.FinishedAt.IsZero() {
		finishedAt := run.FinishedAt
		document.FinishedAt = &finishedAt
	}

	for _, suggestion := range run.Suggestions {
		document.Suggestions = append(document.Suggestions, toAgentSuggestionDocument(suggestion))
	}

	for _, discarded := range run.Discarded {
		document.Discarded = append(document.Discarded, agentDiscardedDocument{
			Suggestion: toAgentSuggestionDocument(discarded.Suggestion),
			Reason:     discarded.Reason,
		})
	}

	for _, step := range run.Steps {
		document.Steps = append(document.Steps, toAgentStepDocument(step))
	}

	return document
}

func toAgentUsageDocument(usage domain.AgentUsage) agentUsageDocument {
	return agentUsageDocument{
		Turns:        usage.Turns,
		ToolCalls:    usage.ToolCalls,
		InputTokens:  usage.InputTokens,
		OutputTokens: usage.OutputTokens,
		DurationMS:   usage.Duration.Milliseconds(),
	}
}

func toAgentStepDocument(step domain.AgentStep) agentStepDocument {
	return agentStepDocument{
		Number:        step.Number,
		Kind:          string(step.Kind),
		Model:         step.Model,
		Closing:       step.Closing,
		Decision:      step.Decision,
		FunctionCalls: step.FunctionCalls,
		InputTokens:   step.InputTokens,
		OutputTokens:  step.OutputTokens,
		Tool:          step.Tool,
		Args:          step.Args,
		Result:        step.Result,
		ResultBytes:   step.ResultBytes,
		Truncated:     step.Truncated,
		Rejected:      step.Rejected,
		Error:         step.Error,
		DurationMS:    step.Duration.Milliseconds(),
	}
}

func toAgentSuggestionDocument(suggestion domain.AgentSuggestion) agentSuggestionDocument {
	return agentSuggestionDocument{
		Kind:       string(suggestion.Kind),
		Reason:     suggestion.Reason,
		Slug:       suggestion.Slug,
		AnchorText: suggestion.AnchorText,
		Before:     suggestion.Before,
		After:      suggestion.After,
		Subject:    suggestion.Subject,
		Alt:        suggestion.Alt,
	}
}

func toDomainAgentRun(document agentRunDocument) *domain.AgentRun {
	run := &domain.AgentRun{
		ID:        document.ID.Hex(),
		PostID:    document.PostID,
		UserID:    document.UserID,
		Status:    domain.AgentRunStatus(document.Status),
		CutReason: domain.AgentCutReason(document.CutReason),
		Model:     document.Model,
		Budget: domain.AgentBudget{
			MaxTurns:           document.Budget.MaxTurns,
			MaxToolCalls:       document.Budget.MaxToolCalls,
			MaxInputTokens:     document.Budget.MaxInputTokens,
			MaxOutputTokens:    document.Budget.MaxOutputTokens,
			MaxDuration:        milliseconds(document.Budget.MaxDurationMS),
			MaxToolResultBytes: document.Budget.MaxToolResultBytes,
		},
		Usage: domain.AgentUsage{
			Turns:        document.Usage.Turns,
			ToolCalls:    document.Usage.ToolCalls,
			InputTokens:  document.Usage.InputTokens,
			OutputTokens: document.Usage.OutputTokens,
			Duration:     milliseconds(document.Usage.DurationMS),
		},
		Summary:    document.Summary,
		RetryAfter: milliseconds(document.RetryAfterMS),
		StartedAt:  document.StartedAt.UTC(),
		ExpiresAt:  document.ExpiresAt.UTC(),
	}

	if document.FinishedAt != nil {
		run.FinishedAt = document.FinishedAt.UTC()
	}

	for _, suggestion := range document.Suggestions {
		run.Suggestions = append(run.Suggestions, toDomainAgentSuggestion(suggestion))
	}

	for _, discarded := range document.Discarded {
		run.Discarded = append(run.Discarded, domain.AgentDiscarded{
			Suggestion: toDomainAgentSuggestion(discarded.Suggestion),
			Reason:     discarded.Reason,
		})
	}

	for _, step := range document.Steps {
		run.Steps = append(run.Steps, domain.AgentStep{
			Number:        step.Number,
			Kind:          domain.AgentStepKind(step.Kind),
			Model:         step.Model,
			Closing:       step.Closing,
			Decision:      step.Decision,
			FunctionCalls: step.FunctionCalls,
			InputTokens:   step.InputTokens,
			OutputTokens:  step.OutputTokens,
			Tool:          step.Tool,
			Args:          step.Args,
			Result:        step.Result,
			ResultBytes:   step.ResultBytes,
			Truncated:     step.Truncated,
			Rejected:      step.Rejected,
			Error:         step.Error,
			Duration:      milliseconds(step.DurationMS),
		})
	}

	return run
}

func toDomainAgentSuggestion(document agentSuggestionDocument) domain.AgentSuggestion {
	return domain.AgentSuggestion{
		Kind:       domain.AgentSuggestionKind(document.Kind),
		Reason:     document.Reason,
		Slug:       document.Slug,
		AnchorText: document.AnchorText,
		Before:     document.Before,
		After:      document.After,
		Subject:    document.Subject,
		Alt:        document.Alt,
	}
}

func milliseconds(ms int64) time.Duration {
	return time.Duration(ms) * time.Millisecond
}

// AgentRunRepository implementa domain.AgentRunRepository sobre MongoDB. Sirve
// también de agent.Recorder: tiene sus mismos métodos.
type AgentRunRepository struct {
	runs *mongo.Collection
}

// NewAgentRunRepository crea el repositorio de ejecuciones del agente.
func NewAgentRunRepository(client *Client) *AgentRunRepository {
	return &AgentRunRepository{runs: client.database.Collection(agentRunsCollection)}
}

// Create guarda la ejecución y le asigna un ID nuevo. Si no trae ExpiresAt,
// usa StartedAt más domain.AgentRunRetention.
func (r *AgentRunRepository) Create(ctx context.Context, run *domain.AgentRun) error {
	if run.ExpiresAt.IsZero() {
		run.ExpiresAt = run.StartedAt.Add(domain.AgentRunRetention)
	}

	id := bson.NewObjectID()

	if _, err := r.runs.InsertOne(ctx, toAgentRunDocument(run, id)); err != nil {
		return fmt.Errorf("create agent run: %w", err)
	}

	run.ID = id.Hex()

	return nil
}

// AppendStep agrega un paso al final de la traza con $push: una sola
// escritura atómica, sin leer el documento.
func (r *AgentRunRepository) AppendStep(ctx context.Context, runID string, step domain.AgentStep) error {
	objectID, err := bson.ObjectIDFromHex(runID)
	if err != nil {
		return fmt.Errorf("append agent step: %w", domain.ErrNotFound)
	}

	update := bson.M{"$push": bson.M{"steps": toAgentStepDocument(step)}}

	result, err := r.runs.UpdateOne(ctx, bson.M{"_id": objectID}, update)
	if err != nil {
		return fmt.Errorf("append agent step: %w", err)
	}

	if result.MatchedCount == 0 {
		return fmt.Errorf("append agent step: %w", domain.ErrNotFound)
	}

	return nil
}

// Finish guarda el estado final. Reescribe la traza completa: si se perdió
// algún AppendStep, o el orquestador completó un paso después de agregarlo,
// el documento queda igual a la ejecución. No toca el post, el usuario, el
// inicio ni la expiración.
func (r *AgentRunRepository) Finish(ctx context.Context, run *domain.AgentRun) error {
	objectID, err := bson.ObjectIDFromHex(run.ID)
	if err != nil {
		return fmt.Errorf("finish agent run: %w", domain.ErrNotFound)
	}

	document := toAgentRunDocument(run, objectID)
	set := bson.M{
		"status":         document.Status,
		"cut_reason":     document.CutReason,
		"model":          document.Model,
		"usage":          document.Usage,
		"summary":        document.Summary,
		"suggestions":    document.Suggestions,
		"discarded":      document.Discarded,
		"steps":          document.Steps,
		"retry_after_ms": document.RetryAfterMS,
		"finished_at":    document.FinishedAt,
	}

	result, err := r.runs.UpdateOne(ctx, bson.M{"_id": objectID}, bson.M{"$set": set})
	if err != nil {
		return fmt.Errorf("finish agent run: %w", err)
	}

	if result.MatchedCount == 0 {
		return fmt.Errorf("finish agent run: %w", domain.ErrNotFound)
	}

	return nil
}

// GetByID devuelve la ejecución con su traza completa.
func (r *AgentRunRepository) GetByID(ctx context.Context, id string) (*domain.AgentRun, error) {
	objectID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, fmt.Errorf("get agent run: %w", domain.ErrNotFound)
	}

	var document agentRunDocument

	err = r.runs.FindOne(ctx, bson.M{"_id": objectID}).Decode(&document)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, fmt.Errorf("get agent run: %w", domain.ErrNotFound)
	}

	if err != nil {
		return nil, fmt.Errorf("get agent run: %w", err)
	}

	return toDomainAgentRun(document), nil
}

// ListByPost devuelve hasta limit ejecuciones del post, de la más nueva a la
// más vieja, sin los pasos: la lista del admin no los necesita y una traza
// puede pesar varios KB. limit va de 1 a 100; más de 100 se recorta.
func (r *AgentRunRepository) ListByPost(ctx context.Context, postID string, limit int) ([]*domain.AgentRun, error) {
	if limit < 1 {
		return nil, fmt.Errorf("list agent runs: %w: limit must be at least 1", domain.ErrInvalidInput)
	}

	findOptions := options.Find().
		SetSort(bson.D{{Key: "started_at", Value: -1}, {Key: "_id", Value: -1}}).
		SetLimit(int64(min(limit, maxAgentRunList))).
		SetProjection(bson.M{"steps": 0})

	cursor, err := r.runs.Find(ctx, bson.M{"post_id": postID}, findOptions)
	if err != nil {
		return nil, fmt.Errorf("list agent runs: %w", err)
	}

	var documents []agentRunDocument
	if err := cursor.All(ctx, &documents); err != nil {
		return nil, fmt.Errorf("list agent runs: %w", err)
	}

	runs := make([]*domain.AgentRun, 0, len(documents))
	for _, document := range documents {
		runs = append(runs, toDomainAgentRun(document))
	}

	return runs, nil
}

// StartedByUserSince devuelve los inicios de las ejecuciones del usuario
// desde since, de la más vieja a la más nueva, hasta limit (de 1 a 100). Solo
// lee started_at: el índice user_id + started_at la cubre sin abrir documentos.
func (r *AgentRunRepository) StartedByUserSince(ctx context.Context, userID string, since time.Time, limit int) ([]time.Time, error) {
	if limit < 1 {
		return nil, fmt.Errorf("list agent run starts: %w: limit must be at least 1", domain.ErrInvalidInput)
	}

	findOptions := options.Find().
		SetSort(bson.D{{Key: "started_at", Value: 1}}).
		SetLimit(int64(min(limit, maxAgentRunList))).
		SetProjection(bson.M{"_id": 0, "started_at": 1})

	filter := bson.M{"user_id": userID, "started_at": bson.M{"$gte": since}}

	cursor, err := r.runs.Find(ctx, filter, findOptions)
	if err != nil {
		return nil, fmt.Errorf("list agent run starts: %w", err)
	}

	var documents []struct {
		StartedAt time.Time `bson:"started_at"`
	}
	if err := cursor.All(ctx, &documents); err != nil {
		return nil, fmt.Errorf("list agent run starts: %w", err)
	}

	starts := make([]time.Time, 0, len(documents))
	for _, document := range documents {
		starts = append(starts, document.StartedAt.UTC())
	}

	return starts, nil
}

// agentRunIndexes son el índice de ListByPost, el del tope diario
// (StartedByUserSince) y el TTL que borra cada ejecución en su expires_at (30
// días, ADR-035, punto 8).
func agentRunIndexes() []mongo.IndexModel {
	return []mongo.IndexModel{
		{Keys: bson.D{{Key: "post_id", Value: 1}, {Key: "started_at", Value: -1}}},
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "started_at", Value: 1}}},
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)},
	}
}
