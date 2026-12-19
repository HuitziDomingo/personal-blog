package service

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

func inlinePNG(t *testing.T, width, height int) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.Set(0, 0, color.RGBA{R: 200, G: 10, B: 10, A: 255})

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	return buf.Bytes()
}

var inlineImageKeyPattern = regexp.MustCompile(`^images/[0-9a-f]{24}\.png$`)

func TestInlineImageUploadStoresTheReencodedImage(t *testing.T) {
	files := &fakeFileStore{}
	service := NewInlineImageService(files)

	image, err := service.Upload(t.Context(), inlinePNG(t, 30, 20))

	require.NoError(t, err)
	require.Len(t, files.files, 1)
	for key, stored := range files.files {
		assert.Regexp(t, inlineImageKeyPattern, key)
		assert.Equal(t, "image/png", stored.ContentType)
		assert.Equal(t, "inline", stored.ContentDisposition)
		assert.Equal(t, "https://files.example/"+key, image.URL)
		assert.Equal(t, int64(len(stored.Data)), image.Size, "the size is the stored file's")
	}

	assert.Equal(t, "image/png", image.ContentType)
	assert.Equal(t, 30, image.Width)
	assert.Equal(t, 20, image.Height)
}

func TestInlineImageUploadGivesTheSameURLForTheSameImage(t *testing.T) {
	files := &fakeFileStore{}
	service := NewInlineImageService(files)
	data := inlinePNG(t, 8, 8)

	first, err := service.Upload(t.Context(), data)
	require.NoError(t, err)
	second, err := service.Upload(t.Context(), data)
	require.NoError(t, err)

	assert.Equal(t, first.URL, second.URL)
	assert.Len(t, files.files, 1)
}

func TestInlineImageUploadErrors(t *testing.T) {
	tests := map[string]struct {
		data  []byte
		files *fakeFileStore
		want  error
	}{
		"too large":      {data: make([]byte, domain.MaxInlineImageBytes+1), files: &fakeFileStore{}, want: domain.ErrInlineImageTooLarge},
		"not an image":   {data: []byte("<svg onload=alert(1)>"), files: &fakeFileStore{}, want: domain.ErrInvalidInlineImage},
		"storage failed": {data: inlinePNG(t, 4, 4), files: &fakeFileStore{err: errors.New("bucket down")}, want: domain.ErrFileStorageUnavailable},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := NewInlineImageService(test.files).Upload(t.Context(), test.data)

			require.ErrorIs(t, err, test.want)
			assert.Empty(t, test.files.files)
		})
	}
}

// Sin almacén, la imagen se valida igual: un archivo inválido responde 400
// y no 503, como el CV.
func TestInlineImageUploadWithoutStorage(t *testing.T) {
	service := NewInlineImageService(nil)

	_, err := service.Upload(t.Context(), inlinePNG(t, 4, 4))
	require.ErrorIs(t, err, domain.ErrFileStorageDisabled)

	_, err = service.Upload(t.Context(), []byte("text"))
	require.ErrorIs(t, err, domain.ErrInvalidInlineImage)
}
