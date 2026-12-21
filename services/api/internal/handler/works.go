package handler

import (
	"context"
	"time"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/handler/gen"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// Works es lo que los handlers necesitan del service de trabajos (ADR-041).
type Works interface {
	Create(ctx context.Context, input service.WorkInput) (*domain.Work, error)
	Update(ctx context.Context, id string, input service.WorkInput) (*domain.Work, error)
	Unpublish(ctx context.Context, id string) error
	Get(ctx context.Context, id string) (*domain.Work, error)
	List(ctx context.Context) ([]*domain.Work, error)
	Reorder(ctx context.Context, ids []string) ([]*domain.Work, error)
	GetPublished(ctx context.Context, slug string) (*domain.Work, error)
	ListPublished(ctx context.Context) ([]*domain.Work, error)
}

// ListPublishedWorks lista los trabajos publicados, por orden.
func (s server) ListPublishedWorks(ctx context.Context, _ gen.ListPublishedWorksRequestObject) (gen.ListPublishedWorksResponseObject, error) {
	works, err := s.works.ListPublished(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]gen.PublicWorkSummary, 0, len(works))
	for _, work := range works {
		items = append(items, toPublicWorkSummary(work))
	}

	return gen.ListPublishedWorks200JSONResponse(gen.PublicWorkList{Items: items}), nil
}

// GetPublishedWork devuelve un trabajo publicado. Un borrador responde 404,
// igual que un slug que no existe.
func (s server) GetPublishedWork(ctx context.Context, request gen.GetPublishedWorkRequestObject) (gen.GetPublishedWorkResponseObject, error) {
	work, err := s.works.GetPublished(ctx, request.Slug)
	if err != nil {
		return nil, err
	}

	return gen.GetPublishedWork200JSONResponse(toPublicWork(work)), nil
}

// ListWorks lista todos los trabajos para el admin.
func (s server) ListWorks(ctx context.Context, _ gen.ListWorksRequestObject) (gen.ListWorksResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	works, err := s.works.List(ctx)
	if err != nil {
		return nil, err
	}

	return gen.ListWorks200JSONResponse(toWorkList(works)), nil
}

// CreateWork crea un trabajo al final del orden.
func (s server) CreateWork(ctx context.Context, request gen.CreateWorkRequestObject) (gen.CreateWorkResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	work, err := s.works.Create(ctx, toWorkInput(*request.Body))
	if err != nil {
		return nil, err
	}

	return gen.CreateWork201JSONResponse(toWork(work)), nil
}

// ReorderWorks cambia el orden de todos los trabajos.
func (s server) ReorderWorks(ctx context.Context, request gen.ReorderWorksRequestObject) (gen.ReorderWorksResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	works, err := s.works.Reorder(ctx, request.Body.Ids)
	if err != nil {
		return nil, err
	}

	return gen.ReorderWorks200JSONResponse(toWorkList(works)), nil
}

// GetWork devuelve un trabajo en cualquier estado.
func (s server) GetWork(ctx context.Context, request gen.GetWorkRequestObject) (gen.GetWorkResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	work, err := s.works.Get(ctx, request.Id)
	if err != nil {
		return nil, err
	}

	return gen.GetWork200JSONResponse(toWork(work)), nil
}

// UpdateWork reemplaza los datos editables de un trabajo.
func (s server) UpdateWork(ctx context.Context, request gen.UpdateWorkRequestObject) (gen.UpdateWorkResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	work, err := s.works.Update(ctx, request.Id, toWorkInput(*request.Body))
	if err != nil {
		return nil, err
	}

	return gen.UpdateWork200JSONResponse(toWork(work)), nil
}

// DeleteWork despublica el trabajo: no hay borrado físico.
func (s server) DeleteWork(ctx context.Context, request gen.DeleteWorkRequestObject) (gen.DeleteWorkResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	if err := s.works.Unpublish(ctx, request.Id); err != nil {
		return nil, err
	}

	return gen.DeleteWork204Response{}, nil
}

func toWorkInput(body gen.WorkWrite) service.WorkInput {
	input := service.WorkInput{
		Slug:      body.Slug,
		Client:    deref(body.Client),
		Role:      deref(body.Role),
		StartDate: deref(body.StartDate),
		EndDate:   deref(body.EndDate),
		Stack:     deref(body.Stack),
		Status:    domain.WorkStatus(body.Status),
		ES:        toWorkLocaleInput(&body.Es),
		EN:        toWorkLocaleInput(body.En),
	}

	for _, link := range deref(body.Links) {
		input.Links = append(input.Links, domain.WorkLink{Label: link.Label, Href: link.Href})
	}

	if body.Cover != nil {
		input.Cover = &domain.WorkCover{URL: body.Cover.Url, AltES: body.Cover.Alt.Es, AltEN: deref(body.Cover.Alt.En)}
	}

	return input
}

