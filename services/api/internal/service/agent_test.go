package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// fakeAgentRunner reproduce una ejecución del orquestador (ADR-015).
type fakeAgentRunner struct {
	run domain.AgentRun
	err error

	calls []agentRunCall
}

type agentRunCall struct {
	postID, userID string
	draft          domain.AgentDraft
}

func (f *fakeAgentRunner) Run(_ context.Context, postID, userID string, draft domain.AgentDraft) (domain.AgentRun, error) {
	f.calls = append(f.calls, agentRunCall{postID: postID, userID: userID, draft: draft})

	run := f.run
	run.PostID = postID
	run.UserID = userID

	return run, f.err
}

// fakeAgentRuns guarda las ejecuciones en memoria, como agent_runs.
type fakeAgentRuns struct {
	runs map[string]*domain.AgentRun
	err  error
	// starts son los inicios que devuelve StartedByUserSince, sin filtrar:
	// el filtro es de MongoDB y lo prueba el repositorio.
	starts    []time.Time
	startsErr error

	listedPost  string
	listedLimit int
	startsQuery startsQuery
}

type startsQuery struct {
	userID string
	since  time.Time
	limit  int
}

func (f *fakeAgentRuns) StartedByUserSince(_ context.Context, userID string, since time.Time, limit int) ([]time.Time, error) {
	f.startsQuery = startsQuery{userID: userID, since: since, limit: limit}
	if f.startsErr != nil {
		return nil, f.startsErr
	}

	return f.starts[:min(limit, len(f.starts))], nil
}

func (f *fakeAgentRuns) GetByID(_ context.Context, id string) (*domain.AgentRun, error) {
	if f.err != nil {
		return nil, f.err
	}

	run, ok := f.runs[id]
	if !ok {
		return nil, domain.ErrNotFound
	}

	return run, nil
}

func (f *fakeAgentRuns) ListByPost(_ context.Context, postID string, limit int) ([]*domain.AgentRun, error) {
	f.listedPost, f.listedLimit = postID, limit
	if f.err != nil {
		return nil, f.err
	}

	var runs []*domain.AgentRun
	for _, run := range f.runs {
		if run.PostID == postID {
			runs = append(runs, run)
		}
	}

	return runs, nil
}

type agentFixture struct {
	service *AgentService
	runner  *fakeAgentRunner
	runs    *fakeAgentRuns
	postID  string
	logs    *bytes.Buffer
}

func newAgentFixture(t *testing.T) agentFixture {
	t.Helper()

	posts := newFakePostRepository()
	post := &domain.Post{Title: "Hola", Slug: "hola-mundo", Status: domain.PostStatusDraft}
	require.NoError(t, posts.Create(t.Context(), post))

	runner := &fakeAgentRunner{run: domain.AgentRun{ID: "run-1", Status: domain.AgentRunDone}}
	runs := &fakeAgentRuns{runs: map[string]*domain.AgentRun{
		"run-1":     {ID: "run-1", PostID: post.ID, Status: domain.AgentRunDone},
		"run-other": {ID: "run-other", PostID: "other-post", Status: domain.AgentRunDone},
	}}
	logs := &bytes.Buffer{}

	agent, err := NewAgentService(runner, runs, posts, testAgentRunsPerDay, func() time.Time { return testAgentNow }, slog.New(slog.NewTextHandler(logs, nil)))
	require.NoError(t, err)

	return agentFixture{service: agent, runner: runner, runs: runs, postID: post.ID, logs: logs}
}

const testAgentRunsPerDay = 3

var testAgentNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

var testAgentDraft = domain.AgentDraft{Title: "Hola", Excerpt: "Corto.", Tags: []string{"go"}, Content: "# Hola"}

