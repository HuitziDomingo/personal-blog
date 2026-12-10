package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

const (
	agentRunsPath  = "/api/v1/admin/posts/" + testPostID + "/agent-runs"
	testAgentRunID = "6750a1b2c3d4e5f6a7b8c9d0"
	agentRunPath   = agentRunsPath + "/" + testAgentRunID
	agentDraftBody = `{"title":"Hola","excerpt":"Corto.","tags":["go"],"content":"# Hola\n\nBorrador."}`
)

// fakeAgent es el service del agente para los tests del handler (ADR-015).
type fakeAgent struct {
	mu sync.Mutex

	run  domain.AgentRun
	runs []*domain.AgentRun
	err  error
	wait time.Duration

	launches []agentLaunch
	gets     [][2]string
	lists    []agentList
}

type agentLaunch struct {
	userID, postID string
	draft          domain.AgentDraft
}

type agentList struct {
	postID string
	limit  int
}

func (f *fakeAgent) Launch(_ context.Context, userID, postID string, draft domain.AgentDraft) (domain.AgentRun, error) {
	time.Sleep(f.wait)

	f.mu.Lock()
	defer f.mu.Unlock()

	f.launches = append(f.launches, agentLaunch{userID: userID, postID: postID, draft: draft})
	if f.err != nil {
		return domain.AgentRun{}, f.err
	}

	return f.run, nil
}

func (f *fakeAgent) Get(_ context.Context, postID, runID string) (*domain.AgentRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.gets = append(f.gets, [2]string{postID, runID})
	if f.err != nil {
		return nil, f.err
	}

	run := f.run

	return &run, nil
}

func (f *fakeAgent) List(_ context.Context, postID string, limit int) ([]*domain.AgentRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.lists = append(f.lists, agentList{postID: postID, limit: limit})

	return f.runs, f.err
}

func (f *fakeAgent) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.launches) + len(f.gets) + len(f.lists)
}

func agentRouter(t *testing.T, agent *fakeAgent) *gin.Engine {
	t.Helper()

	cfg := testRouterConfig()
	cfg.Agent = agent
	cfg.MaxBodyBytes = 1 << 20

	return newTestRouterWith(t, cfg)
}

var (
	testRunStart = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

	testRunBudget = domain.AgentBudget{
		MaxTurns: 8, MaxToolCalls: 12, MaxInputTokens: 120_000, MaxOutputTokens: 16_000,
		MaxDuration: 120 * time.Second, MaxToolResultBytes: 8192,
	}
)

func doneAgentRun() domain.AgentRun {
	return domain.AgentRun{
		ID:     testAgentRunID,
		PostID: testPostID,
		UserID: testUser.ID,
		Status: domain.AgentRunDone,
		Model:  "gemini-test",
		Budget: testRunBudget,
		Usage:  domain.AgentUsage{Turns: 2, ToolCalls: 1, InputTokens: 3000, OutputTokens: 400, Duration: 4500 * time.Millisecond},
		Steps: []domain.AgentStep{
			{Number: 1, Kind: domain.AgentStepModel, Model: "gemini-test", Decision: "Busco relacionados.", FunctionCalls: 1, InputTokens: 1000, OutputTokens: 100, Duration: 2 * time.Second},
			{Number: 2, Kind: domain.AgentStepTool, Tool: "find_related_posts", Args: `{"query":"MCP"}`, Result: "1 posts: mcp-en-go", ResultBytes: 120, Duration: 50 * time.Millisecond},
			{Number: 3, Kind: domain.AgentStepModel, Model: "gemini-test", InputTokens: 2000, OutputTokens: 300, Duration: 2 * time.Second},
		},
		Summary: "Un enlace.",
		Suggestions: []domain.AgentSuggestion{
			{Kind: domain.AgentSuggestionInternalLink, Reason: "Tema cercano.", Slug: "mcp-en-go", AnchorText: "MCP"},
		},
		Discarded: []domain.AgentDiscarded{
			{Suggestion: domain.AgentSuggestion{Kind: domain.AgentSuggestionStyleSEO, Reason: "Más corto.", Before: "no existe", After: "x"}, Reason: "before is not in the draft"},
		},
		StartedAt:  testRunStart,
		FinishedAt: testRunStart.Add(4500 * time.Millisecond),
		ExpiresAt:  testRunStart.Add(domain.AgentRunRetention),
	}
}

