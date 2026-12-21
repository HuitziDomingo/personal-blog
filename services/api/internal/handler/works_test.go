package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

const (
	testWorkID   = "6765a1b2c3d4e5f6a7b8c9d0"
	testWorkSlug = "santo-sazon"
)

var testWorkTime = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func newTestWork() *domain.Work {
	publishedAt := testWorkTime.Add(time.Hour)

	return &domain.Work{
		ID:          testWorkID,
		Slug:        testWorkSlug,
		Client:      "Santo Sazón",
		Role:        "Full-stack",
		StartDate:   "2025-01",
		Stack:       []string{"go", "angular"},
		Links:       []domain.WorkLink{{Label: "Web", Href: "https://santosazon.example"}},
		Cover:       &domain.WorkCover{URL: "https://storage.example/works/a.png", AltES: "Portada", AltEN: "Cover"},
		Status:      domain.WorkStatusPublished,
		Order:       2,
		ES:          domain.WorkLocale{Title: "Santo Sazón", Summary: "Resumen", Content: "# Hola\n\n<script>alert(1)</script>"},
		EN:          domain.WorkLocale{Title: "Santo Sazón", Heading: "Santo Sazón ordering", Summary: "Summary", Content: "# Hello"},
		PublishedAt: &publishedAt,
		CreatedAt:   testWorkTime,
		UpdatedAt:   testWorkTime.Add(2 * time.Hour),
	}
}

// fakeWorks simula el service: conoce un solo trabajo, registra lo que recibe
// y devuelve err si está fijado.
type fakeWorks struct {
	mu sync.Mutex

	work *domain.Work
	err  error

	input       service.WorkInput
	updatedID   string
	unpublished []string
	order       []string
}

func newFakeWorks() *fakeWorks {
	return &fakeWorks{work: newTestWork()}
}

func (f *fakeWorks) find(id string) (*domain.Work, error) {
	if f.err != nil {
		return nil, f.err
	}

	if id != f.work.ID {
		return nil, domain.ErrNotFound
	}

	return f.work, nil
}

func (f *fakeWorks) Create(_ context.Context, input service.WorkInput) (*domain.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.input = input
	if f.err != nil {
		return nil, f.err
	}

	return f.work, nil
}

func (f *fakeWorks) Update(_ context.Context, id string, input service.WorkInput) (*domain.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.input, f.updatedID = input, id

	return f.find(id)
}

func (f *fakeWorks) Unpublish(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, err := f.find(id); err != nil {
		return err
	}

	f.unpublished = append(f.unpublished, id)

	return nil
}

func (f *fakeWorks) Get(_ context.Context, id string) (*domain.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.find(id)
}

func (f *fakeWorks) List(context.Context) ([]*domain.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return nil, f.err
	}

	return []*domain.Work{f.work}, nil
}

func (f *fakeWorks) Reorder(_ context.Context, ids []string) ([]*domain.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.order = ids
	if f.err != nil {
		return nil, f.err
	}

	return []*domain.Work{f.work}, nil
}

func (f *fakeWorks) GetPublished(_ context.Context, slug string) (*domain.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return nil, f.err
	}

	if slug != f.work.Slug {
		return nil, domain.ErrNotFound
	}

	return f.work, nil
}

func (f *fakeWorks) ListPublished(context.Context) ([]*domain.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return nil, f.err
	}

	return []*domain.Work{f.work}, nil
}

func worksRouter(t *testing.T, works *fakeWorks) *gin.Engine {
	t.Helper()

	cfg := testRouterConfig()
	cfg.Works = works
	cfg.MaxBodyBytes = 64 * 1024

	return newTestRouterWith(t, cfg)
}

const wantWorkJSON = `{
	"id": "6765a1b2c3d4e5f6a7b8c9d0",
	"slug": "santo-sazon",
	"client": "Santo Sazón",
	"role": "Full-stack",
	"startDate": "2025-01",
	"stack": ["go", "angular"],
	"links": [{"label": "Web", "href": "https://santosazon.example"}],
	"cover": {"url": "https://storage.example/works/a.png", "alt": {"es": "Portada", "en": "Cover"}},
	"status": "published",
	"order": 2,
	"publishedAt": "2026-12-20T11:00:00Z",
	"createdAt": "2026-12-20T10:00:00Z",
	"updatedAt": "2026-12-20T12:00:00Z",
	"es": {"title": "Santo Sazón", "heading": "", "summary": "Resumen", "content": "# Hola\n\n<script>alert(1)</script>"},
	"en": {"title": "Santo Sazón", "heading": "Santo Sazón ordering", "summary": "Summary", "content": "# Hello"}
}`

