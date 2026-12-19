package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// testPNGBody no tiene que ser una imagen válida: el fake no la decodifica.
const testPNGBody = "\x89PNG\r\n\x1a\nnot really a png"

// fakeInlineImages simula el service de imágenes en línea y registra lo que
// recibe.
type fakeInlineImages struct {
	mu       sync.Mutex
	err      error
	uploaded []byte
}

func newFakeInlineImages() *fakeInlineImages {
	return &fakeInlineImages{}
}

func (f *fakeInlineImages) Upload(_ context.Context, data []byte) (*domain.InlineImage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.uploaded = data
	if f.err != nil {
		return nil, f.err
	}

	return &domain.InlineImage{
		URL:         "https://storage.googleapis.com/bucket/images/0123456789abcdef01234567.png",
		ContentType: "image/png",
		Width:       640,
		Height:      480,
		Size:        1234,
	}, nil
}

func inlineImagesRouter(t *testing.T, images *fakeInlineImages) *gin.Engine {
	t.Helper()

	cfg := testRouterConfig()
	cfg.InlineImages = images

	return newTestRouterWith(t, cfg)
}

func imageUpload(contentType string, headers map[string]string) map[string]string {
	merged := map[string]string{"Content-Type": contentType, "Origin": testOrigin}
	for name, value := range headers {
		merged[name] = value
	}

	return merged
}

func TestUploadInlineImage(t *testing.T) {
	for _, contentType := range []string{"image/png", "image/jpeg"} {
		t.Run(contentType, func(t *testing.T) {
			images := newFakeInlineImages()
			router := inlineImagesRouter(t, images)

			response := send(router, http.MethodPost, inlineImagePath, testPNGBody, imageUpload(contentType, adminSession()))

			require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
			assert.JSONEq(t, `{
				"url": "https://storage.googleapis.com/bucket/images/0123456789abcdef01234567.png",
				"contentType": "image/png",
				"width": 640,
				"height": 480,
				"size": 1234
			}`, response.Body.String())
			assert.Equal(t, []byte(testPNGBody), images.uploaded)
			assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
		})
	}
}

// El tipo declarado no decide nada: un WebP, un GIF o un SVG llegan al
// service, que los rechaza por sus bytes con el mismo 400 que cualquier imagen
// inválida.
func TestUploadInlineImagePassesOtherImageTypesToTheService(t *testing.T) {
	for _, contentType := range []string{"image/webp", "image/gif", "image/svg+xml"} {
		t.Run(contentType, func(t *testing.T) {
			images := newFakeInlineImages()
			images.err = domain.ErrInvalidInlineImage
			router := inlineImagesRouter(t, images)

			response := send(router, http.MethodPost, inlineImagePath, "RIFF....WEBP", imageUpload(contentType, adminSession()))

			problem := requireProblem(t, response, http.StatusBadRequest)
			require.NotNil(t, problem.Detail)
			assert.Equal(t, "image must be a JPEG or PNG of at most 4096 px per side", *problem.Detail)
			assert.NotNil(t, images.uploaded)
		})
	}
}

func TestUploadInlineImageRejectsNonImageContentTypes(t *testing.T) {
	for _, contentType := range []string{"text/html", "application/pdf"} {
		t.Run(contentType, func(t *testing.T) {
			images := newFakeInlineImages()
			router := inlineImagesRouter(t, images)

			response := send(router, http.MethodPost, inlineImagePath, "<svg onload=alert(1)>", imageUpload(contentType, adminSession()))

			assert.Equal(t, http.StatusBadRequest, response.Code)
			assert.Nil(t, images.uploaded, "the service never sees it")
		})
	}
}

func TestUploadInlineImageAcceptsTwoMiBAboveMaxBodyBytes(t *testing.T) {
	images := newFakeInlineImages()
	router := inlineImagesRouter(t, images)
	// testMaxBodyBytes es 1 KiB: la subida tiene su propio tope.
	body := testPNGBody + strings.Repeat("a", domain.MaxInlineImageBytes-len(testPNGBody))

	response := send(router, http.MethodPost, inlineImagePath, body, imageUpload("image/png", adminSession()))

	require.Equal(t, http.StatusCreated, response.Code)
	assert.Len(t, images.uploaded, domain.MaxInlineImageBytes)
}