const wantDoneAgentRunJSON = `{
	"id": "6750a1b2c3d4e5f6a7b8c9d0",
	"postId": "6730f1a2b3c4d5e6f7a8b9c0",
	"status": "done",
	"model": "gemini-test",
	"budget": {"maxTurns": 8, "maxToolCalls": 12, "maxInputTokens": 120000, "maxOutputTokens": 16000, "maxDurationMs": 120000, "maxToolResultBytes": 8192},
	"usage": {"turns": 2, "toolCalls": 1, "inputTokens": 3000, "outputTokens": 400, "durationMs": 4500},
	"summary": "Un enlace.",
	"steps": [
		{"number": 1, "kind": "model", "model": "gemini-test", "closing": false, "decision": "Busco relacionados.", "functionCalls": 1, "inputTokens": 1000, "outputTokens": 100, "durationMs": 2000},
		{"number": 2, "kind": "tool", "tool": "find_related_posts", "args": "{\"query\":\"MCP\"}", "result": "1 posts: mcp-en-go", "resultBytes": 120, "truncated": false, "durationMs": 50},
		{"number": 3, "kind": "model", "model": "gemini-test", "closing": false, "functionCalls": 0, "inputTokens": 2000, "outputTokens": 300, "durationMs": 2000}
	],
	"suggestions": [{"kind": "internal_link", "reason": "Tema cercano.", "slug": "mcp-en-go", "anchorText": "MCP"}],
	"discarded": [{"suggestion": {"kind": "style_seo", "reason": "Más corto.", "before": "no existe", "after": "x"}, "reason": "before is not in the draft"}],
	"startedAt": "2026-12-09T10:00:00Z",
	"finishedAt": "2026-12-09T10:00:04.5Z",
	"expiresAt": "2027-01-08T10:00:00Z"
}`

// Un paso de herramienta solo lleva tokens si la herramienta llamó a Gemini
// por dentro (propose_cover_idea; ADR-035, punto 4).
func TestAgentToolStepTokens(t *testing.T) {
	withTokens := toAgentStep(domain.AgentStep{Number: 2, Kind: domain.AgentStepTool, Tool: "propose_cover_idea", InputTokens: 1200, OutputTokens: 350})
	require.NotNil(t, withTokens.InputTokens)
	require.NotNil(t, withTokens.OutputTokens)
	assert.Equal(t, 1200, *withTokens.InputTokens)
	assert.Equal(t, 350, *withTokens.OutputTokens)

	withoutTokens := toAgentStep(domain.AgentStep{Number: 2, Kind: domain.AgentStepTool, Tool: "get_post"})
	assert.Nil(t, withoutTokens.InputTokens)
	assert.Nil(t, withoutTokens.OutputTokens)
}

func TestLaunchAgentRun(t *testing.T) {
	agent := &fakeAgent{run: doneAgentRun()}

	response := send(agentRouter(t, agent), http.MethodPost, agentRunsPath, agentDraftBody, withOrigin(adminSession(), testOrigin))

	require.Equal(t, http.StatusCreated, response.Code)
	assert.JSONEq(t, wantDoneAgentRunJSON, response.Body.String())
	assert.Equal(t, []agentLaunch{{
		userID: testUser.ID,
		postID: testPostID,
		draft:  domain.AgentDraft{Title: "Hola", Excerpt: "Corto.", Tags: []string{"go"}, Content: "# Hola\n\nBorrador."},
	}}, agent.launches)
}

