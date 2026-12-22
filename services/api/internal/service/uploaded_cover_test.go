package service

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/files/localdisk"
)

const uploadedPNGKey = "images/0123456789abcdef01234567.png"

var uploadedCoverNow = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

// uploadedCoverFixture es un post guardado y un almacén con una imagen
// subida de 1024 × 576 en uploadedPNGKey.
func uploadedCoverFixture(t *testing.T) (*UploadedCoverService, *fakePostRepository, *fakeFileStore, string) {
	t.Helper()

	posts := newFakePostRepository()
	post := &domain.Post{Title: "Post", Slug: "post", Content: "x", Status: domain.PostStatusDraft}
	require.NoError(t, posts.Create(t.Context(), post))

	files := &fakeFileStore{files: map[string]domain.StoredFile{
		uploadedPNGKey: {Key: uploadedPNGKey, ContentType: "image/png", Data: inlinePNG(t, 1024, 576)},
	}}

	return NewUploadedCoverService(posts, files, func() time.Time { return uploadedCoverNow }), posts, files, post.ID
}

func TestSetUploadedCover(t *testing.T) {
	for _, aiGenerated := range []bool{false, true} {
		service, posts, _, id := uploadedCoverFixture(t)

		post, err := service.SetUploaded(t.Context(), id, UploadedCover{
			URL: fakeFilesBaseURL + uploadedPNGKey, Alt: "  Un faro al amanecer  ", AIGenerated: aiGenerated,
		})

		require.NoError(t, err)
		require.NotNil(t, post.Cover)
		assert.Equal(t, fakeFilesBaseURL+uploadedPNGKey, post.Cover.URL)
		assert.Equal(t, "Un faro al amanecer", post.Cover.Alt)
		assert.Equal(t, aiGenerated, post.Cover.AIGenerated, "the author's checkbox, as sent")
		assert.Regexp(t, `^data:image/png;base64,`, post.Cover.BlurDataURL)
		assert.Equal(t, uploadedCoverNow, post.UpdatedAt)

		stored, err := posts.GetByID(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, post.Cover, stored.Cover)
	}
}

func TestSetUploadedCoverReplacesAnAIGeneratedCover(t *testing.T) {
	service, posts, _, id := uploadedCoverFixture(t)
	posts.posts[id].Cover = &domain.Cover{URL: "https://files.example/covers/a/b.webp", Alt: "Vieja", AIGenerated: true}

	post, err := service.SetUploaded(t.Context(), id, UploadedCover{URL: fakeFilesBaseURL + uploadedPNGKey, Alt: "Nueva"})

	require.NoError(t, err)
	assert.False(t, post.Cover.AIGenerated)
	assert.Equal(t, "Nueva", post.Cover.Alt)
}

func TestSetUploadedCoverRejectsURLsThatAreNotUploadedImages(t *testing.T) {
	for name, url := range map[string]string{
		"other domain":     "https://evil.example/" + uploadedPNGKey,
		"other folder":     fakeFilesBaseURL + "cv/es/0123456789abcdef01234567.pdf",
		"ai cover folder":  fakeFilesBaseURL + "covers/0123456789abcdef01234567/0123456789abcdef01234567.png",
		"webp extension":   fakeFilesBaseURL + "images/0123456789abcdef01234567.webp",
		"short hash":       fakeFilesBaseURL + "images/0123.png",
		"query":            fakeFilesBaseURL + uploadedPNGKey + "?x=1",
		"fragment":         fakeFilesBaseURL + uploadedPNGKey + "#x",
		"path traversal":   fakeFilesBaseURL + "images/../" + uploadedPNGKey,
		"not uploaded yet": fakeFilesBaseURL + "images/ffffffffffffffffffffffff.png",
		"empty":            "",
	} {
		t.Run(name, func(t *testing.T) {
			service, posts, _, id := uploadedCoverFixture(t)

			_, err := service.SetUploaded(t.Context(), id, UploadedCover{URL: url, Alt: "Faro"})

			require.ErrorIs(t, err, domain.ErrInvalidUploadedCover)
			assert.Nil(t, posts.posts[id].Cover)
		})
	}
}

