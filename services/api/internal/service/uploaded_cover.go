package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/imaging"
)

// uploadedCoverKey son las claves de las imágenes subidas por el autor
// (ADR-040, punto 5): las únicas que se pueden asignar como portada propia.
var uploadedCoverKey = regexp.MustCompile(`^images/[0-9a-f]{24}\.(jpg|png)$`)

// UploadedCover es la portada subida que el admin asigna a un post.
type UploadedCover struct {
	URL string
	Alt string
	// AIGenerated es lo que declara el autor con la casilla «Generada con IA»:
	// la API no lo puede comprobar (ADR-042, punto 6).
	AIGenerated bool
}

// UploadedCoverService asigna como portada una imagen subida con
// POST /api/v1/admin/images (ADR-042, parte 1). No depende de IMAGES_ENABLED:
// solo del almacén de archivos.
type UploadedCoverService struct {
	posts domain.PostRepository
	// files es nil si la API arrancó sin almacenamiento: asignar responde 503.
	files domain.FileStore
	now   func() time.Time
}

// NewUploadedCoverService crea el service. files puede ser nil.
func NewUploadedCoverService(posts domain.PostRepository, files domain.FileStore, now func() time.Time) *UploadedCoverService {
	return &UploadedCoverService{posts: posts, files: files, now: now}
}

// SetUploaded asigna la imagen como portada del post. No confía en el cliente:
// la URL tiene que ser una de images/ de este almacén, y la imagen se lee de
// él para verificarla por sus bytes y generar el placeholder.
func (s *UploadedCoverService) SetUploaded(ctx context.Context, postID string, cover UploadedCover) (*domain.Post, error) {
	alt := strings.TrimSpace(cover.Alt)
	if err := validateCoverField("alt", alt, MaxCoverAltLength, coverAltPunctuation, domain.ErrInvalidInput); err != nil {
		return nil, fmt.Errorf("set uploaded cover: %w", err)
	}

	if s.files == nil {
		return nil, fmt.Errorf("set uploaded cover: %w", domain.ErrFileStorageDisabled)
	}

	key, ok := s.files.KeyOf(cover.URL)
	if !ok || !uploadedCoverKey.MatchString(key) {
		return nil, fmt.Errorf("set uploaded cover: url is not an uploaded image: %w", domain.ErrInvalidUploadedCover)
	}

	post, err := s.posts.GetByID(ctx, postID)
	if err != nil {
		return nil, fmt.Errorf("set uploaded cover: %w", err)
	}

	data, err := s.files.Get(ctx, key, domain.MaxInlineImageBytes)
	if errors.Is(err, domain.ErrFileNotFound) {
		return nil, fmt.Errorf("set uploaded cover: %w: %w", domain.ErrInvalidUploadedCover, err)
	}

	if err != nil {
		return nil, fmt.Errorf("set uploaded cover: %w: %w", domain.ErrFileStorageUnavailable, err)
	}

	// Inspect acepta también WebP, que las imágenes subidas nunca son: la
	// extensión de la clave y la firma tienen que coincidir.
	info, err := imaging.Inspect(data)
	if err != nil {
		return nil, fmt.Errorf("set uploaded cover: %w: %w", domain.ErrInvalidUploadedCover, err)
	}

	if !strings.HasSuffix(key, "."+info.Extension) {
		return nil, fmt.Errorf("set uploaded cover: %s is a %s: %w", key, info.Name, domain.ErrInvalidUploadedCover)
	}

	blur, err := imaging.BlurDataURL(data)
	if err != nil {
		return nil, fmt.Errorf("set uploaded cover: %w: %w", domain.ErrInvalidUploadedCover, err)
	}

	post.Cover = &domain.Cover{URL: cover.URL, Alt: alt, AIGenerated: cover.AIGenerated, BlurDataURL: blur}
	post.UpdatedAt = s.now().UTC().Truncate(time.Millisecond)

	if err := s.posts.Update(ctx, post); err != nil {
		return nil, fmt.Errorf("set uploaded cover: %w", err)
	}

	return post, nil
}
