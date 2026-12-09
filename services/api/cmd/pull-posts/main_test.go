package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
)

// fakeSource es el origen en memoria.
type fakeSource struct {
	posts []mongodb.RawPost
	err   error
}

func (f fakeSource) RawPosts(context.Context) ([]mongodb.RawPost, error) {
	return f.posts, f.err
}

// fakeTarget es el Mongo local en memoria.
type fakeTarget struct {
	posts   map[bson.ObjectID]mongodb.RawPost
	written []string
}

func newFakeTarget(posts ...mongodb.RawPost) *fakeTarget {
	f := &fakeTarget{posts: map[bson.ObjectID]mongodb.RawPost{}}
	for _, post := range posts {
		f.posts[post.ID] = post
	}

	return f
}

func (f *fakeTarget) RawPostsMatching(_ context.Context, ids []bson.ObjectID, slugs []string) ([]mongodb.RawPost, error) {
	var matched []mongodb.RawPost

	for _, post := range f.posts {
		if slices.Contains(ids, post.ID) || slices.Contains(slugs, post.Slug) {
			matched = append(matched, post)
		}
	}

	return matched, nil
}

func (f *fakeTarget) UpsertRawPost(_ context.Context, post mongodb.RawPost) error {
	f.posts[post.ID] = post
	f.written = append(f.written, post.Slug)

	return nil
}

var base = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func rawPost(id bson.ObjectID, slug, title string, updated time.Time) mongodb.RawPost {
	return mongodb.RawPost{
		ID:        id,
		Slug:      slug,
		Status:    "published",
		UpdatedAt: updated,
		Doc: bson.D{
			{Key: "_id", Value: id},
			{Key: "slug", Value: slug},
			{Key: "title", Value: title},
		},
	}
}

func TestPullDryRunWritesNothing(t *testing.T) {
	id := bson.NewObjectID()
	target := newFakeTarget()
	var out bytes.Buffer

	p := pull{source: fakeSource{posts: []mongodb.RawPost{rawPost(id, "arreglos", "A", base)}}, target: target, dryRun: true, out: &out}

	require.NoError(t, p.run(context.Background()))
	assert.Empty(t, target.written)
	assert.Contains(t, out.String(), "nuevo     arreglos")
	assert.Contains(t, out.String(), "Simulacro: no se escribió nada")
}

func TestPullCreatesReplacesAndSkipsUnchanged(t *testing.T) {
	newID, changedID, sameID, localOnlyID := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()

	target := newFakeTarget(
		rawPost(changedID, "cambiado", "viejo", base),
		rawPost(sameID, "igual", "igual", base),
		rawPost(localOnlyID, "solo-local", "borrador", base),
	)
	source := fakeSource{posts: []mongodb.RawPost{
		rawPost(newID, "nuevo", "n", base),
		rawPost(changedID, "cambiado", "nuevo título", base.Add(time.Hour)),
		rawPost(sameID, "igual", "igual", base),
	}}
	var out bytes.Buffer

	require.NoError(t, pull{source: source, target: target, out: &out}.run(context.Background()))

	assert.ElementsMatch(t, []string{"nuevo", "cambiado"}, target.written)
	assert.Equal(t, "nuevo título", target.posts[changedID].Doc[2].Value)
	assert.Contains(t, target.posts, localOnlyID, "un post solo local no se toca")
	assert.Contains(t, out.String(), "Listo: 2 post(s) escritos")
}

func TestPullWarnsWhenLocalCopyIsNewer(t *testing.T) {
	id := bson.NewObjectID()
	target := newFakeTarget(rawPost(id, "post", "editado en local", base.Add(time.Hour)))
	var out bytes.Buffer

	p := pull{source: fakeSource{posts: []mongodb.RawPost{rawPost(id, "post", "atlas", base)}}, target: target, dryRun: true, out: &out}

	require.NoError(t, p.run(context.Background()))
	assert.Contains(t, out.String(), "reemplaza post [published] (la copia local es más reciente")
}

func TestPullSlugConflictWritesNothing(t *testing.T) {
	target := newFakeTarget(rawPost(bson.NewObjectID(), "arreglos", "local", base))
	source := fakeSource{posts: []mongodb.RawPost{
		rawPost(bson.NewObjectID(), "otro", "o", base),
		rawPost(bson.NewObjectID(), "arreglos", "atlas", base),
	}}
	var out bytes.Buffer

	err := pull{source: source, target: target, out: &out}.run(context.Background())

	require.ErrorContains(t, err, "1 conflicto(s) de slug")
	assert.Empty(t, target.written)
	assert.Contains(t, out.String(), "conflicto arreglos")
}

func TestPullSourceError(t *testing.T) {
	boom := errors.New("boom")

	err := pull{source: fakeSource{err: boom}, target: newFakeTarget(), out: &bytes.Buffer{}}.run(context.Background())

	require.ErrorIs(t, err, boom)
}

func TestValidate(t *testing.T) {
	ok := options{sourceURI: "mongodb+srv://cluster.example.net/", sourceDB: "personal_blog", targetURI: "mongodb://127.0.0.1:27017", targetDB: "personal_blog"}
	require.NoError(t, validate(ok))

	cases := map[string]func(o *options){
		"SOURCE_MONGO_URI": func(o *options) { o.sourceURI = "" },
		"MONGO_URI":        func(o *options) { o.targetURI = "" },
		"-source-db":       func(o *options) { o.sourceDB = "" },
		"-target-db":       func(o *options) { o.targetDB = "" },
		"esta máquina":     func(o *options) { o.targetURI = "mongodb+srv://cluster.example.net/" },
		"misma base":       func(o *options) { o.sourceURI = o.targetURI },
	}

	for want, mutate := range cases {
		opts := ok
		mutate(&opts)
		assert.ErrorContains(t, validate(opts), want)
	}
}

func TestIsLocalMongo(t *testing.T) {
	cases := map[string]bool{
		"mongodb://127.0.0.1:27017":           true,
		"mongodb://localhost/?replicaSet=rs0": true,
		"mongodb://user@[::1]:27017/personal": true,
		"mongodb+srv://cluster.mongodb.net/":  false,
		"mongodb://localhost,db.example.com":  false,
		"mongodb://":                          false,
	}

	for uri, local := range cases {
		assert.Equal(t, local, isLocalMongo(uri), uri)
	}
}

func TestRedact(t *testing.T) {
	assert.Equal(t, "falló <uri>", redact("falló mongodb+srv://secreto", "mongodb+srv://secreto", ""))
}
