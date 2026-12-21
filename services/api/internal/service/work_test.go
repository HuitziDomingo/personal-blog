package service

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// fakeWorkRepository guarda los trabajos en memoria y respeta la unicidad
// del slug como el índice de MongoDB. Devuelve copias, como el de posts.
type fakeWorkRepository struct {
	works  map[string]*domain.Work
	nextID int
	err    error
}

func newFakeWorkRepository() *fakeWorkRepository {
	return &fakeWorkRepository{works: map[string]*domain.Work{}}
}

func copyWork(work *domain.Work) *domain.Work {
	copied := *work

	return &copied
}

func (f *fakeWorkRepository) slugTaken(slug, exceptID string) bool {
	for id, work := range f.works {
		if work.Slug == slug && id != exceptID {
			return true
		}
	}

	return false
}

func (f *fakeWorkRepository) Create(_ context.Context, work *domain.Work) error {
	if f.err != nil {
		return f.err
	}

	if f.slugTaken(work.Slug, "") {
		return domain.ErrDuplicateSlug
	}

	f.nextID++
	work.ID = strconv.Itoa(f.nextID)
	f.works[work.ID] = copyWork(work)

	return nil
}

func (f *fakeWorkRepository) GetByID(_ context.Context, id string) (*domain.Work, error) {
	work, ok := f.works[id]
	if !ok {
		return nil, domain.ErrNotFound
	}

	return copyWork(work), nil
}

func (f *fakeWorkRepository) GetBySlug(_ context.Context, slug string) (*domain.Work, error) {
	for _, work := range f.works {
		if work.Slug == slug {
			return copyWork(work), nil
		}
	}

	return nil, domain.ErrNotFound
}

func (f *fakeWorkRepository) List(_ context.Context, status domain.WorkStatus) ([]*domain.Work, error) {
	if f.err != nil {
		return nil, f.err
	}

	works := make([]*domain.Work, 0, len(f.works))
	for _, work := range f.works {
		if status == "" || work.Status == status {
			works = append(works, copyWork(work))
		}
	}

	sort.Slice(works, func(i, j int) bool { return works[i].Order < works[j].Order })

	return works, nil
}

func (f *fakeWorkRepository) Count(context.Context) (int64, error) {
	return int64(len(f.works)), nil
}

func (f *fakeWorkRepository) Update(_ context.Context, work *domain.Work) error {
	stored, ok := f.works[work.ID]
	if !ok {
		return domain.ErrNotFound
	}

	if f.slugTaken(work.Slug, work.ID) {
		return domain.ErrDuplicateSlug
	}

	updated := copyWork(work)
	updated.Order = stored.Order // Update no cambia el orden.
	f.works[work.ID] = updated

	return nil
}

func (f *fakeWorkRepository) SetOrder(_ context.Context, ids []string) error {
	for position, id := range ids {
		f.works[id].Order = position
	}

	return nil
}

var workTestTime = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func newTestWorkService(repository *fakeWorkRepository) *WorkService {
	return NewWorkService(repository, func() time.Time { return workTestTime })
}

func completeWorkInput(slug string) WorkInput {
	return WorkInput{
		Slug:      slug,
		Client:    "  Santo Sazón ",
		Role:      "Full-stack",
		StartDate: "2025-01",
		EndDate:   "2025-06",
		Stack:     []string{"Go", " Angular  Material", "go"},
		Links:     []domain.WorkLink{{Label: " Web ", Href: "https://santosazon.example"}},
		Cover:     &domain.WorkCover{URL: "https://storage.example/works/a.png", AltES: "Portada", AltEN: "Cover"},
		Status:    domain.WorkStatusPublished,
		ES:        domain.WorkLocale{Title: " Santo Sazón ", Summary: "Resumen", Content: "# Hola"},
		EN:        domain.WorkLocale{Title: "Santo Sazón", Summary: "Summary", Content: "# Hello"},
	}
}

func TestWorkServiceCreate(t *testing.T) {
	repository := newFakeWorkRepository()
	works := newTestWorkService(repository)

	first, err := works.Create(t.Context(), completeWorkInput("santo-sazon"))
	require.NoError(t, err)

	assert.Equal(t, "Santo Sazón", first.Client)
	assert.Equal(t, "Santo Sazón", first.ES.Title, "los textos se recortan")
	assert.Equal(t, []string{"go", "angular material"}, first.Stack, "el stack sigue las reglas de los tags")
	assert.Equal(t, "Web", first.Links[0].Label)
	assert.Equal(t, 0, first.Order)
	require.NotNil(t, first.PublishedAt)
	assert.Equal(t, workTestTime, *first.PublishedAt)

	draft := WorkInput{Slug: "borrador", Status: domain.WorkStatusDraft, ES: domain.WorkLocale{Title: "Borrador"}}
	second, err := works.Create(t.Context(), draft)
	require.NoError(t, err, "un borrador solo necesita el slug y el título en español")
	assert.Equal(t, 1, second.Order, "el trabajo nuevo va al final")
	assert.Nil(t, second.PublishedAt)

	_, err = works.Create(t.Context(), draft)
	require.ErrorIs(t, err, domain.ErrDuplicateSlug)
}