// Un poco más de 2 MiB pasa limitBody (con margen) y el handler le entrega
// al service un byte de más, para que responda su propio 413.
func TestUploadInlineImageHandsTheServiceOneByteMore(t *testing.T) {
	images := newFakeInlineImages()
	router := inlineImagesRouter(t, images)
	body := strings.Repeat("a", domain.MaxInlineImageBytes+10)

	send(router, http.MethodPost, inlineImagePath, body, imageUpload("image/png", adminSession()))

	assert.Len(t, images.uploaded, domain.MaxInlineImageBytes+1)
}

func TestUploadInlineImageRejectsBodiesAboveTheMargin(t *testing.T) {
	images := newFakeInlineImages()
	router := inlineImagesRouter(t, images)
	body := strings.Repeat("a", int(inlineImageBodyLimit)+1)

	response := send(router, http.MethodPost, inlineImagePath, body, imageUpload("image/png", adminSession()))

	requireProblem(t, response, http.StatusRequestEntityTooLarge)
	assert.Nil(t, images.uploaded, "the service never sees it")
}

func TestUploadInlineImageAccessControl(t *testing.T) {
	tests := map[string]struct {
		headers map[string]string
		status  int
	}{
		"no session":     {headers: imageUpload("image/png", nil), status: http.StatusUnauthorized},
		"not an admin":   {headers: imageUpload("image/png", withCookies(accessCookie(editorAccessToken))), status: http.StatusForbidden},
		"foreign origin": {headers: imageUpload("image/png", map[string]string{"Origin": badOrigin, "Cookie": adminSession()["Cookie"]}), status: http.StatusForbidden},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			images := newFakeInlineImages()
			router := inlineImagesRouter(t, images)

			response := send(router, http.MethodPost, inlineImagePath, testPNGBody, test.headers)

			requireProblem(t, response, test.status)
			assert.Nil(t, images.uploaded)
		})
	}
}

func TestUploadInlineImageErrors(t *testing.T) {
	tests := map[string]struct {
		err    error
		status int
		detail string
	}{
		"invalid image":      {err: domain.ErrInvalidInlineImage, status: http.StatusBadRequest, detail: "image must be a JPEG or PNG of at most 4096 px per side"},
		"too large":          {err: domain.ErrInlineImageTooLarge, status: http.StatusRequestEntityTooLarge, detail: "image is too large"},
		"no storage":         {err: domain.ErrFileStorageDisabled, status: http.StatusServiceUnavailable, detail: "file storage is not configured"},
		"storage failed":     {err: errors.Join(domain.ErrFileStorageUnavailable, errors.New("bucket secret details")), status: http.StatusServiceUnavailable, detail: "file storage is unavailable"},
		"unexpected failure": {err: errors.New("encoder exploded"), status: http.StatusInternalServerError},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			images := newFakeInlineImages()
			images.err = test.err
			router := inlineImagesRouter(t, images)

			response := send(router, http.MethodPost, inlineImagePath, testPNGBody, imageUpload("image/png", adminSession()))

			problem := requireProblem(t, response, test.status)
			if test.detail != "" {
				require.NotNil(t, problem.Detail)
				assert.Equal(t, test.detail, *problem.Detail)
			}

			assert.NotContains(t, response.Body.String(), "bucket secret details")
		})
	}
}

func TestUploadInlineImageHasItsOwnRateLimit(t *testing.T) {
	for name, headers := range map[string]map[string]string{
		"per user":           imageUpload("image/png", adminSession()),
		"per ip, no session": imageUpload("image/png", nil),
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testRouterConfig()
			cfg.RateLimits.ImageUploads = WindowLimit{Max: 2, Window: time.Hour}
			router := newTestRouterWith(t, cfg)

			codes := make([]int, 0, 3)
			for range 3 {
				codes = append(codes, send(router, http.MethodPost, inlineImagePath, testPNGBody, headers).Code)
			}

			assert.Equal(t, http.StatusTooManyRequests, codes[2])
			assert.NotEqual(t, http.StatusTooManyRequests, codes[1])

			// Ni el CV ni el resto del admin gastan ese bucket.
			cv := send(router, http.MethodPost, "/api/v1/admin/cv/es", testPDFBody, pdfUpload(adminSession()))
			assert.NotEqual(t, http.StatusTooManyRequests, cv.Code)
		})
	}
}

func TestRouterNeedsInlineImages(t *testing.T) {
	spec, err := LoadSpec(t.Context())
	require.NoError(t, err)

	cfg := testRouterConfig()
	cfg.InlineImages = nil

	_, err = NewRouter(&fakePinger{}, spec, cfg)
	require.Error(t, err)
}
