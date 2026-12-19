package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/imaging"
)

// inlineImageKeyHashChars son los caracteres del hash en la clave, como en el
// CV y las portadas: 96 bits.
const inlineImageKeyHashChars = 24

// InlineImageService sube las imágenes en línea del contenido (ADR-040).
type InlineImageService struct {
	// files es nil si la API arrancó sin almacenamiento: subir responde 503.
	files domain.FileStore
}

// NewInlineImageService crea el service. files puede ser nil.
func NewInlineImageService(files domain.FileStore) *InlineImageService {
	return &InlineImageService{files: files}
}

// Upload comprueba la imagen, la recodifica sin metadatos y guarda la versión
// recodificada con un nombre que depende solo de sus bytes.
func (s *InlineImageService) Upload(ctx context.Context, data []byte) (*domain.InlineImage, error) {
	if len(data) > domain.MaxInlineImageBytes {
		return nil, fmt.Errorf("upload inline image: %w", domain.ErrInlineImageTooLarge)
	}

	image, err := imaging.ReencodeInline(data)
	if errors.Is(err, imaging.ErrInvalidImage) {
		return nil, fmt.Errorf("upload inline image: %w: %w", domain.ErrInvalidInlineImage, err)
	}

	if err != nil {
		return nil, fmt.Errorf("upload inline image: %w", err)
	}

	if s.files == nil {
		return nil, fmt.Errorf("upload inline image: %w", domain.ErrFileStorageDisabled)
	}

	url, err := s.files.Put(ctx, domain.StoredFile{
		Key:         inlineImageKey(image),
		ContentType: image.ContentType,
		// La web la muestra en un <img>: inline, no como descarga.
		ContentDisposition: "inline",
		Data:               image.Data,
	})
	if err != nil {
		return nil, fmt.Errorf("upload inline image: %w: %w", domain.ErrFileStorageUnavailable, err)
	}

	return &domain.InlineImage{
		URL:         url,
		ContentType: image.ContentType,
		Width:       image.Width,
		Height:      image.Height,
		Size:        int64(len(image.Data)),
	}, nil
}

// inlineImageKey es images/<hash>.<ext>, con el hash de los bytes ya
// recodificados (ADR-040, punto 5). El nombre del archivo subido nunca llega
// aquí.
func inlineImageKey(image imaging.Reencoded) string {
	sum := sha256.Sum256(image.Data)

	return "images/" + hex.EncodeToString(sum[:])[:inlineImageKeyHashChars] + "." + image.Extension
}
