package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
)

const (
	postID  = "6b0733fa13e979ace2fea96e"
	baseURL = "https://storage.googleapis.com/bucket-de-prueba"
)

// webp y png son cabeceras mínimas que http.DetectContentType reconoce.
var (
	webp = []byte("RIFF\x00\x00\x00\x00WEBPVP8 imagen-de-prueba")
	png  = []byte("\x89PNG\r\n\x1a\nimagen-de-prueba")
)

// fakePosts es un repositorio en memoria (ADR-015).
type fakePosts struct {
	posts   []mongodb.PostContent
	edited  map[string]string // contenido que el autor cambió entre la lectura y la escritura
	written map[string]string
}

func (f *fakePosts) PostContents(context.Context) ([]mongodb.PostContent, error) {
	return f.posts, nil
}

func (f *fakePosts) ReplaceContentIfUnchanged(_ context.Context, id, previous, content string) (bool, error) {
	if _, edited := f.edited[id]; edited {
		return false, nil
	}

	for i, post := range f.posts {
		if post.ID == id && post.Content == previous {
			f.posts[i].Content = content
			f.written[id] = content

			return true, nil
		}
	}

	return false, nil
}

func publicDir(t *testing.T, files map[string][]byte) string {
	t.Helper()

	dir := t.TempDir()
	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, data, 0o600))
	}

	return dir
}

func newMigration(posts *fakePosts, public, target string, dryRun bool, out *bytes.Buffer) migration {
	return migration{
		posts:         posts,
		files:         dirUploader{dir: target},
		publicDir:     public,
		publicBaseURL: baseURL,
		dryRun:        dryRun,
		out:           out,
	}
}

const backendAPI = "Intro\n\n" +
	"![Terminal con yarn init](/img/blog/init.webp)\n\n" +
	"Un [link a la misma ruta](/img/blog/init.webp) no es una imagen.\n\n" +
	"![Table Plus](/img/blog/tableplus.png \"título\")\n\n" +
	"<img alt=\"html\" src=\"/img/blog/init.webp\">\n\n" +
	"![externa](https://example.com/a.webp)\n"

func TestMigrationRewritesSiteImagesToTheBucket(t *testing.T) {
	public := publicDir(t, map[string][]byte{"img/blog/init.webp": webp, "img/blog/tableplus.png": png})
	target := t.TempDir()
	posts := &fakePosts{
		posts:   []mongodb.PostContent{{ID: postID, Slug: "backend-api", Content: backendAPI}, {ID: "6b0733fa13e979ace2fea96d", Slug: "arreglos", Content: "sin imágenes"}},
		written: map[string]string{},
	}

	var out bytes.Buffer
	require.NoError(t, newMigration(posts, public, target, false, &out).run(t.Context()))

	content := posts.written[postID]
	initURL := baseURL + "/posts/" + postID + "/"
	assert.Contains(t, content, "![Terminal con yarn init]("+initURL)
	assert.Contains(t, content, "[link a la misma ruta](/img/blog/init.webp)", "links are not images")
	assert.Contains(t, content, ".png \"título\")", "the title survives")
	assert.Contains(t, content, "<img alt=\"html\" src=\""+initURL)
	assert.Contains(t, content, "![externa](https://example.com/a.webp)")
	assert.NotContains(t, posts.written, "6b0733fa13e979ace2fea96d", "a post without site images is not written")
	assert.Equal(t, 3, strings.Count(content, baseURL+"/posts/"))

	uploaded, err := filepath.Glob(filepath.Join(target, "posts", postID, "*"))
	require.NoError(t, err)
	assert.Len(t, uploaded, 2, "the same image is uploaded once")

	out.Reset()
	require.NoError(t, newMigration(posts, public, target, false, &out).run(t.Context()))
	assert.Contains(t, out.String(), "nada que hacer", "a second run changes nothing")
}