func TestNewAgentServiceNeedsItsDependencies(t *testing.T) {
	_, err := NewAgentService(nil, &fakeAgentRuns{}, newFakePostRepository(), 20, time.Now, nil)
	require.Error(t, err)

	_, err = NewAgentService(&fakeAgentRunner{}, nil, newFakePostRepository(), 20, time.Now, nil)
	require.Error(t, err)

	_, err = NewAgentService(&fakeAgentRunner{}, &fakeAgentRuns{}, nil, 20, time.Now, nil)
	require.Error(t, err)

	_, err = NewAgentService(&fakeAgentRunner{}, &fakeAgentRuns{}, newFakePostRepository(), 20, nil, nil)
	require.Error(t, err)

	for _, perDay := range []int{0, domain.MaxAgentRunsPerDay + 1} {
		_, err = NewAgentService(&fakeAgentRunner{}, &fakeAgentRuns{}, newFakePostRepository(), perDay, time.Now, nil)
		require.Error(t, err, "runs per day %d", perDay)
	}
}

func TestLaunchCountsTheDailyLimitInAgentRuns(t *testing.T) {
	t.Run("debajo del tope", func(t *testing.T) {
		f := newAgentFixture(t)
		f.runs.starts = []time.Time{testAgentNow.Add(-20 * time.Hour), testAgentNow.Add(-time.Hour)}

		_, err := f.service.Launch(t.Context(), "user-1", f.postID, testAgentDraft)

		require.NoError(t, err)
		assert.Len(t, f.runner.calls, 1)
		assert.Equal(t, startsQuery{userID: "user-1", since: testAgentNow.Add(-24 * time.Hour), limit: testAgentRunsPerDay}, f.runs.startsQuery,
			"the runs of that user in the last 24 h, up to the limit")
	})

	t.Run("en el tope", func(t *testing.T) {
		f := newAgentFixture(t)
		oldest := testAgentNow.Add(-22 * time.Hour)
		f.runs.starts = []time.Time{oldest, testAgentNow.Add(-2 * time.Hour), testAgentNow.Add(-time.Minute)}

		_, err := f.service.Launch(t.Context(), "user-1", f.postID, testAgentDraft)

		var limitErr *domain.AgentDailyLimitError
		require.ErrorAs(t, err, &limitErr)
		require.ErrorIs(t, err, domain.ErrAgentDailyLimit)
		assert.Equal(t, 2*time.Hour, limitErr.RetryAfter, "until the oldest run leaves the window")
		assert.Empty(t, f.runner.calls, "Gemini is never called")
	})

	t.Run("error al contar", func(t *testing.T) {
		f := newAgentFixture(t)
		f.runs.startsErr = errors.New("connection refused")

		_, err := f.service.Launch(t.Context(), "user-1", f.postID, testAgentDraft)

		require.Error(t, err)
		require.NotErrorIs(t, err, domain.ErrAgentDailyLimit)
		assert.Empty(t, f.runner.calls, "without the count, the agent does not run")
	})

	t.Run("un post que no existe no cuenta", func(t *testing.T) {
		f := newAgentFixture(t)

		_, err := f.service.Launch(t.Context(), "user-1", "missing", testAgentDraft)

		require.ErrorIs(t, err, domain.ErrNotFound)
		assert.Equal(t, startsQuery{}, f.runs.startsQuery, "404 before reading agent_runs")
	})
}

func TestDisabledAgentTouchesNothing(t *testing.T) {
	agent := NewDisabledAgent()

	assert.False(t, agent.Enabled())

	_, err := agent.Launch(t.Context(), "user-1", "post-1", testAgentDraft)
	require.ErrorIs(t, err, domain.ErrAgentDisabled)

	_, err = agent.Get(t.Context(), "post-1", "run-1")
	require.ErrorIs(t, err, domain.ErrAgentDisabled)

	_, err = agent.List(t.Context(), "post-1", 10)
	require.ErrorIs(t, err, domain.ErrAgentDisabled)
}

func TestLaunchRunsTheAgentWithTheSavedSlug(t *testing.T) {
	f := newAgentFixture(t)

	run, err := f.service.Launch(t.Context(), "user-1", f.postID, testAgentDraft)

	require.NoError(t, err)
	assert.True(t, f.service.Enabled())
	assert.Equal(t, "run-1", run.ID)
	assert.Equal(t, f.postID, run.PostID)
	want := testAgentDraft
	want.Slug = "hola-mundo"
	assert.Equal(t, []agentRunCall{{postID: f.postID, userID: "user-1", draft: want}}, f.runner.calls)
}