// wantPublicWorkJSON no tiene id, status, order ni createdAt (ADR-041, punto 6).
const wantPublicWorkJSON = `{
	"slug": "santo-sazon",
	"client": "Santo Sazón",
	"role": "Full-stack",
	"startDate": "2025-01",
	"stack": ["go", "angular"],
	"links": [{"label": "Web", "href": "https://santosazon.example"}],
	"cover": {"url": "https://storage.example/works/a.png", "alt": {"es": "Portada", "en": "Cover"}},
	"publishedAt": "2026-12-20T11:00:00Z",
	"updatedAt": "2026-12-20T12:00:00Z",
	"es": {"title": "Santo Sazón", "heading": "", "summary": "Resumen", "content": "# Hola\n\n<script>alert(1)</script>"},
	"en": {"title": "Santo Sazón", "heading": "Santo Sazón ordering", "summary": "Summary", "content": "# Hello"}
}`

const wantPublicWorkListJSON = `{"items": [{
	"slug": "santo-sazon",
	"client": "Santo Sazón",
	"role": "Full-stack",
	"startDate": "2025-01",
	"stack": ["go", "angular"],
	"links": [{"label": "Web", "href": "https://santosazon.example"}],
	"cover": {"url": "https://storage.example/works/a.png", "alt": {"es": "Portada", "en": "Cover"}},
	"publishedAt": "2026-12-20T11:00:00Z",
	"updatedAt": "2026-12-20T12:00:00Z",
	"es": {"title": "Santo Sazón", "heading": "", "summary": "Resumen"},
	"en": {"title": "Santo Sazón", "heading": "Santo Sazón ordering", "summary": "Summary"}
}]}`

const workBody = `{
	"slug": "santo-sazon",
	"client": "Santo Sazón",
	"role": "Full-stack",
	"startDate": "2025-01",
	"endDate": "2025-06",
	"stack": ["Go"],
	"links": [{"label": "Web", "href": "https://santosazon.example"}],
	"cover": {"url": "https://storage.example/works/a.png", "alt": {"es": "Portada", "en": "Cover"}},
	"status": "published",
	"es": {"title": "Santo Sazón", "summary": "Resumen", "content": "# Hola"},
	"en": {"title": "Santo Sazón", "heading": "H", "summary": "Summary", "content": "# Hello"}
}`

var wantWorkInput = service.WorkInput{
	Slug: "santo-sazon", Client: "Santo Sazón", Role: "Full-stack", StartDate: "2025-01", EndDate: "2025-06",
	Stack:  []string{"Go"},
	Links:  []domain.WorkLink{{Label: "Web", Href: "https://santosazon.example"}},
	Cover:  &domain.WorkCover{URL: "https://storage.example/works/a.png", AltES: "Portada", AltEN: "Cover"},
	Status: domain.WorkStatusPublished,
	ES:     domain.WorkLocale{Title: "Santo Sazón", Summary: "Resumen", Content: "# Hola"},
	EN:     domain.WorkLocale{Title: "Santo Sazón", Heading: "H", Summary: "Summary", Content: "# Hello"},
}

func TestPublicWorks(t *testing.T) {
	router := worksRouter(t, newFakeWorks())

	list := get(router, "/api/v1/works")
	require.Equal(t, http.StatusOK, list.Code)
	assert.JSONEq(t, wantPublicWorkListJSON, list.Body.String())

	found := get(router, "/api/v1/works/"+testWorkSlug)
	require.Equal(t, http.StatusOK, found.Code)
	assert.JSONEq(t, wantPublicWorkJSON, found.Body.String(), "el Markdown sale tal cual: la web lo sanitiza")
	assert.NotContains(t, found.Body.String(), testWorkID, "sin el id interno")

	requireProblem(t, get(router, "/api/v1/works/no-existe"), http.StatusNotFound)

	problem := requireProblem(t, get(router, "/api/v1/works/Not_A_Slug"), http.StatusBadRequest)
	assert.Contains(t, *problem.Detail, "slug:")
}