// Gemini a mitad del ciclo no es un error HTTP: la ejecución guardada vuelve
// con su estado, su traza y, con 429, cuándo volver a intentar (ADR-035,
// punto 6).
func TestLaunchAgentRunReturnsProviderOutcomesAsRunStates(t *testing.T) {
	for name, tt := range map[string]struct {
		run  func(domain.AgentRun) domain.AgentRun
		want string
	}{
		"provider_unavailable": {
			run: func(run domain.AgentRun) domain.AgentRun {
				run.Status = domain.AgentRunProviderUnavailable
				return run
			},
			want: `"status":"provider_unavailable"`,
		},
		"quota_exhausted": {
			run: func(run domain.AgentRun) domain.AgentRun {
				run.Status = domain.AgentRunQuotaExhausted
				run.RetryAfter = 6500 * time.Millisecond
				return run
			},
			want: `"retryAfterSeconds":7`,
		},
		"cut": {
			run: func(run domain.AgentRun) domain.AgentRun {
				run.Status = domain.AgentRunCut
				run.CutReason = domain.AgentCutTurns
				return run
			},
			want: `"cutReason":"turns"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			agent := &fakeAgent{run: tt.run(doneAgentRun())}

			response := send(agentRouter(t, agent), http.MethodPost, agentRunsPath, agentDraftBody, adminSession())

			require.Equal(t, http.StatusCreated, response.Code)
			assert.Contains(t, response.Body.String(), `"status":"`+name+`"`)
			assert.Contains(t, response.Body.String(), tt.want)
			assert.Contains(t, response.Body.String(), `"steps":[{`, "the trace comes back")
			assert.Empty(t, response.Header().Get("Retry-After"), "a 201 carries no Retry-After")
		})
	}
}

func TestGetAgentRun(t *testing.T) {
	agent := &fakeAgent{run: doneAgentRun()}

	response := send(agentRouter(t, agent), http.MethodGet, agentRunPath, "", adminSession())

	require.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, wantDoneAgentRunJSON, response.Body.String())
	assert.Equal(t, [][2]string{{testPostID, testAgentRunID}}, agent.gets)
}

func TestGetAgentRunOmitsWhatARunningRunDoesNotHaveYet(t *testing.T) {
	run := domain.AgentRun{
		ID: testAgentRunID, PostID: testPostID, Status: domain.AgentRunRunning, Model: "gemini-test",
		Budget: testRunBudget, StartedAt: testRunStart, ExpiresAt: testRunStart.Add(domain.AgentRunRetention),
	}
	agent := &fakeAgent{run: run}

	response := send(agentRouter(t, agent), http.MethodGet, agentRunPath, "", adminSession())

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `"status":"running"`)
	assert.Contains(t, body, `"steps":[]`)
	assert.Contains(t, body, `"suggestions":[]`)
	assert.Contains(t, body, `"discarded":[]`)
	for _, field := range []string{"finishedAt", "cutReason", "retryAfterSeconds", "summary"} {
		assert.NotContains(t, body, `"`+field+`"`)
	}
}

func TestListAgentRuns(t *testing.T) {
	quota := doneAgentRun()
	quota.ID = "6750a1b2c3d4e5f6a7b8c9d1"
	quota.Status = domain.AgentRunQuotaExhausted
	quota.Steps = nil
	quota.Suggestions = nil
	quota.RetryAfter = 30 * time.Second
	done := doneAgentRun()
	done.Steps = nil
	agent := &fakeAgent{runs: []*domain.AgentRun{&quota, &done}}

	response := send(agentRouter(t, agent), http.MethodGet, agentRunsPath+"?limit=5", "", adminSession())

	require.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"items": [
		{
			"id": "6750a1b2c3d4e5f6a7b8c9d1", "postId": "6730f1a2b3c4d5e6f7a8b9c0", "status": "quota_exhausted", "model": "gemini-test",
			"budget": {"maxTurns": 8, "maxToolCalls": 12, "maxInputTokens": 120000, "maxOutputTokens": 16000, "maxDurationMs": 120000, "maxToolResultBytes": 8192},
			"usage": {"turns": 2, "toolCalls": 1, "inputTokens": 3000, "outputTokens": 400, "durationMs": 4500},
			"suggestionCount": 0, "retryAfterSeconds": 30,
			"startedAt": "2026-12-09T10:00:00Z", "finishedAt": "2026-12-09T10:00:04.5Z", "expiresAt": "2027-01-08T10:00:00Z"
		},
		{
			"id": "6750a1b2c3d4e5f6a7b8c9d0", "postId": "6730f1a2b3c4d5e6f7a8b9c0", "status": "done", "model": "gemini-test",
			"budget": {"maxTurns": 8, "maxToolCalls": 12, "maxInputTokens": 120000, "maxOutputTokens": 16000, "maxDurationMs": 120000, "maxToolResultBytes": 8192},
			"usage": {"turns": 2, "toolCalls": 1, "inputTokens": 3000, "outputTokens": 400, "durationMs": 4500},
			"suggestionCount": 1,
			"startedAt": "2026-12-09T10:00:00Z", "finishedAt": "2026-12-09T10:00:04.5Z", "expiresAt": "2027-01-08T10:00:00Z"
		}
	]}`, response.Body.String())
	assert.Equal(t, []agentList{{postID: testPostID, limit: 5}}, agent.lists)
}

// El validador del contrato aplica el default de limit antes del handler.
func TestListAgentRunsWithoutLimitUsesTheContractDefault(t *testing.T) {
	agent := &fakeAgent{}

	response := send(agentRouter(t, agent), http.MethodGet, agentRunsPath, "", adminSession())

	require.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"items":[]}`, response.Body.String())
	assert.Equal(t, []agentList{{postID: testPostID, limit: 10}}, agent.lists)
}

func TestAgentRoutesRequireAnAdminSession(t *testing.T) {
	requests := []struct{ method, path, body string }{
		{http.MethodPost, agentRunsPath, agentDraftBody},
		{http.MethodGet, agentRunsPath, ""},
		{http.MethodGet, agentRunPath, ""},
	}

	for _, request := range requests {
		for name, tt := range map[string]struct {
			headers map[string]string
			status  int
		}{
			"sin sesión":     {status: http.StatusUnauthorized},
			"no es admin":    {headers: withCookies(accessCookie(editorAccessToken)), status: http.StatusForbidden},
			"Origin ajeno":   {headers: withOrigin(adminSession(), "https://evil.example"), status: http.StatusForbidden},
			"sesión forjada": {headers: withCookies(accessCookie("forged")), status: http.StatusUnauthorized},
		} {
			if name == "Origin ajeno" && request.method == http.MethodGet {
				// La comprobación de Origin solo protege los métodos que
				// cambian estado (ADR-010); leer no cambia nada.
				continue
			}

			t.Run(request.method+" "+request.path+" "+name, func(t *testing.T) {
				agent := &fakeAgent{run: doneAgentRun()}

				response := send(agentRouter(t, agent), request.method, request.path, request.body, tt.headers)

				requireProblem(t, response, tt.status)
				assert.Zero(t, agent.calls(), "nothing reaches the agent")
			})
		}
	}
}

func TestLaunchAgentRunRejectsInvalidDrafts(t *testing.T) {
	for name, body := range map[string]string{
		"sin contenido":    `{"title":"Hola","content":""}`,
		"sin title":        `{"content":"Texto"}`,
		"contenido largo":  fmt.Sprintf(`{"title":"","content":%q}`, strings.Repeat("a", 50001)),
		"título largo":     fmt.Sprintf(`{"title":%q,"content":"Texto"}`, strings.Repeat("a", 201)),
		"extracto largo":   fmt.Sprintf(`{"title":"","excerpt":%q,"content":"Texto"}`, strings.Repeat("a", 501)),
		"demasiados tags":  fmt.Sprintf(`{"title":"","tags":[%s"x"],"content":"Texto"}`, strings.Repeat(`"x",`, 20)),
		"no es un objeto":  `[]`,
		"tag vacío":        `{"title":"","tags":[""],"content":"Texto"}`,
		"contenido no str": `{"title":"","content":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			agent := &fakeAgent{run: doneAgentRun()}

			response := send(agentRouter(t, agent), http.MethodPost, agentRunsPath, body, adminSession())

			requireProblem(t, response, http.StatusBadRequest)
			assert.Empty(t, agent.launches)
		})
	}
}

