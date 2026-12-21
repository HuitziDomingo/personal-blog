package mongodb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

func newTestWorkRepository(t *testing.T) *WorkRepository {
	t.Helper()

	client := newTestClient(t)
	require.NoError(t, client.EnsureIndexes(t.Context()))

	return NewWorkRepository(client)
}

var workTestTime = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func newWork(slug string, order int) *domain.Work {
	return &domain.Work{
		Slug:      slug,
		Client:    "Client " + slug,
		Role:      "Full-stack",
		StartDate: "2025-01",
		Stack:     []string{"go"},
		Links:     []domain.WorkLink{{Label: "Web", Href: "https://" + slug + ".example"}},
		Cover:     &domain.WorkCover{URL: "https://storage.example/" + slug + ".png", AltES: "Portada", AltEN: "Cover"},
		Status:    domain.WorkStatusDraft,
		Order:     order,
		ES:        domain.WorkLocale{Title: "Título " + slug, Summary: "Resumen", Content: "# Hola\n\n<script>alert(1)</script>"},
		EN:        domain.WorkLocale{Title: "Title " + slug, Heading: "Heading", Summary: "Summary", Content: "# Hello"},
		CreatedAt: workTestTime,
		UpdatedAt: workTestTime,
	}
}

func TestWorkRepositoryRoundTrip(t *testing.T) {
	repository := newTestWorkRepository(t)

	work := newWork("santo-sazon", 0)
	require.NoError(t, repository.Create(t.Context(), work))
	require.NotEmpty(t, work.ID)

	byID, err := repository.GetByID(t.Context(), work.ID)
	require.NoError(t, err)
	assert.Equal(t, work, byID, "el Markdown y todos los campos vuelven tal cual")

	bySlug, err := repository.GetBySlug(t.Context(), "santo-sazon")
	require.NoError(t, err)
	assert.Equal(t, work, bySlug)

	_, err = repository.GetByID(t.Context(), bson.NewObjectID().Hex())
	require.ErrorIs(t, err, domain.ErrNotFound)

	_, err = repository.GetByID(t.Context(), "not-an-object-id")
	require.ErrorIs(t, err, domain.ErrNotFound)

	_, err = repository.GetBySlug(t.Context(), "no-existe")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestWorkRepositoryStoresOptionalFieldsAsEmpty(t *testing.T) {
	repository := newTestWorkRepository(t)

	work := &domain.Work{Slug: "borrador", Status: domain.WorkStatusDraft, ES: domain.WorkLocale{Title: "B"}, CreatedAt: workTestTime, UpdatedAt: workTestTime}
	require.NoError(t, repository.Create(t.Context(), work))

	stored, err := repository.GetByID(t.Context(), work.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.StartDate)
	assert.Empty(t, stored.EndDate)
	assert.Nil(t, stored.Cover)
	assert.Nil(t, stored.PublishedAt)
	assert.Equal(t, []string{}, stored.Stack)
	assert.Equal(t, []domain.WorkLink{}, stored.Links)
}

func TestWorkRepositoryUniqueSlug(t *testing.T) {
	repository := newTestWorkRepository(t)

	first := newWork("santo-sazon", 0)
	require.NoError(t, repository.Create(t.Context(), first))
	require.ErrorIs(t, repository.Create(t.Context(), newWork("santo-sazon", 1)), domain.ErrDuplicateSlug)

	second := newWork("youtube", 1)
	require.NoError(t, repository.Create(t.Context(), second))

	second.Slug = "santo-sazon"
	require.ErrorIs(t, repository.Update(t.Context(), second), domain.ErrDuplicateSlug)
}

func TestWorkRepositoryUpdateKeepsOrder(t *testing.T) {
	repository := newTestWorkRepository(t)

	work := newWork("santo-sazon", 3)
	require.NoError(t, repository.Create(t.Context(), work))

	publishedAt := workTestTime.Add(time.Hour)
	work.Status = domain.WorkStatusPublished
	work.PublishedAt = &publishedAt
	work.EndDate = "2025-06"
	work.Cover = nil
	work.Order = 99
	work.UpdatedAt = publishedAt
	require.NoError(t, repository.Update(t.Context(), work))

	stored, err := repository.GetByID(t.Context(), work.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, stored.Order, "Update no cambia el orden")
	assert.Equal(t, domain.WorkStatusPublished, stored.Status)
	assert.Equal(t, publishedAt, *stored.PublishedAt)
	assert.Equal(t, "2025-06", stored.EndDate)
	assert.Nil(t, stored.Cover)

	missing := newWork("no-existe", 0)
	missing.ID = bson.NewObjectID().Hex()
	require.ErrorIs(t, repository.Update(t.Context(), missing), domain.ErrNotFound)
}

func TestWorkRepositoryListAndOrder(t *testing.T) {
	repository := newTestWorkRepository(t)

	a, b, c := newWork("a", 0), newWork("b", 1), newWork("c", 2)
	b.Status = domain.WorkStatusPublished
	c.Status = domain.WorkStatusPublished

	for _, work := range []*domain.Work{a, b, c} {
		require.NoError(t, repository.Create(t.Context(), work))
	}

	require.NoError(t, repository.SetOrder(t.Context(), []string{c.ID, a.ID, b.ID}))

	all, err := repository.List(t.Context(), "")
	require.NoError(t, err)
	assert.Equal(t, []string{"c", "a", "b"}, workSlugs(all))
	assert.Equal(t, []int{0, 1, 2}, []int{all[0].Order, all[1].Order, all[2].Order})
	assert.Equal(t, workTestTime, all[0].UpdatedAt, "el orden no cambia updatedAt")

	published, err := repository.List(t.Context(), domain.WorkStatusPublished)
	require.NoError(t, err)
	assert.Equal(t, []string{"c", "b"}, workSlugs(published))

	count, err := repository.Count(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 3, count)
}

func workSlugs(works []*domain.Work) []string {
	slugs := make([]string, 0, len(works))
	for _, work := range works {
		slugs = append(slugs, work.Slug)
	}

	return slugs
}
