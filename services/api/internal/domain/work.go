package domain

import (
	"context"
	"errors"
	"time"
)

// WorkStatus es el estado de un trabajo del portafolio (ADR-041).
type WorkStatus string

// Estados válidos de un trabajo. No hay archivado: despublicar lo devuelve a
// borrador.
const (
	WorkStatusDraft     WorkStatus = "draft"
	WorkStatusPublished WorkStatus = "published"
)

// IsValid indica si el estado pertenece al enum.
func (s WorkStatus) IsValid() bool {
	return s == WorkStatusDraft || s == WorkStatusPublished
}

// Errores de las reglas de los trabajos. Sus mensajes llegan al cliente como
// detail, así que no llevan datos del trabajo.
var (
	// ErrWorkIncomplete indica que se intentó publicar sin los dos idiomas.
	ErrWorkIncomplete = errors.New("publishing a work needs title, summary and content in both es and en, and the cover alt in both languages")
	// ErrInvalidWorkURL indica un enlace o una portada con un esquema no
	// permitido, como mailto: o tel:.
	ErrInvalidWorkURL = errors.New("links and cover must use https (http only for localhost)")
	// ErrInvalidWorkDates indica fechas que no son YYYY-MM o un fin anterior
	// al inicio.
	ErrInvalidWorkDates = errors.New("dates must be YYYY-MM and endDate cannot be before startDate")
	// ErrInvalidWorkOrder indica que el nuevo orden no lista cada trabajo
	// exactamente una vez.
	ErrInvalidWorkOrder = errors.New("order must list every work exactly once")
	// ErrTooManyWorks indica que ya se alcanzó MaxWorks.
	ErrTooManyWorks = errors.New("too many works")
	// ErrWorkSlugLocked indica que se intentó cambiar el slug de un trabajo
	// que ya se publicó alguna vez: cambiarlo rompería su URL.
	ErrWorkSlugLocked = errors.New("slug cannot change once the work has been published")
	// ErrInvalidWork indica cualquier otro dato que no cumple las reglas,
	// como un borrador sin título en español.
	ErrInvalidWork = errors.New("invalid work data")
)

// MaxWorks es cuántos trabajos puede haber. Son pocos, así que los listados
// no se paginan, pero ninguno devuelve una colección sin límite (ADR-010).
const MaxWorks = 100

// WorkLink es un enlace del trabajo, como la web o el repositorio.
type WorkLink struct {
	Label string
	Href  string
}

// WorkCover es la portada de un trabajo, con su texto alternativo por idioma.
type WorkCover struct {
	URL   string
	AltES string
	AltEN string
}

// WorkLocale son los textos de un idioma.
type WorkLocale struct {
	// Title es el de la rejilla.
	Title string
	// Heading es el de la página; vacío, la web usa Title.
	Heading string
	// Summary es la tarjeta y la meta description.
	Summary string
	// Content es la descripción en Markdown, tal cual.
	Content string
}

// Complete indica si el idioma tiene lo que pide publicar.
func (l WorkLocale) Complete() bool {
	return l.Title != "" && l.Summary != "" && l.Content != ""
}

// Work es un trabajo del portafolio (ADR-041, punto 1).
type Work struct {
	ID     string
	Slug   string
	Client string
	Role   string
	// StartDate y EndDate son YYYY-MM; vacías si no se fijaron. EndDate vacía
	// significa que el trabajo sigue en curso.
	StartDate string
	EndDate   string
	Stack     []string
	Links     []WorkLink
	Cover     *WorkCover
	Status    WorkStatus
	// Order es la posición en la lista, desde 0.
	Order       int
	ES          WorkLocale
	EN          WorkLocale
	PublishedAt *time.Time // nil mientras no se haya publicado nunca.
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SlugEditable indica si el slug todavía puede cambiar: solo mientras el
// trabajo no se ha publicado nunca, porque después ya tiene una URL pública.
func (w *Work) SlugEditable() bool {
	return w.PublishedAt == nil
}

// WorkRepository es el puerto de persistencia de los trabajos.
type WorkRepository interface {
	// Create devuelve ErrDuplicateSlug si el slug ya está en uso.
	Create(ctx context.Context, work *Work) error
	// GetByID devuelve ErrNotFound si el trabajo no existe.
	GetByID(ctx context.Context, id string) (*Work, error)
	// GetBySlug devuelve ErrNotFound si el trabajo no existe.
	GetBySlug(ctx context.Context, slug string) (*Work, error)
	// List devuelve, por Order, hasta MaxWorks trabajos; con status vacío,
	// en cualquier estado.
	List(ctx context.Context, status WorkStatus) ([]*Work, error)
	// Count devuelve cuántos trabajos hay, en cualquier estado.
	Count(ctx context.Context) (int64, error)
	// Update devuelve ErrNotFound si el trabajo no existe y ErrDuplicateSlug
	// si el nuevo slug ya está en uso. No cambia Order.
	Update(ctx context.Context, work *Work) error
	// SetOrder fija Order de cada id a su posición en ids. No cambia
	// updatedAt: el orden no es contenido del trabajo.
	SetOrder(ctx context.Context, ids []string) error
}