func TestAgentRoutesRejectInvalidParameters(t *testing.T) {
	for name, path := range map[string]string{
		"limit cero":        agentRunsPath + "?limit=0",
		"limit de más":      agentRunsPath + "?limit=51",
		"limit no numérico": agentRunsPath + "?limit=all",
		"runId largo":       agentRunsPath + "/" + strings.Repeat("a", 25),
	} {
		t.Run(name, func(t *testing.T) {
			agent := &fakeAgent{}

			response := send(agentRouter(t, agent), http.MethodGet, path, "", adminSession())

			requireProblem(t, response, http.StatusBadRequest)
			assert.Zero(t, agent.calls())
		})
	}
}

func TestAgentErrorsAreProblems(t *testing.T) {
	requests := []struct{ method, path, body string }{
		{http.MethodPost, agentRunsPath, agentDraftBody},
		{http.MethodGet, agentRunsPath, ""},
		{http.MethodGet, agentRunPath, ""},
	}

	for _, tt := range []struct {
		name   string
		err    error
		status int
		detail string
	}{
		// Apagado (AGENT_ENABLED=false): 503 en las tres rutas.
		{"apagado", domain.ErrAgentDisabled, http.StatusServiceUnavailable, "editorial agent is disabled"},
		// Un post que no existe, o una ejecución de otro post: 404.
		{"no existe", fmt.Errorf("get agent run: %w", domain.ErrNotFound), http.StatusNotFound, ""},
		// Una ejecución que ni siquiera se pudo guardar: 500 sin la causa.
		{"sin guardar", errors.New("launch agent run: create run: connection refused"), http.StatusInternalServerError, ""},
	} {
		for _, request := range requests {
			t.Run(tt.name+" "+request.method+" "+request.path, func(t *testing.T) {
				agent := &fakeAgent{err: tt.err}

				response := send(agentRouter(t, agent), request.method, request.path, request.body, adminSession())

				problem := requireProblem(t, response, tt.status)
				assert.Equal(t, tt.detail, deref(problem.Detail))
				assert.NotContains(t, response.Body.String(), "connection refused")
			})
		}
	}
}

