package service

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// MaxWorkLinks es cuántos enlaces puede tener un trabajo (ADR-041, punto 1).
const MaxWorkLinks = 5

var yearMonthPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// WorkInput son los datos editables de un trabajo. El orden no está: se
// cambia con Reorder.
type WorkInput struct {
	Slug      string
	Client    string
	Role      string
	StartDate string
	EndDate   string
	Stack     []string
	Links     []domain.WorkLink
	Cover     *domain.WorkCover
	Status    domain.WorkStatus
	ES        domain.WorkLocale
	EN        domain.WorkLocale
}

// WorkService aplica las reglas de los trabajos del portafolio (ADR-041).
type WorkService struct {
	works domain.WorkRepository
	now   func() time.Time
}

// NewWorkService crea el service.
func NewWorkService(works domain.WorkRepository, now func() time.Time) *WorkService {
	return &WorkService{works: works, now: now}
}

// timestamp devuelve la hora con la precisión de MongoDB (milisegundos), como
// en los posts.
func (s *WorkService) timestamp() time.Time {
	return s.now().UTC().Truncate(time.Millisecond)
}

// Create guarda un trabajo nuevo al final del orden.
func (s *WorkService) Create(ctx context.Context, input WorkInput) (*domain.Work, error) {
	input, err := normalizeWorkInput(input)
	if err != nil {
		return nil, fmt.Errorf("create work: %w", err)
	}

	count, err := s.works.Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("create work: %w", err)
	}

	if count >= domain.MaxWorks {
		return nil, fmt.Errorf("create work: %w", domain.ErrTooManyWorks)
	}

	now := s.timestamp()
	// No se borran trabajos y Reorder deja las posiciones de 0 a n-1, así que
	// count es la siguiente posición libre.
	work := &domain.Work{Slug: input.Slug, Order: int(count), CreatedAt: now}
	applyWorkInput(work, input, now)

	if err := s.works.Create(ctx, work); err != nil {
		return nil, fmt.Errorf("create work: %w", err)
	}

	return work, nil
}

// Update reemplaza los datos editables. El slug solo cambia mientras el
// trabajo no se ha publicado nunca; si no, devuelve domain.ErrWorkSlugLocked.
func (s *WorkService) Update(ctx context.Context, id string, input WorkInput) (*domain.Work, error) {
	input, err := normalizeWorkInput(input)
	if err != nil {
		return nil, fmt.Errorf("update work: %w", err)
	}

	work, err := s.works.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("update work: %w", err)
	}

	if input.Slug != work.Slug {
		if !work.SlugEditable() {
			return nil, fmt.Errorf("update work: %w", domain.ErrWorkSlugLocked)
		}

		work.Slug = input.Slug
	}

	applyWorkInput(work, input, s.timestamp())

	if err := s.works.Update(ctx, work); err != nil {
		return nil, fmt.Errorf("update work: %w", err)
	}

	return work, nil
}

// Unpublish devuelve el trabajo a borrador. Es el borrado de la API: no hay
// borrado físico. Despublicar un borrador no hace nada.
func (s *WorkService) Unpublish(ctx context.Context, id string) error {
	work, err := s.works.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("unpublish work: %w", err)
	}

	if work.Status == domain.WorkStatusDraft {
		return nil
	}

	work.Status = domain.WorkStatusDraft
	work.UpdatedAt = s.timestamp()

	if err := s.works.Update(ctx, work); err != nil {
		return fmt.Errorf("unpublish work: %w", err)
	}

	return nil
}

// Get devuelve un trabajo en cualquier estado.
func (s *WorkService) Get(ctx context.Context, id string) (*domain.Work, error) {
	work, err := s.works.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get work: %w", err)
	}

	return work, nil
}

// List devuelve todos los trabajos, por orden.
func (s *WorkService) List(ctx context.Context) ([]*domain.Work, error) {
	works, err := s.works.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list works: %w", err)
	}

	return works, nil
}

// Reorder recibe los ids de todos los trabajos en el nuevo orden. Si falta
// uno, sobra o se repite, devuelve domain.ErrInvalidWorkOrder y no cambia
// nada.
func (s *WorkService) Reorder(ctx context.Context, ids []string) ([]*domain.Work, error) {
	works, err := s.works.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("reorder works: %w", err)
	}

	if !sameIDs(works, ids) {
		return nil, fmt.Errorf("reorder works: %w", domain.ErrInvalidWorkOrder)
	}

	if err := s.works.SetOrder(ctx, ids); err != nil {
		return nil, fmt.Errorf("reorder works: %w", err)
	}

	return s.List(ctx)
}

// GetPublished devuelve un trabajo publicado. Un borrador no existe para la
// API pública: devuelve domain.ErrNotFound.
func (s *WorkService) GetPublished(ctx context.Context, slug string) (*domain.Work, error) {
	work, err := s.works.GetBySlug(ctx, slug)
	if err != nil {
		return nil, fmt.Errorf("get published work: %w", err)
	}

	if work.Status != domain.WorkStatusPublished {
		return nil, fmt.Errorf("get published work: %w", domain.ErrNotFound)
	}

	return work, nil
}

// ListPublished devuelve los trabajos publicados, por orden.
func (s *WorkService) ListPublished(ctx context.Context) ([]*domain.Work, error) {
	works, err := s.works.List(ctx, domain.WorkStatusPublished)
	if err != nil {
		return nil, fmt.Errorf("list published works: %w", err)
	}

	return works, nil
}