func TestAdminWorks(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		response := send(worksRouter(t, newFakeWorks()), http.MethodGet, "/api/v1/admin/works", "", adminSession())

		require.Equal(t, http.StatusOK, response.Code)
		assert.JSONEq(t, `{"items":[`+wantWorkJSON+`]}`, response.Body.String())
		assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	})

	t.Run("create", func(t *testing.T) {
		works := newFakeWorks()

		response := send(worksRouter(t, works), http.MethodPost, "/api/v1/admin/works", workBody, adminSession())

		require.Equal(t, http.StatusCreated, response.Code)
		assert.JSONEq(t, wantWorkJSON, response.Body.String())
		assert.Equal(t, wantWorkInput, works.input)
	})

	t.Run("create a minimal draft", func(t *testing.T) {
		works := newFakeWorks()

		response := send(worksRouter(t, works), http.MethodPost, "/api/v1/admin/works",
			`{"slug":"borrador","status":"draft","es":{"title":"Borrador"}}`, adminSession())

		require.Equal(t, http.StatusCreated, response.Code)
		assert.Equal(t, service.WorkInput{Slug: "borrador", Status: domain.WorkStatusDraft, ES: domain.WorkLocale{Title: "Borrador"}}, works.input)
	})

	t.Run("get", func(t *testing.T) {
		router := worksRouter(t, newFakeWorks())

		response := send(router, http.MethodGet, "/api/v1/admin/works/"+testWorkID, "", adminSession())
		require.Equal(t, http.StatusOK, response.Code)
		assert.JSONEq(t, wantWorkJSON, response.Body.String())

		requireProblem(t, send(router, http.MethodGet, "/api/v1/admin/works/"+strings.Repeat("0", 24), "", adminSession()), http.StatusNotFound)
	})

	t.Run("update", func(t *testing.T) {
		works := newFakeWorks()

		response := send(worksRouter(t, works), http.MethodPut, "/api/v1/admin/works/"+testWorkID, workBody, adminSession())

		require.Equal(t, http.StatusOK, response.Code)
		assert.Equal(t, testWorkID, works.updatedID)
		assert.Equal(t, wantWorkInput, works.input)
	})

	t.Run("delete unpublishes", func(t *testing.T) {
		works := newFakeWorks()

		response := send(worksRouter(t, works), http.MethodDelete, "/api/v1/admin/works/"+testWorkID, "", adminSession())

		require.Equal(t, http.StatusNoContent, response.Code)
		assert.Equal(t, []string{testWorkID}, works.unpublished)
	})

	t.Run("reorder does not collide with the id route", func(t *testing.T) {
		works := newFakeWorks()
		other := strings.Repeat("a", 24)

		response := send(worksRouter(t, works), http.MethodPut, "/api/v1/admin/works/order",
			`{"ids":["`+other+`","`+testWorkID+`"]}`, adminSession())

		require.Equal(t, http.StatusOK, response.Code)
		assert.Equal(t, []string{other, testWorkID}, works.order)
		assert.Empty(t, works.updatedID, "no llegó a updateWork")
	})
}

func TestAdminWorksRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
		detail string
	}{
		{name: "id that is not an ObjectID", method: http.MethodGet, path: "/api/v1/admin/works/nope", detail: "id:"},
		{name: "missing es", method: http.MethodPost, path: "/api/v1/admin/works", body: `{"slug":"a","status":"draft"}`, detail: `property "es" is missing`},
		{name: "archived status", method: http.MethodPost, path: "/api/v1/admin/works", body: `{"slug":"a","status":"archived","es":{"title":"A"}}`, detail: "status:"},
		{name: "bad month", method: http.MethodPost, path: "/api/v1/admin/works", body: `{"slug":"a","status":"draft","startDate":"2025-13","es":{"title":"A"}}`, detail: "startDate:"},
		{name: "too many links", method: http.MethodPost, path: "/api/v1/admin/works", body: `{"slug":"a","status":"draft","es":{"title":"A"},"links":[` +
			strings.TrimSuffix(strings.Repeat(`{"label":"l","href":"https://a.example"},`, 6), ",") + `]}`, detail: "links:"},
		{name: "summary too long", method: http.MethodPost, path: "/api/v1/admin/works", body: `{"slug":"a","status":"draft","es":{"title":"A","summary":"` + strings.Repeat("s", 301) + `"}}`, detail: "summary:"},
		{name: "repeated ids", method: http.MethodPut, path: "/api/v1/admin/works/order", body: `{"ids":["` + testWorkID + `","` + testWorkID + `"]}`, detail: "ids:"},
		{name: "empty order", method: http.MethodPut, path: "/api/v1/admin/works/order", body: `{"ids":[]}`, detail: "ids:"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			works := newFakeWorks()

			problem := requireProblem(t, send(worksRouter(t, works), tt.method, tt.path, tt.body, adminSession()), http.StatusBadRequest)
			assert.Contains(t, *problem.Detail, tt.detail)
			assert.Empty(t, works.input.Slug, "el handler no se llamó")
			assert.Nil(t, works.order)
		})
	}
}

