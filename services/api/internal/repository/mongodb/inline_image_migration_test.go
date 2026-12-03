package mongodb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostContentsListsEveryStatus(t *testing.T) {
	repository := newTestPostRepository(t)
	draft := newPost("b-draft")
	draft.Content = "borrador"
	published := newPublishedPost("a-published", postTestTime)
	published.Content = "![a](/img/blog/a.webp)"
	createPosts(t, repository, draft, published)

	contents, err := repository.PostContents(t.Context())
	require.NoError(t, err)

	require.Len(t, contents, 2)
	assert.Equal(t, PostContent{ID: published.ID, Slug: "a-published", Content: "![a](/img/blog/a.webp)"}, contents[0])
	assert.Equal(t, "b-draft", contents[1].Slug)
}

func TestReplaceContentIfUnchanged(t *testing.T) {
	repository := newTestPostRepository(t)
	post := newPost("backend-api")
	post.Content = "old"
	createPosts(t, repository, post)

	replaced, err := repository.ReplaceContentIfUnchanged(t.Context(), post.ID, "old", "new")
	require.NoError(t, err)
	assert.True(t, replaced)

	got, err := repository.GetBySlug(t.Context(), "backend-api")
	require.NoError(t, err)
	assert.Equal(t, "new", got.Content)
	assert.Equal(t, post.UpdatedAt, got.UpdatedAt, "a data migration does not touch updated_at")

	replaced, err = repository.ReplaceContentIfUnchanged(t.Context(), post.ID, "old", "newer")
	require.NoError(t, err)
	assert.False(t, replaced, "content edited since it was read is never overwritten")

	got, err = repository.GetBySlug(t.Context(), "backend-api")
	require.NoError(t, err)
	assert.Equal(t, "new", got.Content)
}

func TestReplaceContentIfUnchangedRejectsInvalidID(t *testing.T) {
	repository := newTestPostRepository(t)

	_, err := repository.ReplaceContentIfUnchanged(t.Context(), "nope", "a", "b")
	require.Error(t, err)
}
