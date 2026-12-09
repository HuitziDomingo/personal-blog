package mongodb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// MongoDB guarda las fechas con precisión de milisegundos.
var agentRunTestTime = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func newTestAgentRunRepository(t *testing.T) (*AgentRunRepository, *Client) {
	t.Helper()

	client := newTestClient(t)
	require.NoError(t, client.EnsureIndexes(t.Context()))

	return NewAgentRunRepository(client), client
}

func newAgentRun(postID string, startedAt time.Time) *domain.AgentRun {
	return &domain.AgentRun{
		PostID: postID,
		UserID: bson.NewObjectID().Hex(),
		Status: domain.AgentRunRunning,
		Model:  "gemini-test",
		Budget: domain.AgentBudget{
			MaxTurns: 8, MaxToolCalls: 12, MaxInputTokens: 120_000, MaxOutputTokens: 16_000,
			MaxDuration: 120 * time.Second, MaxToolResultBytes: 8 << 10,
		},
		StartedAt: startedAt,
		ExpiresAt: startedAt.Add(domain.AgentRunRetention),
	}
}

func modelStep(number int) domain.AgentStep {
	return domain.AgentStep{
		Number: number, Kind: domain.AgentStepModel, Model: "gemini-test",
		Decision: "Busco posts relacionados.", FunctionCalls: 1, InputTokens: 1000, OutputTokens: 150,
		Duration: 1500 * time.Millisecond,
	}
}

func toolStep(number int) domain.AgentStep {
	return domain.AgentStep{
		Number: number, Kind: domain.AgentStepTool, Tool: "find_related_posts",
		Args: `{"query":"MCP"}`, Result: "120 bytes; 1 results; slugs: mcp-en-go", ResultBytes: 120,
		Duration: 30 * time.Millisecond,
	}
}

func TestAgentRunStepByStep(t *testing.T) {
	repository, _ := newTestAgentRunRepository(t)
	run := newAgentRun(bson.NewObjectID().Hex(), agentRunTestTime)

	require.NoError(t, repository.Create(t.Context(), run))
	require.NotEmpty(t, run.ID)

	created, err := repository.GetByID(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunRunning, created.Status)
	assert.Empty(t, created.Steps)
	assert.True(t, created.FinishedAt.IsZero())

	// Paso a paso: lo que se lee a mitad de la ejecución es la traza hasta
	// donde llegó, en orden.
	require.NoError(t, repository.AppendStep(t.Context(), run.ID, modelStep(1)))
	require.NoError(t, repository.AppendStep(t.Context(), run.ID, toolStep(2)))

	midway, err := repository.GetByID(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.AgentRunRunning, midway.Status)
	assert.Equal(t, []domain.AgentStep{modelStep(1), toolStep(2)}, midway.Steps)

	// Finish guarda el estado final con la traza completa.
	finalStep := modelStep(3)
	finalStep.Decision = `{"summary":"Un enlace."}`
	finalStep.FunctionCalls = 0
	run.Status = domain.AgentRunCut
	run.CutReason = domain.AgentCutTurns
	run.Model = "gemini-fallback"
	run.Usage = domain.AgentUsage{Turns: 2, ToolCalls: 1, InputTokens: 2000, OutputTokens: 300, Duration: 3200 * time.Millisecond}
	run.Steps = []domain.AgentStep{modelStep(1), toolStep(2), finalStep}
	run.Summary = "Un enlace."
	run.Suggestions = []domain.AgentSuggestion{{
		Kind: domain.AgentSuggestionInternalLink, Reason: "Relacionado.", Slug: "mcp-en-go", AnchorText: "protocolo MCP",
	}}
	run.Discarded = []domain.AgentDiscarded{{
		Suggestion: domain.AgentSuggestion{Kind: domain.AgentSuggestionStyleSEO, Reason: "Más claro.", Before: "no existe", After: "otro"},
		Reason:     "before text is not in the draft",
	}}
	run.RetryAfter = 30 * time.Second
	run.FinishedAt = agentRunTestTime.Add(3200 * time.Millisecond)
	require.NoError(t, repository.Finish(t.Context(), run))

	found, err := repository.GetByID(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, run, found)
}

func TestAgentRunNotFound(t *testing.T) {
	repository, _ := newTestAgentRunRepository(t)
	missing := bson.NewObjectID().Hex()

	for name, id := range map[string]string{"no existe": missing, "id inválido": "not-an-id"} {
		t.Run(name, func(t *testing.T) {
			_, err := repository.GetByID(t.Context(), id)
			require.ErrorIs(t, err, domain.ErrNotFound)

			require.ErrorIs(t, repository.AppendStep(t.Context(), id, modelStep(1)), domain.ErrNotFound)
			require.ErrorIs(t, repository.Finish(t.Context(), &domain.AgentRun{ID: id}), domain.ErrNotFound)
		})
	}
}