func TestWorkServiceCreateRefusesPastMaxWorks(t *testing.T) {
	repository := newFakeWorkRepository()
	for i := range domain.MaxWorks {
		repository.works[strconv.Itoa(i)] = &domain.Work{ID: strconv.Itoa(i), Slug: "w-" + strconv.Itoa(i)}
	}

	_, err := newTestWorkService(repository).Create(t.Context(), completeWorkInput("uno-mas"))
	require.ErrorIs(t, err, domain.ErrTooManyWorks)
}

func TestWorkServiceValidation(t *testing.T) {
	tests := []struct {
		name   string
		change func(*WorkInput)
		want   error
	}{
		{name: "unknown status", change: func(in *WorkInput) { in.Status = "archived" }, want: domain.ErrInvalidWork},
		{name: "invalid slug", change: func(in *WorkInput) { in.Slug = "Not A Slug" }, want: domain.ErrInvalidWork},
		{name: "draft without es title", change: func(in *WorkInput) {
			in.Status = domain.WorkStatusDraft
			in.ES.Title = "   "
		}, want: domain.ErrInvalidWork},
		{name: "publish without en", change: func(in *WorkInput) { in.EN = domain.WorkLocale{} }, want: domain.ErrWorkIncomplete},
		{name: "publish without es summary", change: func(in *WorkInput) { in.ES.Summary = "" }, want: domain.ErrWorkIncomplete},
		{name: "publish with blank en content", change: func(in *WorkInput) { in.EN.Content = " \n " }, want: domain.ErrWorkIncomplete},
		{name: "publish without en cover alt", change: func(in *WorkInput) { in.Cover.AltEN = "" }, want: domain.ErrWorkIncomplete},
		{name: "cover without es alt", change: func(in *WorkInput) { in.Cover.AltES = " " }, want: domain.ErrInvalidWork},
		{name: "mailto link", change: func(in *WorkInput) { in.Links[0].Href = "mailto:someone@example.com" }, want: domain.ErrInvalidWorkURL},
		{name: "tel link", change: func(in *WorkInput) { in.Links[0].Href = "tel:+525555555555" }, want: domain.ErrInvalidWorkURL},
		{name: "javascript link", change: func(in *WorkInput) { in.Links[0].Href = "javascript:alert(1)" }, want: domain.ErrInvalidWorkURL},
		{name: "http link outside localhost", change: func(in *WorkInput) { in.Links[0].Href = "http://example.com" }, want: domain.ErrInvalidWorkURL},
		{name: "link with user info", change: func(in *WorkInput) { in.Links[0].Href = "https://someone@example.com" }, want: domain.ErrInvalidWorkURL},
		{name: "relative link", change: func(in *WorkInput) { in.Links[0].Href = "/works" }, want: domain.ErrInvalidWorkURL},
		{name: "link without label", change: func(in *WorkInput) { in.Links[0].Label = " " }, want: domain.ErrInvalidWork},
		{name: "too many links", change: func(in *WorkInput) {
			in.Links = make([]domain.WorkLink, MaxWorkLinks+1)
		}, want: domain.ErrInvalidWork},
		{name: "cover with tel url", change: func(in *WorkInput) { in.Cover.URL = "tel:123" }, want: domain.ErrInvalidWorkURL},
		{name: "bad start date", change: func(in *WorkInput) { in.StartDate = "2025-13" }, want: domain.ErrInvalidWorkDates},
		{name: "end before start", change: func(in *WorkInput) { in.EndDate = "2024-12" }, want: domain.ErrInvalidWorkDates},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newFakeWorkRepository()
			input := completeWorkInput("santo-sazon")
			tt.change(&input)

			_, err := newTestWorkService(repository).Create(t.Context(), input)

			require.ErrorIs(t, err, tt.want)
			assert.Empty(t, repository.works, "no se guardó nada")
		})
	}
}

func TestWorkServiceAcceptsLocalhostHTTPAndOngoingWork(t *testing.T) {
	input := completeWorkInput("local")
	input.Links[0].Href = "http://localhost:8080/media/works/a.png"
	input.Cover.URL = "http://127.0.0.1:8080/media/works/a.png"
	input.EndDate = ""

	work, err := newTestWorkService(newFakeWorkRepository()).Create(t.Context(), input)
	require.NoError(t, err)
	assert.Empty(t, work.EndDate, "sin fin, el trabajo sigue en curso")
}