func TestLaunchOnAMissingPostNeverRunsTheAgent(t *testing.T) {
	f := newAgentFixture(t)

	_, err := f.service.Launch(t.Context(), "user-1", "missing", testAgentDraft)

	require.ErrorIs(t, err, domain.ErrNotFound)
	assert.Empty(t, f.runner.calls)
}

// Una ejecución guardada que terminó con un error del proveedor no es un
// error del service: su estado lo dice (ADR-035, punto 6).
func TestLaunchReturnsRecordedRunsThatEndedWithAnError(t *testing.T) {
	for status, cause := range map[domain.AgentRunStatus]error{
		domain.AgentRunProviderUnavailable: domain.ErrProviderUnavailable,
		domain.AgentRunQuotaExhausted:      domain.ErrQuotaExhausted,
		domain.AgentRunFailed:              domain.ErrProviderRejected,
	} {
		t.Run(string(status), func(t *testing.T) {
			f := newAgentFixture(t)
			f.runner.run = domain.AgentRun{ID: "run-2", Status: status}
			f.runner.err = fmt.Errorf("agent run: %w", cause)

			run, err := f.service.Launch(t.Context(), "user-1", f.postID, testAgentDraft)

			require.NoError(t, err)
			assert.Equal(t, status, run.Status)
			assert.Contains(t, f.logs.String(), "agent run ended with an error")
			assert.Contains(t, f.logs.String(), "run_id=run-2")
		})
	}
}

func TestLaunchFailsWhenTheRunWasNotRecorded(t *testing.T) {
	f := newAgentFixture(t)
	f.runner.run = domain.AgentRun{Status: domain.AgentRunFailed}
	f.runner.err = errors.New("agent run: create run: connection refused")

	_, err := f.service.Launch(t.Context(), "user-1", f.postID, testAgentDraft)

	require.ErrorContains(t, err, "connection refused")
}

func TestLaunchFailsWhenTheRunnerReturnsNoRunAndNoError(t *testing.T) {
	f := newAgentFixture(t)
	f.runner.run = domain.AgentRun{}

	_, err := f.service.Launch(t.Context(), "user-1", f.postID, testAgentDraft)

	require.ErrorContains(t, err, "the run was not recorded")
}

func TestGetReturnsOnlyRunsOfThePost(t *testing.T) {
	f := newAgentFixture(t)

	run, err := f.service.Get(t.Context(), f.postID, "run-1")
	require.NoError(t, err)
	assert.Equal(t, "run-1", run.ID)

	_, err = f.service.Get(t.Context(), f.postID, "run-other")
	require.ErrorIs(t, err, domain.ErrNotFound, "a run of another post is not found")

	_, err = f.service.Get(t.Context(), f.postID, "missing")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestGetWrapsRepositoryErrors(t *testing.T) {
	f := newAgentFixture(t)
	f.runs.err = errors.New("database down")

	_, err := f.service.Get(t.Context(), f.postID, "run-1")

	require.ErrorContains(t, err, "get agent run: database down")
}

func TestListClampsTheLimitAndChecksThePost(t *testing.T) {
	for limit, want := range map[int]int{0: DefaultAgentRunList, -1: DefaultAgentRunList, 5: 5, 50: 50, 500: MaxAgentRunList} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			f := newAgentFixture(t)

			runs, err := f.service.List(t.Context(), f.postID, limit)

			require.NoError(t, err)
			require.Len(t, runs, 1)
			assert.Equal(t, "run-1", runs[0].ID)
			assert.Equal(t, f.postID, f.runs.listedPost)
			assert.Equal(t, want, f.runs.listedLimit)
		})
	}

	f := newAgentFixture(t)
	_, err := f.service.List(t.Context(), "missing", 10)
	require.ErrorIs(t, err, domain.ErrNotFound)
	assert.Empty(t, f.runs.listedPost, "the runs of a missing post are never read")
}