func TestAgentRunCreateSetsExpiresAt(t *testing.T) {
	repository, _ := newTestAgentRunRepository(t)
	run := newAgentRun(bson.NewObjectID().Hex(), agentRunTestTime)
	run.ExpiresAt = time.Time{}

	require.NoError(t, repository.Create(t.Context(), run))

	found, err := repository.GetByID(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, agentRunTestTime.Add(30*24*time.Hour), found.ExpiresAt)
}

func TestAgentRunListByPost(t *testing.T) {
	repository, _ := newTestAgentRunRepository(t)
	postID := bson.NewObjectID().Hex()

	var ids []string
	for i := range 3 {
		run := newAgentRun(postID, agentRunTestTime.Add(time.Duration(i)*time.Minute))
		require.NoError(t, repository.Create(t.Context(), run))
		require.NoError(t, repository.AppendStep(t.Context(), run.ID, modelStep(1)))
		ids = append(ids, run.ID)
	}
	require.NoError(t, repository.Create(t.Context(), newAgentRun(bson.NewObjectID().Hex(), agentRunTestTime)))

	runs, err := repository.ListByPost(t.Context(), postID, 10)
	require.NoError(t, err)
	require.Len(t, runs, 3, "solo las del post")
	assert.Equal(t, []string{ids[2], ids[1], ids[0]}, []string{runs[0].ID, runs[1].ID, runs[2].ID}, "de la más nueva a la más vieja")
	for _, run := range runs {
		assert.Equal(t, postID, run.PostID)
		assert.Empty(t, run.Steps, "la lista no trae los pasos")
	}

	limited, err := repository.ListByPost(t.Context(), postID, 2)
	require.NoError(t, err)
	require.Len(t, limited, 2)
	assert.Equal(t, ids[2], limited[0].ID)

	empty, err := repository.ListByPost(t.Context(), bson.NewObjectID().Hex(), 10)
	require.NoError(t, err)
	assert.Empty(t, empty)

	_, err = repository.ListByPost(t.Context(), postID, 0)
	require.ErrorIs(t, err, domain.ErrInvalidInput)
}

func TestAgentRunIndexes(t *testing.T) {
	_, client := newTestAgentRunRepository(t)

	// EnsureIndexes ya corrió una vez; otra vez no falla ni duplica.
	require.NoError(t, client.EnsureIndexes(t.Context()))

	cursor, err := client.database.Collection(agentRunsCollection).Indexes().List(t.Context())
	require.NoError(t, err)

	var indexes []bson.M
	require.NoError(t, cursor.All(t.Context(), &indexes))

	byName := map[string]bson.M{}
	for _, index := range indexes {
		byName[index["name"].(string)] = index
	}

	assert.Len(t, byName, 4, "_id, el de la lista, el del tope diario y el TTL")
	assert.EqualValues(t, 0, byName["expiresAt_1"]["expireAfterSeconds"], "TTL: borra en expiresAt, 30 días después del inicio")
	assert.Contains(t, byName, "postId_1_startedAt_-1")
	assert.Contains(t, byName, "userId_1_startedAt_1")
}

func TestAgentRunStartedByUserSince(t *testing.T) {
	repository, _ := newTestAgentRunRepository(t)
	userID := bson.NewObjectID().Hex()
	since := agentRunTestTime.Add(-domain.AgentDailyWindow)

	// Una fuera de la ventana, tres dentro (una en el borde) y una de otro
	// usuario. El estado no importa: todas gastaron cuota.
	starts := []time.Time{
		since.Add(-time.Second),
		agentRunTestTime.Add(-time.Hour),
		since,
		agentRunTestTime,
	}
	for i, startedAt := range starts {
		run := newAgentRun(bson.NewObjectID().Hex(), startedAt)
		run.UserID = userID
		if i == 1 {
			run.Status = domain.AgentRunFailed
		}
		require.NoError(t, repository.Create(t.Context(), run))
	}
	require.NoError(t, repository.Create(t.Context(), newAgentRun(bson.NewObjectID().Hex(), agentRunTestTime)))

	got, err := repository.StartedByUserSince(t.Context(), userID, since, 10)
	require.NoError(t, err)
	assert.Equal(t, []time.Time{since, agentRunTestTime.Add(-time.Hour), agentRunTestTime}, got, "de la más vieja a la más nueva, solo las del usuario en la ventana")

	limited, err := repository.StartedByUserSince(t.Context(), userID, since, 2)
	require.NoError(t, err)
	assert.Equal(t, []time.Time{since, agentRunTestTime.Add(-time.Hour)}, limited)

	empty, err := repository.StartedByUserSince(t.Context(), bson.NewObjectID().Hex(), since, 10)
	require.NoError(t, err)
	assert.Empty(t, empty)

	_, err = repository.StartedByUserSince(t.Context(), userID, since, 0)
	require.ErrorIs(t, err, domain.ErrInvalidInput)
}
