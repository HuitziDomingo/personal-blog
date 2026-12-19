package domain

import "errors"

// MaxInlineImageBytes es el tamaño máximo de una imagen en línea subida desde
// el editor (ADR-040, punto 2), el mismo de las portadas y el CV.
const MaxInlineImageBytes = 2 << 20 // 2 MiB

// Errores de la subida de imágenes en línea (ADR-040).
var (
	// ErrInvalidInlineImage indica que los bytes no son un JPEG ni un PNG
	// legible de no más de 4096 px por lado.
	ErrInvalidInlineImage = errors.New("image must be a JPEG or PNG of at most 4096 px per side")

	// ErrInlineImageTooLarge indica una imagen de más de MaxInlineImageBytes.
	ErrInlineImageTooLarge = errors.New("image is too large")
)

// InlineImage es una imagen en línea ya guardada: la URL que el admin inserta
// como ![alt](url) y lo que se sabe de ella. No se guarda en la base de datos.
type InlineImage struct {
	URL         string
	ContentType string
	Width       int
	Height      int
	Size        int64
}
