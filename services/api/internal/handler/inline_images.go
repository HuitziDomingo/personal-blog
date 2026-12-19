package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/handler/gen"
)

const (
	inlineImagePath = "/api/v1/admin/images"
	// inlineImageBodyLimit deja un margen sobre el máximo de la imagen
	// (ADR-040, punto 6): el cuerpo es la imagen tal cual, así que una de
	// más de 2 MiB llega al service y responde 413 con su propio detalle.
	inlineImageBodyLimit int64 = domain.MaxInlineImageBytes + 64<<10
)

func isInlineImageUpload(method, path string) bool {
	return method == http.MethodPost && path == inlineImagePath
}

// InlineImages es lo que el handler necesita del service de imágenes en línea
// (ADR-040).
type InlineImages interface {
	Upload(ctx context.Context, data []byte) (*domain.InlineImage, error)
}

// UploadInlineImage guarda una imagen para el contenido de un post. El cuerpo
// ya pasó por limitBody, con el tope de las imágenes en línea.
func (s server) UploadInlineImage(ctx context.Context, request gen.UploadInlineImageRequestObject) (gen.UploadInlineImageResponseObject, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	// Segunda barrera, como en el CV: lee un byte de más para que el service
	// distinga una imagen demasiado grande.
	data, err := io.ReadAll(io.LimitReader(request.Body, domain.MaxInlineImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read inline image upload: %w", err)
	}

	image, err := s.inlineImages.Upload(ctx, data)
	if err != nil {
		return nil, err
	}

	return gen.UploadInlineImage201JSONResponse{
		Url:         image.URL,
		ContentType: gen.InlineImageContentType(image.ContentType),
		Width:       image.Width,
		Height:      image.Height,
		Size:        image.Size,
	}, nil
}
