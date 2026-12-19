package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
)

// InlineJPEGQuality es la calidad con que se recodifica un JPEG en línea
// (ADR-040, punto 3): alta, para que la pérdida no se note.
const InlineJPEGQuality = 90

// inlineFormats son los formatos de las imágenes en línea: los que la
// librería estándar sabe codificar. WebP se decodifica pero no se codifica,
// así que no se acepta (ADR-040, punto 2).
var inlineFormats = map[string]bool{"jpeg": true, "png": true}

// Reencoded es una imagen en línea ya recodificada, sin metadatos.
type Reencoded struct {
	Format
	Width  int
	Height int
	Data   []byte
}

// ReencodeInline comprueba que data es un JPEG o PNG de hasta MaxBytes y de
// no más de maxSide por lado, y lo vuelve a codificar con la librería
// estándar (ADR-040, punto 3). Sus codificadores no escriben EXIF, XMP, ICC ni
// fragmentos de texto, así que el resultado sale sin metadatos. A diferencia
// de Inspect, no hay mínimo de tamaño.
func ReencodeInline(data []byte) (Reencoded, error) {
	if len(data) == 0 || len(data) > MaxBytes {
		return Reencoded{}, fmt.Errorf("%w: %d bytes", ErrInvalidImage, len(data))
	}

	format, ok := detect(data)
	if !ok || !inlineFormats[format.Name] {
		return Reencoded{}, fmt.Errorf("%w: not a jpeg or png", ErrInvalidImage)
	}

	// Las dimensiones salen de la cabecera, antes de reservar memoria para
	// los píxeles: una imagen chica en bytes puede declarar 100 000 × 100 000.
	config, name, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Reencoded{}, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}

	switch {
	case name != format.Name:
		return Reencoded{}, fmt.Errorf("%w: signature says %s but decodes as %s", ErrInvalidImage, format.Name, name)
	case config.Width < 1 || config.Height < 1 || config.Width > maxSide || config.Height > maxSide:
		return Reencoded{}, fmt.Errorf("%w: %dx%d", ErrInvalidImage, config.Width, config.Height)
	}

	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Reencoded{}, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}

	var encoded bytes.Buffer
	if format.Name == "png" {
		err = png.Encode(&encoded, decoded)
	} else {
		err = jpeg.Encode(&encoded, decoded, &jpeg.Options{Quality: InlineJPEGQuality})
	}

	if err != nil {
		return Reencoded{}, fmt.Errorf("encode inline image: %w", err)
	}

	bounds := decoded.Bounds()

	return Reencoded{Format: format, Width: bounds.Dx(), Height: bounds.Dy(), Data: encoded.Bytes()}, nil
}