func TestWorkServiceUpdateSlug(t *testing.T) {
	repository := newFakeWorkRepository()
	works := newTestWorkService(repository)

	draft := WorkInput{Slug: "borrador", Status: domain.WorkStatusDraft, ES: domain.WorkLocale{Title: "Borrador"}}
	created, err := works.Create(t.Context(), draft)
	require.NoError(t, err)

	draft.Slug = "nuevo-slug"
	renamed, err := works.Update(t.Context(), created.ID, draft)
	require.NoError(t, err, "un trabajo que nunca se publicó puede cambiar de slug")
	assert.Equal(t, "nuevo-slug", renamed.Slug)

	published := completeWorkInput("nuevo-slug")
	_, err = works.Update(t.Context(), created.ID, published)
	require.NoError(t, err)

	unpublished := published
	unpublished.Status = domain.WorkStatusDraft
	_, err = works.Update(t.Context(), created.ID, unpublished)
	require.NoError(t, err)

	unpublished.Slug = "otro-slug"
	_, err = works.Update(t.Context(), created.ID, unpublished)
	require.ErrorIs(t, err, domain.ErrWorkSlugLocked, "ya se publicó una vez: su URL existe")

	_, err = works.Update(t.Context(), "no-existe", unpublished)
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestWorkServiceUpdateKeepsFirstPublishedAt(t *testing.T) {
	repository := newFakeWorkRepository()
	works := newTestWorkService(repository)

	created, err := works.Create(t.Context(), completeWorkInput("santo-sazon"))
	require.NoError(t, err)

	later := workTestTime.Add(24 * time.Hour)
	works.now = func() time.Time { return later }

	updated, err := works.Update(t.Context(), created.ID, completeWorkInput("santo-sazon"))
	require.NoError(t, err)
	assert.Equal(t, workTestTime, *updated.PublishedAt)
	assert.Equal(t, later, updated.UpdatedAt)
}

func TestWorkServiceUnpublish(t *testing.T) {
	repository := newFakeWorkRepository()
	works := newTestWorkService(repository)

	created, err := works.Create(t.Context(), completeWorkInput("santo-sazon"))
	require.NoError(t, err)

	require.NoError(t, works.Unpublish(t.Context(), created.ID))
	stored := repository.works[created.ID]
	assert.Equal(t, domain.WorkStatusDraft, stored.Status)
	assert.NotNil(t, stored.PublishedAt, "conserva publishedAt: el slug sigue bloqueado")

	require.NoError(t, works.Unpublish(t.Context(), created.ID), "despublicar un borrador no hace nada")
	require.ErrorIs(t, works.Unpublish(t.Context(), "no-existe"), domain.ErrNotFound)

	_, err = works.GetPublished(t.Context(), "santo-sazon")
	require.ErrorIs(t, err, domain.ErrNotFound, "un borrador no existe para la API pública")
}

func TestWorkServiceReorder(t *testing.T) {
	repository := newFakeWorkRepository()
	works := newTestWorkService(repository)

	var ids []string
	for _, slug := range []string{"a", "b", "c"} {
		work, err := works.Create(t.Context(), completeWorkInput(slug))
		require.NoError(t, err)
		ids = append(ids, work.ID)
	}

	reordered, err := works.Reorder(t.Context(), []string{ids[2], ids[0], ids[1]})
	require.NoError(t, err)
	assert.Equal(t, []string{"c", "a", "b"}, slugsOfWorks(reordered))

	for name, bad := range map[string][]string{
		"missing one":  {ids[0], ids[1]},
		"repeated one": {ids[0], ids[0], ids[1]},
		"unknown one":  {ids[0], ids[1], "999"},
		"extra one":    {ids[0], ids[1], ids[2], "999"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := works.Reorder(t.Context(), bad)
			require.ErrorIs(t, err, domain.ErrInvalidWorkOrder)
		})
	}

	listed, err := works.List(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"c", "a", "b"}, slugsOfWorks(listed), "un orden inválido no cambia nada")
}

func TestWorkServicePublicReads(t *testing.T) {
	repository := newFakeWorkRepository()
	works := newTestWorkService(repository)

	_, err := works.Create(t.Context(), completeWorkInput("publicado"))
	require.NoError(t, err)
	_, err = works.Create(t.Context(), WorkInput{Slug: "borrador", Status: domain.WorkStatusDraft, ES: domain.WorkLocale{Title: "B"}})
	require.NoError(t, err)

	published, err := works.ListPublished(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []string{"publicado"}, slugsOfWorks(published))

	work, err := works.GetPublished(t.Context(), "publicado")
	require.NoError(t, err)
	assert.Equal(t, "publicado", work.Slug)

	_, err = works.GetPublished(t.Context(), "borrador")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestWorkServiceWrapsRepositoryErrors(t *testing.T) {
	repository := newFakeWorkRepository()
	repository.err = errors.New("mongo down")

	_, err := newTestWorkService(repository).ListPublished(t.Context())
	require.ErrorIs(t, err, repository.err)
	assert.Contains(t, err.Error(), "list published works")
}

func slugsOfWorks(works []*domain.Work) []string {
	slugs := make([]string, 0, len(works))
	for _, work := range works {
		slugs = append(slugs, work.Slug)
	}

	return slugs
}