func TestAdminWorksRequireAnAdmin(t *testing.T) {
	item := "/api/v1/admin/works/" + testWorkID

	operations := []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodGet, path: "/api/v1/admin/works"},
		{method: http.MethodPost, path: "/api/v1/admin/works", body: workBody},
		{method: http.MethodPut, path: "/api/v1/admin/works/order", body: `{"ids":["` + testWorkID + `"]}`},
		{method: http.MethodGet, path: item},
		{method: http.MethodPut, path: item, body: workBody},
		{method: http.MethodDelete, path: item},
	}

	sessions := []struct {
		name    string
		cookies map[string]string
		status  int
	}{
		{name: "without session", status: http.StatusUnauthorized},
		{name: "forged session", cookies: withCookies(accessCookie("forged")), status: http.StatusUnauthorized},
		{name: "not an admin", cookies: withCookies(accessCookie(editorAccessToken)), status: http.StatusForbidden},
	}

	for _, operation := range operations {
		for _, session := range sessions {
			t.Run(operation.method+" "+operation.path+" "+session.name, func(t *testing.T) {
				works := newFakeWorks()

				requireProblem(t, send(worksRouter(t, works), operation.method, operation.path, operation.body, session.cookies), session.status)
				assert.Empty(t, works.input.Slug)
				assert.Empty(t, works.unpublished)
				assert.Nil(t, works.order)
			})
		}
	}
}

func TestWorkDomainErrors(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		method string
		path   string
		status int
		detail string
	}{
		{name: "duplicate slug", err: domain.ErrDuplicateSlug, method: http.MethodPost, path: "/api/v1/admin/works", status: http.StatusConflict, detail: detailDuplicateSlug},
		{name: "slug locked", err: domain.ErrWorkSlugLocked, method: http.MethodPut, path: "/api/v1/admin/works/" + testWorkID, status: http.StatusConflict, detail: domain.ErrWorkSlugLocked.Error()},
		{name: "incomplete", err: domain.ErrWorkIncomplete, method: http.MethodPut, path: "/api/v1/admin/works/" + testWorkID, status: http.StatusBadRequest, detail: domain.ErrWorkIncomplete.Error()},
		{name: "mailto link", err: domain.ErrInvalidWorkURL, method: http.MethodPost, path: "/api/v1/admin/works", status: http.StatusBadRequest, detail: domain.ErrInvalidWorkURL.Error()},
		{name: "dates", err: domain.ErrInvalidWorkDates, method: http.MethodPost, path: "/api/v1/admin/works", status: http.StatusBadRequest, detail: domain.ErrInvalidWorkDates.Error()},
		{name: "too many", err: domain.ErrTooManyWorks, method: http.MethodPost, path: "/api/v1/admin/works", status: http.StatusBadRequest, detail: domain.ErrTooManyWorks.Error()},
		{name: "invalid", err: domain.ErrInvalidWork, method: http.MethodPost, path: "/api/v1/admin/works", status: http.StatusBadRequest, detail: domain.ErrInvalidWork.Error()},
		{name: "order mismatch", err: domain.ErrInvalidWorkOrder, method: http.MethodPut, path: "/api/v1/admin/works/order", status: http.StatusBadRequest, detail: domain.ErrInvalidWorkOrder.Error()},
		{name: "failure hides the cause", err: errors.New("mongo: secret connection string"), method: http.MethodGet, path: "/api/v1/works/" + testWorkSlug, status: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			works := newFakeWorks()
			// Envuelto, como lo devuelve el service: detail es solo el
			// mensaje del dominio.
			works.err = errors.Join(errors.New("internal context"), tt.err)

			body := ""
			switch {
			case strings.HasSuffix(tt.path, "/order"):
				body = `{"ids":["` + testWorkID + `"]}`
			case tt.method != http.MethodGet:
				body = workBody
			}

			response := send(worksRouter(t, works), tt.method, tt.path, body, adminSession())

			problem := requireProblem(t, response, tt.status)
			if tt.detail != "" {
				assert.Equal(t, tt.detail, *problem.Detail)
			}

			assert.NotContains(t, response.Body.String(), "secret")
			assert.NotContains(t, response.Body.String(), "internal context")
		})
	}
}

func TestDraftWorkHasNullPublishedAt(t *testing.T) {
	works := newFakeWorks()
	works.work.Status = domain.WorkStatusDraft
	works.work.PublishedAt = nil
	works.work.StartDate = ""

	response := send(worksRouter(t, works), http.MethodGet, "/api/v1/admin/works/"+testWorkID, "", adminSession())
	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `"publishedAt":null`)
	assert.NotContains(t, response.Body.String(), `"startDate"`, "una fecha sin fijar no se envía")
}
