// Command migrate-inline-images copia al bucket de GCS las imágenes en línea
// de los posts que apuntan a archivos del propio sitio (/img/blog/..., de la
// web anterior) y reescribe sus URLs a las del bucket (BLOG-181).
//
// Una ruta relativa al sitio solo funciona en huitzi.xyz, que sirve
// apps/web/public; en el admin resuelve a admin.huitzi.xyz, que responde
// index.html, y la vista previa muestra el texto alternativo. Con la URL del
// bucket la imagen carga en los dos.
//
// Es idempotente: una URL que ya es absoluta no se toca, la clave del bucket
// depende del contenido del archivo (no se vuelve a subir otro) y el contenido
// se reescribe solo si no cambió desde que se leyó. Si falta algún archivo en
// public/, no escribe nada. No cambia updated_at.
//
// Por defecto es un simulacro (-dry-run=true). La URI llega en
// MIGRATE_MONGO_URI, nunca como argumento, y no se imprime; tampoco lee
// MONGO_URI de .env. Se corre a mano con make api-migrate-inline-images.
// Nunca en CI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"time"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/files/gcs"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
)

const timeout = 5 * time.Minute

// bucketName son los nombres de bucket de GCS sin puntos.
var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,61}[a-z0-9]$`)

// options son los argumentos del comando.
type options struct {
	mongoURI       string
	database       string
	bucket         string
	publicDir      string
	targetFilesDir string
	dryRun         bool
}

func main() {
	var opts options

	flag.StringVar(&opts.database, "db", "", "nombre de la base (obligatorio)")
	flag.StringVar(&opts.bucket, "bucket", "", "bucket de destino de las imágenes (obligatorio)")
	flag.StringVar(&opts.publicDir, "public-dir", "../../apps/web/public", "directorio public/ de apps/web")
	flag.StringVar(&opts.targetFilesDir, "target-files-dir", "", "solo para pruebas: copia los archivos a este directorio en lugar del bucket")
	flag.BoolVar(&opts.dryRun, "dry-run", true, "solo informar, sin escribir; -dry-run=false escribe")
	flag.Parse()

	opts.mongoURI = os.Getenv("MIGRATE_MONGO_URI")

	if err := run(context.Background(), opts, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "migrate-inline-images:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, opts options, out io.Writer) error {
	if err := validate(opts); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := mongodb.Connect(ctx, opts.mongoURI, opts.database)
	if err != nil {
		// El error del driver puede incluir la URI: no se imprime.
		return errors.New("no se pudo conectar a MongoDB con MIGRATE_MONGO_URI y -db")
	}

	defer func() { _ = client.Disconnect(context.Background()) }()

	var files uploader = gcloudUploader{bucket: opts.bucket}
	if opts.targetFilesDir != "" {
		files = dirUploader{dir: opts.targetFilesDir}
	}

	m := migration{
		posts:         mongodb.NewPostRepository(client),
		files:         files,
		publicDir:     opts.publicDir,
		publicBaseURL: gcs.DefaultPublicURL + "/" + opts.bucket,
		dryRun:        opts.dryRun,
		out:           out,
	}

	return m.run(ctx)
}

func validate(opts options) error {
	switch {
	case opts.mongoURI == "":
		return errors.New("falta MIGRATE_MONGO_URI: el comando no tiene URI por defecto")
	case opts.database == "":
		return errors.New("falta -db")
	case !bucketName.MatchString(opts.bucket):
		return fmt.Errorf("-bucket %q no es un nombre de bucket válido", opts.bucket)
	case opts.publicDir == "":
		return errors.New("falta -public-dir")
	}

	return nil
}

// postStore es lo que el comando necesita del repositorio.
type postStore interface {
	PostContents(ctx context.Context) ([]mongodb.PostContent, error)
	ReplaceContentIfUnchanged(ctx context.Context, id, previous, content string) (bool, error)
}

type migration struct {
	posts         postStore
	files         uploader
	publicDir     string
	publicBaseURL string
	dryRun        bool
	out           io.Writer
}

func (m migration) run(ctx context.Context) error {
	if m.dryRun {
		if err := report(m.out, "simulacro: no se sube ni se escribe nada (DRY_RUN=0 para aplicar)"); err != nil {
			return err
		}
	}

	posts, err := m.posts.PostContents(ctx)
	if err != nil {
		return fmt.Errorf("leer los posts: %w", err)
	}

	plans, problems := buildPlan(posts, m.publicDir, m.publicBaseURL)
	if len(problems) > 0 {
		for _, problem := range problems {
			if err := report(m.out, "ERROR %s", problem); err != nil {
				return err
			}
		}

		return fmt.Errorf("%d imágenes con problemas: no se escribió nada", len(problems))
	}

	if len(plans) == 0 {
		return report(m.out, "ningún post tiene imágenes con rutas del sitio: nada que hacer")
	}

	for _, plan := range plans {
		if err := m.apply(ctx, plan); err != nil {
			return err
		}
	}

	return nil
}

// apply sube las imágenes de un post y después reescribe su contenido: si la
// escritura falla, las imágenes ya están en el bucket y otra corrida termina.
func (m migration) apply(ctx context.Context, plan postPlan) error {
	urls := make([]string, 0, len(plan.images))
	for raw := range plan.images {
		urls = append(urls, raw)
	}

	sort.Strings(urls)

	for _, raw := range urls {
		file := plan.images[raw]
		status := "se subiría"

		if !m.dryRun {
			result, err := m.files.Upload(ctx, file)
			if err != nil {
				return fmt.Errorf("%s: %w", plan.post.Slug, err)
			}

			status = string(result)
		}

		if err := report(m.out, "%-14s %s -> %s (%s)", plan.post.Slug, raw, m.files.Describe(file.key), status); err != nil {
			return err
		}
	}

	if m.dryRun {
		return report(m.out, "%-14s contenido: se reescribirían %d URLs", plan.post.Slug, len(urls))
	}

	replaced, err := m.posts.ReplaceContentIfUnchanged(ctx, plan.post.ID, plan.post.Content, plan.content)
	if err != nil {
		return fmt.Errorf("%s: %w", plan.post.Slug, err)
	}

	if !replaced {
		return report(m.out, "%-14s contenido: cambió mientras corría, no se pisa; vuelve a correr el comando", plan.post.Slug)
	}

	return report(m.out, "%-14s contenido: %d URLs reescritas", plan.post.Slug, len(urls))
}