func TestMigrationDryRunWritesNothing(t *testing.T) {
	public := publicDir(t, map[string][]byte{"img/blog/init.webp": webp, "img/blog/tableplus.png": png})
	target := t.TempDir()
	posts := &fakePosts{posts: []mongodb.PostContent{{ID: postID, Slug: "backend-api", Content: backendAPI}}, written: map[string]string{}}

	var out bytes.Buffer
	require.NoError(t, newMigration(posts, public, target, true, &out).run(t.Context()))

	assert.Empty(t, posts.written)
	assert.Equal(t, backendAPI, posts.posts[0].Content)
	entries, err := os.ReadDir(target)
	require.NoError(t, err)
	assert.Empty(t, entries)
	assert.Contains(t, out.String(), "simulacro")
	assert.Contains(t, out.String(), "se reescribirían 2 URLs")
}

func TestMigrationWritesNothingWhenAFileIsMissing(t *testing.T) {
	public := publicDir(t, map[string][]byte{"img/blog/init.webp": webp})
	target := t.TempDir()
	posts := &fakePosts{posts: []mongodb.PostContent{{ID: postID, Slug: "backend-api", Content: backendAPI}}, written: map[string]string{}}

	var out bytes.Buffer
	err := newMigration(posts, public, target, false, &out).run(t.Context())

	require.Error(t, err)
	assert.Contains(t, out.String(), "/img/blog/tableplus.png: no está en")
	assert.Empty(t, posts.written)
	entries, err := os.ReadDir(target)
	require.NoError(t, err)
	assert.Empty(t, entries, "nothing is uploaded either")
}

func TestMigrationRejectsAFileThatIsNotTheImageItClaims(t *testing.T) {
	public := publicDir(t, map[string][]byte{"img/blog/init.webp": []byte("<html>no es una imagen</html>")})
	posts := &fakePosts{posts: []mongodb.PostContent{{ID: postID, Slug: "p", Content: "![a](/img/blog/init.webp)"}}, written: map[string]string{}}

	var out bytes.Buffer
	require.Error(t, newMigration(posts, public, t.TempDir(), false, &out).run(t.Context()))
	assert.Contains(t, out.String(), "el contenido es text/html")
}

func TestMigrationNeverOverwritesAnEditedPost(t *testing.T) {
	public := publicDir(t, map[string][]byte{"img/blog/init.webp": webp})
	posts := &fakePosts{
		posts:   []mongodb.PostContent{{ID: postID, Slug: "backend-api", Content: "![a](/img/blog/init.webp)"}},
		edited:  map[string]string{postID: "editado"},
		written: map[string]string{},
	}

	var out bytes.Buffer
	require.NoError(t, newMigration(posts, public, t.TempDir(), false, &out).run(t.Context()))
	assert.Empty(t, posts.written)
	assert.Contains(t, out.String(), "no se pisa")
}

func TestImageURLsOnlyTakesSitePaths(t *testing.T) {
	content := "![a](/img/a.webp) ![b](//cdn.example.com/b.webp) ![c](https://x.dev/c.webp) " +
		"![d](img/d.webp) ![e](/img/e.webp?v=1) ![f](</img/f.webp>) <IMG SRC='/img/g.png'>"

	assert.Equal(t, []string{"/img/a.webp", "/img/f.webp", "/img/g.png"}, imageURLs(content))
}

func TestCheckFileRejectsPathsOutsidePublic(t *testing.T) {
	public := publicDir(t, map[string][]byte{"img/a.webp": webp})

	for _, raw := range []string{"/img/../../secret.webp", "/img/./a.webp", "/img/a.txt"} {
		_, problem := checkFile(public, postID, raw)
		assert.NotEmpty(t, problem, raw)
	}

	file, problem := checkFile(public, postID, "/img/a.webp")
	assert.Empty(t, problem)
	assert.Regexp(t, keyPattern, file.key)
	assert.Equal(t, "image/webp", file.contentType)
}

func TestValidate(t *testing.T) {
	valid := options{mongoURI: "mongodb://x", database: "personal_blog", bucket: "huitzi-blog-files-01", publicDir: "public"}
	require.NoError(t, validate(valid))

	for name, change := range map[string]func(*options){
		"without uri":    func(o *options) { o.mongoURI = "" },
		"without db":     func(o *options) { o.database = "" },
		"invalid bucket": func(o *options) { o.bucket = "gs://Bucket" },
		"without public": func(o *options) { o.publicDir = "" },
	} {
		opts := valid
		change(&opts)
		assert.Error(t, validate(opts), name)
	}
}