func TestSetUploadedCoverRejectsImagesThatAreNotUsableCovers(t *testing.T) {
	for name, data := range map[string][]byte{
		"short side below 512": inlinePNG(t, 1024, 511),
		"jpeg under a png key": testJPEG(t, 1024, 576),
		"not an image":         []byte("<svg onload=alert(1)>"),
	} {
		t.Run(name, func(t *testing.T) {
			service, posts, files, id := uploadedCoverFixture(t)
			files.files[uploadedPNGKey] = domain.StoredFile{Key: uploadedPNGKey, ContentType: "image/png", Data: data}

			_, err := service.SetUploaded(t.Context(), id, UploadedCover{URL: fakeFilesBaseURL + uploadedPNGKey, Alt: "Faro"})

			require.ErrorIs(t, err, domain.ErrInvalidUploadedCover)
			assert.Nil(t, posts.posts[id].Cover)
		})
	}
}

func TestSetUploadedCoverValidatesTheAlt(t *testing.T) {
	for name, alt := range map[string]string{"empty": "  ", "markup": "<b>faro</b>"} {
		t.Run(name, func(t *testing.T) {
			service, _, _, id := uploadedCoverFixture(t)

			_, err := service.SetUploaded(t.Context(), id, UploadedCover{URL: fakeFilesBaseURL + uploadedPNGKey, Alt: alt})

			require.ErrorIs(t, err, domain.ErrInvalidInput)
		})
	}
}

func TestSetUploadedCoverOnAMissingPost(t *testing.T) {
	service, _, _, _ := uploadedCoverFixture(t)

	_, err := service.SetUploaded(t.Context(), "missing", UploadedCover{URL: fakeFilesBaseURL + uploadedPNGKey, Alt: "Faro"})

	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestSetUploadedCoverWithoutFileStorage(t *testing.T) {
	posts := newFakePostRepository()
	service := NewUploadedCoverService(posts, nil, time.Now)

	_, err := service.SetUploaded(t.Context(), "any", UploadedCover{URL: fakeFilesBaseURL + uploadedPNGKey, Alt: "Faro"})

	require.ErrorIs(t, err, domain.ErrFileStorageDisabled)
}

func TestSetUploadedCoverWhenTheStoreFailsToRead(t *testing.T) {
	service, posts, files, id := uploadedCoverFixture(t)
	files.getErr = errors.New("connection reset")

	_, err := service.SetUploaded(t.Context(), id, UploadedCover{URL: fakeFilesBaseURL + uploadedPNGKey, Alt: "Faro"})

	require.ErrorIs(t, err, domain.ErrFileStorageUnavailable)
	assert.NotErrorIs(t, err, domain.ErrInvalidUploadedCover)
	assert.Nil(t, posts.posts[id].Cover)
}

// Los dos pasos con el almacén en disco de desarrollo: la URL que devuelve la
// subida de ADR-040 es justo la que acepta la asignación.
func TestUploadThenAssignWithTheLocalStore(t *testing.T) {
	store, err := localdisk.New(t.TempDir(), "http://localhost:8080/media")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	posts := newFakePostRepository()
	post := &domain.Post{Title: "Post", Slug: "post", Content: "x", Status: domain.PostStatusDraft}
	require.NoError(t, posts.Create(t.Context(), post))

	uploaded, err := NewInlineImageService(store).Upload(t.Context(), inlinePNG(t, 800, 600))
	require.NoError(t, err)

	assigned, err := NewUploadedCoverService(posts, store, time.Now).SetUploaded(t.Context(), post.ID, UploadedCover{URL: uploaded.URL, Alt: "Faro"})

	require.NoError(t, err)
	assert.Equal(t, uploaded.URL, assigned.Cover.URL)
	assert.NotEmpty(t, assigned.Cover.BlurDataURL)

	small, err := NewInlineImageService(store).Upload(t.Context(), inlinePNG(t, 600, 400))
	require.NoError(t, err)

	_, err = NewUploadedCoverService(posts, store, time.Now).SetUploaded(t.Context(), post.ID, UploadedCover{URL: small.URL, Alt: "Faro"})
	require.ErrorIs(t, err, domain.ErrInvalidUploadedCover, "400 px is below the 512 px minimum")
}