func toWorkLocaleInput(locale *gen.WorkLocaleWrite) domain.WorkLocale {
	if locale == nil {
		return domain.WorkLocale{}
	}

	return domain.WorkLocale{
		Title:   deref(locale.Title),
		Heading: deref(locale.Heading),
		Summary: deref(locale.Summary),
		Content: deref(locale.Content),
	}
}

func toWork(work *domain.Work) gen.Work {
	return gen.Work{
		Id:          work.ID,
		Slug:        work.Slug,
		Client:      work.Client,
		Role:        work.Role,
		StartDate:   optional(work.StartDate),
		EndDate:     optional(work.EndDate),
		Stack:       nonNil(work.Stack),
		Links:       toWorkLinks(work.Links),
		Cover:       toWorkCover(work.Cover),
		Status:      gen.WorkStatus(work.Status),
		Order:       int32(work.Order), //nolint:gosec // Hay como mucho domain.MaxWorks trabajos.
		Es:          toGenWorkLocale(work.ES),
		En:          toGenWorkLocale(work.EN),
		PublishedAt: work.PublishedAt,
		CreatedAt:   work.CreatedAt,
		UpdatedAt:   work.UpdatedAt,
	}
}

func toWorkList(works []*domain.Work) gen.WorkList {
	items := make([]gen.Work, 0, len(works))
	for _, work := range works {
		items = append(items, toWork(work))
	}

	return gen.WorkList{Items: items}
}

// toPublicWork deja fuera el id, el estado, el orden y createdAt: la API
// pública no expone datos del admin (ADR-041, punto 6).
func toPublicWork(work *domain.Work) gen.PublicWork {
	return gen.PublicWork{
		Slug:        work.Slug,
		Client:      work.Client,
		Role:        work.Role,
		StartDate:   optional(work.StartDate),
		EndDate:     optional(work.EndDate),
		Stack:       nonNil(work.Stack),
		Links:       toWorkLinks(work.Links),
		Cover:       toWorkCover(work.Cover),
		PublishedAt: publishedAt(work),
		UpdatedAt:   work.UpdatedAt,
		Es:          toGenWorkLocale(work.ES),
		En:          toGenWorkLocale(work.EN),
	}
}

func toPublicWorkSummary(work *domain.Work) gen.PublicWorkSummary {
	return gen.PublicWorkSummary{
		Slug:        work.Slug,
		Client:      work.Client,
		Role:        work.Role,
		StartDate:   optional(work.StartDate),
		EndDate:     optional(work.EndDate),
		Stack:       nonNil(work.Stack),
		Links:       toWorkLinks(work.Links),
		Cover:       toWorkCover(work.Cover),
		PublishedAt: publishedAt(work),
		UpdatedAt:   work.UpdatedAt,
		Es:          toPublicWorkCardLocale(work.ES),
		En:          toPublicWorkCardLocale(work.EN),
	}
}

// publishedAt nunca es nil en un trabajo publicado: el service la fija al
// publicar. El valor cero solo cubre un documento escrito a mano.
func publishedAt(work *domain.Work) time.Time {
	if work.PublishedAt == nil {
		return time.Time{}
	}

	return *work.PublishedAt
}

func toGenWorkLocale(locale domain.WorkLocale) gen.WorkLocale {
	return gen.WorkLocale{Title: locale.Title, Heading: locale.Heading, Summary: locale.Summary, Content: locale.Content}
}

func toPublicWorkCardLocale(locale domain.WorkLocale) gen.PublicWorkCardLocale {
	return gen.PublicWorkCardLocale{Title: locale.Title, Heading: locale.Heading, Summary: locale.Summary}
}

func toWorkLinks(links []domain.WorkLink) []gen.WorkLink {
	items := make([]gen.WorkLink, 0, len(links))
	for _, link := range links {
		items = append(items, gen.WorkLink{Label: link.Label, Href: link.Href})
	}

	return items
}

func toWorkCover(cover *domain.WorkCover) *gen.WorkCover {
	if cover == nil {
		return nil
	}

	return &gen.WorkCover{Url: cover.URL, Alt: gen.WorkCoverAlt{Es: cover.AltES, En: optional(cover.AltEN)}}
}
