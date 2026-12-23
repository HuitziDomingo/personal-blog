package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

const (
	uploadedCoverPath = coverPostPath + "/uploaded"
	testUploadedURL   = "https://storage.googleapis.com/bucket/images/0123456789abcdef01234567.png"
)

// fakeUploadedCovers simula el service y registra lo que recibe.
type fakeUploadedCovers struct {
	mu       sync.Mutex
	err      error
	received []service.UploadedCover
	postIDs  []string
}

func (f *fakeUploadedCovers) SetUploaded(_ context.Context, postID string, cover service.UploadedCover) (*domain.Post, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.postIDs = append(f.postIDs, postID)
	f.received = append(f.received, cover)
	if f.err != nil {
		return nil, f.err
	}

	post := newTestPost()
	post.Cover = &domain.Cover{URL: cover.URL, Alt: cover.Alt, AIGenerated: cover.AIGenerated, BlurDataURL: testBlurDataURL}

	return post, nil
}

func uploadedCoversRouter(t *testing.T, covers *fakeUploadedCovers) *gin.Engine {
	t.Helper()

	cfg := testRouterConfig()
	cfg.UploadedCovers = covers

	return newTestRouterWith(t, cfg)
}

func uploadedCoverBody(url, alt string, aiGenerated bool) string {
	return fmt.Sprintf(`{"url":%q,"alt":%q,"aiGenerated":%t}`, url, alt, aiGenerated)
}

func TestSetUploadedCover(t *testing.T) {
	for _, aiGenerated := range []bool{false, true} {
		t.Run(fmt.Sprint(aiGenerated), func(t *testing.T) {
			covers := &fakeUploadedCovers{}

			response := send(uploadedCoversRouter(t, covers), http.MethodPut, uploadedCoverPath, uploadedCoverBody(testUploadedURL, "Un faro.", aiGenerated), adminSession())

			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), fmt.Sprintf(`"cover":{"aiGenerated":%t,"alt":"Un faro.","blurDataUrl":"%s","url":"%s"}`, aiGenerated, testBlurDataURL, testUploadedURL))
			assert.Equal(t, []string{testPostID}, covers.postIDs)
			assert.Equal(t, []service.UploadedCover{{URL: testUploadedURL, Alt: "Un faro.", AIGenerated: aiGenerated}}, covers.received)
		})
	}
}

func TestSetUploadedCoverRejectsBodiesAgainstTheContract(t *testing.T) {
	for name, body := range map[string]string{
		"sin aiGenerated":   fmt.Sprintf(`{"url":%q,"alt":"Faro."}`, testUploadedURL),
		"aiGenerated texto": fmt.Sprintf(`{"url":%q,"alt":"Faro.","aiGenerated":"yes"}`, testUploadedURL),
		"sin url":           `{"alt":"Faro.","aiGenerated":false}`,
		"alt vacío":         uploadedCoverBody(testUploadedURL, "", false),
		"alt con símbolos":  uploadedCoverBody(testUploadedURL, "<img src=x>", false),
		"alt largo":         uploadedCoverBody(testUploadedURL, strings.Repeat("a", 251), false),
	} {
		t.Run(name, func(t *testing.T) {
			covers := &fakeUploadedCovers{}

			response := send(uploadedCoversRouter(t, covers), http.MethodPut, uploadedCoverPath, body, adminSession())

			requireProblem(t, response, http.StatusBadRequest)
			assert.Empty(t, covers.received)
		})
	}
}

// El cuerpo es JSON pequeño: usa MAX_BODY_BYTES (1 KiB en los tests), no el
// límite de acceptCover.
func TestSetUploadedCoverUsesTheGeneralBodyLimit(t *testing.T) {
	covers := &fakeUploadedCovers{}

	response := send(uploadedCoversRouter(t, covers), http.MethodPut, uploadedCoverPath, uploadedCoverBody(testUploadedURL, "Faro.", false)+strings.Repeat(" ", testMaxBodyBytes), adminSession())

	requireProblem(t, response, http.StatusRequestEntityTooLarge)
	assert.Empty(t, covers.received)
}

func TestSetUploadedCoverRequiresAnAdminSession(t *testing.T) {
	for name, tt := range map[string]struct {
		headers map[string]string
		status  int
	}{
		"sin sesión":     {status: http.StatusUnauthorized},
		"no es admin":    {headers: withCookies(accessCookie(editorAccessToken)), status: http.StatusForbidden},
		"Origin ajeno":   {headers: withOrigin(adminSession(), "https://evil.example"), status: http.StatusForbidden},
		"sesión forjada": {headers: withCookies(accessCookie("forged")), status: http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			covers := &fakeUploadedCovers{}

			response := send(uploadedCoversRouter(t, covers), http.MethodPut, uploadedCoverPath, uploadedCoverBody(testUploadedURL, "Faro.", false), tt.headers)

			requireProblem(t, response, tt.status)
			assert.Empty(t, covers.received)
		})
	}
}

func TestSetUploadedCoverErrorsAreProblems(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		detail string
	}{
		{fmt.Errorf("wrapped: %w", domain.ErrInvalidUploadedCover), http.StatusBadRequest, domain.ErrInvalidUploadedCover.Error()},
		{fmt.Errorf("wrapped: %w", domain.ErrInvalidInput), http.StatusBadRequest, detailInvalidPost},
		{domain.ErrNotFound, http.StatusNotFound, ""},
		{fmt.Errorf("wrapped: %w", domain.ErrFileStorageDisabled), http.StatusServiceUnavailable, detailFileStorageDisabled},
		{fmt.Errorf("%w: %w", domain.ErrFileStorageUnavailable, errors.New("gcs get: status 403")), http.StatusServiceUnavailable, detailFileStorageUnavailable},
	} {
		t.Run(tt.err.Error(), func(t *testing.T) {
			covers := &fakeUploadedCovers{err: tt.err}

			response := send(uploadedCoversRouter(t, covers), http.MethodPut, uploadedCoverPath, uploadedCoverBody(testUploadedURL, "Faro.", false), adminSession())

			problem := requireProblem(t, response, tt.status)
			if tt.detail == "" {
				assert.Nil(t, problem.Detail)

				return
			}

			require.NotNil(t, problem.Detail)
			assert.Equal(t, tt.detail, *problem.Detail, "the cause never reaches the client")
		})
	}
}

// Asignar una portada cuenta en el límite por usuario de ADR-016, sin uno
// propio.
func TestSetUploadedCoverSpendsTheUserBucket(t *testing.T) {
	cfg := testRouterConfig()
	cfg.RateLimits.User = RateLimit{PerMinute: 1, Burst: 1}
	router := newTestRouterWith(t, cfg)
	body := uploadedCoverBody(testUploadedURL, "Faro.", false)

	require.Equal(t, http.StatusOK, send(router, http.MethodPut, uploadedCoverPath, body, adminSession()).Code)
	requireProblem(t, send(router, http.MethodPut, uploadedCoverPath, body, adminSession()), http.StatusTooManyRequests)
}