// sameIDs indica si ids tiene cada trabajo exactamente una vez.
func sameIDs(works []*domain.Work, ids []string) bool {
	if len(works) != len(ids) {
		return false
	}

	pending := make(map[string]struct{}, len(works))
	for _, work := range works {
		pending[work.ID] = struct{}{}
	}

	for _, id := range ids {
		if _, ok := pending[id]; !ok {
			return false
		}

		delete(pending, id)
	}

	return len(pending) == 0
}

// normalizeWorkInput limpia los espacios y comprueba las reglas de ADR-041,
// punto 3. Devuelve el input limpio para que el resto del service no tenga
// que volver a recortar nada.
func normalizeWorkInput(input WorkInput) (WorkInput, error) {
	input.Client = strings.TrimSpace(input.Client)
	input.Role = strings.TrimSpace(input.Role)
	input.Stack = normalizeTags(input.Stack)
	input.ES = trimWorkLocale(input.ES)
	input.EN = trimWorkLocale(input.EN)

	if err := validateWorkInput(input); err != nil {
		return WorkInput{}, err
	}

	links := make([]domain.WorkLink, 0, len(input.Links))
	for _, link := range input.Links {
		links = append(links, domain.WorkLink{Label: strings.TrimSpace(link.Label), Href: link.Href})
	}

	input.Links = links

	if input.Cover != nil {
		input.Cover = &domain.WorkCover{
			URL:   input.Cover.URL,
			AltES: strings.TrimSpace(input.Cover.AltES),
			AltEN: strings.TrimSpace(input.Cover.AltEN),
		}
	}

	return input, nil
}

func validateWorkInput(input WorkInput) error {
	switch {
	case !input.Status.IsValid():
		return fmt.Errorf("%w: unknown status %q", domain.ErrInvalidWork, input.Status)
	case !validSlug(input.Slug):
		return fmt.Errorf("%w: slug must match %s and have at most %d characters", domain.ErrInvalidWork, slugPattern, MaxSlugLength)
	case input.ES.Title == "":
		return fmt.Errorf("%w: title in es is required", domain.ErrInvalidWork)
	case len(input.Links) > MaxWorkLinks:
		return fmt.Errorf("%w: at most %d links", domain.ErrInvalidWork, MaxWorkLinks)
	}

	if err := validateWorkDates(input.StartDate, input.EndDate); err != nil {
		return err
	}

	for _, link := range input.Links {
		if strings.TrimSpace(link.Label) == "" {
			return fmt.Errorf("%w: link label is required", domain.ErrInvalidWork)
		}

		if !publicURL(link.Href) {
			return domain.ErrInvalidWorkURL
		}
	}

	if input.Cover != nil {
		if !publicURL(input.Cover.URL) {
			return domain.ErrInvalidWorkURL
		}

		if strings.TrimSpace(input.Cover.AltES) == "" {
			return fmt.Errorf("%w: cover alt in es is required", domain.ErrInvalidWork)
		}
	}

	if input.Status == domain.WorkStatusPublished && !publishable(input) {
		return domain.ErrWorkIncomplete
	}

	return nil
}

// publishable indica si el trabajo tiene los dos idiomas completos, como
// pide ADR-024 para que ninguna página /en/works quede a medias.
func publishable(input WorkInput) bool {
	if !input.ES.Complete() || !input.EN.Complete() {
		return false
	}

	return input.Cover == nil || strings.TrimSpace(input.Cover.AltEN) != ""
}

// validateWorkDates comprueba el formato YYYY-MM y que el fin no sea anterior
// al inicio. Las dos son opcionales. Con este formato, comparar las cadenas
// es comparar las fechas.
func validateWorkDates(start, end string) error {
	for _, date := range []string{start, end} {
		if date != "" && !yearMonthPattern.MatchString(date) {
			return domain.ErrInvalidWorkDates
		}
	}

	if start != "" && end != "" && end < start {
		return domain.ErrInvalidWorkDates
	}

	return nil
}

// publicURL acepta https con host, y http solo para localhost y 127.0.0.1,
// que es donde la API local sirve las imágenes en desarrollo. Rechaza
// mailto:, tel:, javascript: y las URLs con usuario, que podrían llevar un
// correo (ADR-041, punto 4).
func publicURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}

	switch parsed.Scheme {
	case "https":
		return true
	case "http":
		host := parsed.Hostname()

		return host == "localhost" || host == "127.0.0.1"
	default:
		return false
	}
}

func trimWorkLocale(locale domain.WorkLocale) domain.WorkLocale {
	// El Markdown se guarda tal cual; solo se ignora uno con puros espacios.
	content := locale.Content
	if strings.TrimSpace(content) == "" {
		content = ""
	}

	return domain.WorkLocale{
		Title:   strings.TrimSpace(locale.Title),
		Heading: strings.TrimSpace(locale.Heading),
		Summary: strings.TrimSpace(locale.Summary),
		Content: content,
	}
}

// applyWorkInput copia los datos editables, salvo el slug y el orden.
// PublishedAt se fija solo la primera vez que el trabajo se publica.
func applyWorkInput(work *domain.Work, input WorkInput, now time.Time) {
	work.Client = input.Client
	work.Role = input.Role
	work.StartDate = input.StartDate
	work.EndDate = input.EndDate
	work.Stack = input.Stack
	work.Links = input.Links
	work.Cover = input.Cover
	work.Status = input.Status
	work.ES = input.ES
	work.EN = input.EN
	work.UpdatedAt = now

	if work.Status == domain.WorkStatusPublished && work.PublishedAt == nil {
		publishedAt := now
		work.PublishedAt = &publishedAt
	}
}