func TestNewRouterRequiresAnAgent(t *testing.T) {
	cfg := testRouterConfig()
	cfg.Agent = nil

	spec, err := LoadSpec(t.Context())
	require.NoError(t, err)

	_, err = NewRouter(&fakePinger{}, spec, cfg)
	require.EqualError(t, err, "router needs an agent")
}

// Lanzar el agente tiene su propio límite por usuario (ADR-035, punto 4): 2
// por minuto en memoria y 20 por día contados en agent_runs. Leer las
// ejecuciones no los gasta.
func TestLaunchAgentRunHasItsOwnBuckets(t *testing.T) {
	t.Run("por minuto", func(t *testing.T) {
		agent := &fakeAgent{run: doneAgentRun()}
		cfg := testRouterConfig()
		cfg.Agent = agent
		cfg.RateLimits.Agent = RateLimit{PerMinute: 2, Burst: 2}
		router := newTestRouterWith(t, cfg)

		for range 2 {
			assert.Equal(t, http.StatusCreated, send(router, http.MethodPost, agentRunsPath, agentDraftBody, adminSession()).Code)
		}

		response := send(router, http.MethodPost, agentRunsPath, agentDraftBody, adminSession())
		requireProblem(t, response, http.StatusTooManyRequests)
		assert.Equal(t, "30", response.Header().Get("Retry-After"))
		assert.Len(t, agent.launches, 2, "the rejected launch never reaches the agent")

		assert.Equal(t, http.StatusOK, send(router, http.MethodGet, agentRunsPath, "", adminSession()).Code, "listing does not spend the bucket")
		assert.Equal(t, http.StatusOK, send(router, http.MethodGet, agentRunPath, "", adminSession()).Code, "nor does reading a run")
		assert.Equal(t, http.StatusOK, send(router, http.MethodPost, "/api/v1/admin/assistant/suggest-cover", draftBody, adminSession()).Code,
			"nor does the assistant")
		assert.Equal(t, http.StatusOK, send(router, http.MethodPost, coverPreviewPath, "", adminSession()).Code,
			"and the agent does not spend the cover bucket")
	})

	// El tope diario lo cuenta el service en agent_runs; el handler solo
	// traduce su error a 429 con Retry-After.
	t.Run("por día", func(t *testing.T) {
		agent := &fakeAgent{err: fmt.Errorf("launch agent run: %w", &domain.AgentDailyLimitError{RetryAfter: 90*time.Minute + 500*time.Millisecond})}

		response := send(agentRouter(t, agent), http.MethodPost, agentRunsPath, agentDraftBody, adminSession())

		problem := requireProblem(t, response, http.StatusTooManyRequests)
		assert.Equal(t, "rate limit exceeded", deref(problem.Detail))
		assert.Equal(t, "5401", response.Header().Get("Retry-After"), "rounded up to whole seconds")
	})

	t.Run("por usuario", func(t *testing.T) {
		cfg := testRouterConfig()
		cfg.Agent = &fakeAgent{run: doneAgentRun()}
		cfg.RateLimits.Agent = RateLimit{PerMinute: 1, Burst: 1}
		router := newTestRouterWith(t, cfg)

		assert.Equal(t, http.StatusCreated, send(router, http.MethodPost, agentRunsPath, agentDraftBody, adminSession()).Code)
		assert.Equal(t, http.StatusTooManyRequests, send(router, http.MethodPost, agentRunsPath, agentDraftBody, adminSession()).Code)
		assert.Equal(t, http.StatusForbidden, send(router, http.MethodPost, agentRunsPath, agentDraftBody, withCookies(accessCookie(editorAccessToken))).Code,
			"another user has their own bucket (and is then rejected for not being an admin)")
	})
}

// Con un servidor real: el WriteTimeout general cortaría la respuesta de una
// ejecución; lanzar el agente lo alarga a su tiempo total (ADR-035,
// Consecuencias). Leer las ejecuciones no lo alarga.
func TestLaunchAgentRunOutlivesTheServerWriteTimeout(t *testing.T) {
	cfg := testRouterConfig()
	cfg.Agent = &fakeAgent{run: doneAgentRun(), wait: 300 * time.Millisecond}
	cfg.AgentRunTimeout = time.Second
	cfg.MaxBodyBytes = 1 << 20
	router := newTestRouterWith(t, cfg)

	server := httptest.NewUnstartedServer(router)
	server.Config.WriteTimeout = 100 * time.Millisecond
	server.Start()
	t.Cleanup(server.Close)

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+agentRunsPath, strings.NewReader(agentDraftBody))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	for name, value := range adminSession() {
		request.Header.Set(name, value)
	}

	response, err := server.Client().Do(request)
	require.NoError(t, err, "without extending the deadline, the server closes the connection")
	defer func() { _ = response.Body.Close() }()

	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, response.StatusCode)
	assert.JSONEq(t, wantDoneAgentRunJSON, string(body))
}

func TestAgentWriteDeadlineOnlyCoversTheLaunch(t *testing.T) {
	for _, tt := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, agentRunsPath, true},
		{http.MethodGet, agentRunsPath, false},
		{http.MethodGet, agentRunPath, false},
		{http.MethodPost, agentRunPath, false},
		{http.MethodPost, "/api/v1/admin/posts/" + testPostID + "/agent-runs/x/y", false},
	} {
		request := httptest.NewRequest(tt.method, tt.path, nil)
		assert.Equal(t, tt.want, isAgentLaunch(request), tt.method+" "+tt.path)
	}
}
