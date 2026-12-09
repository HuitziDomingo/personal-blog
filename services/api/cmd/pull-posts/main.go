// Command pull-posts copia la colección posts de un MongoDB remoto (Atlas) al
// MongoDB local, para trabajar en local con el contenido real.
//
// Solo copia posts: ni usuarios, ni sesiones, ni comentarios, ni CV, ni el
// índice del RAG. Cada post se escribe por su _id y reemplaza al local con el
// mismo _id; un post local que no está en el origen no se toca. Si un slug ya
// existe en local con otro _id, no escribe nada.
//
// En el origen solo lee: la migración recibe una interfaz que únicamente sabe
// leer posts. El destino tiene que ser un MongoDB de esta máquina.
//
// Por defecto es un simulacro (-dry-run=true). Las URIs llegan en
// SOURCE_MONGO_URI y MONGO_URI, nunca como argumento, para que no aparezcan en
// la lista de procesos, y no se imprimen. Se corre a mano con
// make db-pull-posts. Nunca en CI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
)

const timeout = 5 * time.Minute

// options son los argumentos del comando.
type options struct {
	sourceURI string
	sourceDB  string
	targetURI string
	targetDB  string
	dryRun    bool
}

func main() {
	var opts options

	flag.StringVar(&opts.sourceDB, "source-db", "", "base de origen (Atlas)")
	flag.StringVar(&opts.targetDB, "target-db", "", "base local de destino")
	flag.BoolVar(&opts.dryRun, "dry-run", true, "solo informa; con -dry-run=false escribe en local")
	flag.Parse()

	opts.sourceURI = os.Getenv("SOURCE_MONGO_URI")
	opts.targetURI = os.Getenv("MONGO_URI")

	if err := run(context.Background(), opts, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "pull-posts:", redact(err.Error(), opts.sourceURI, opts.targetURI))
		os.Exit(1)
	}
}

func run(ctx context.Context, opts options, out io.Writer) error {
	if err := validate(opts); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	source, err := mongodb.Connect(ctx, opts.sourceURI, opts.sourceDB)
	if err != nil {
		// El error del driver puede incluir la URI: no se imprime.
		return errors.New("no se pudo conectar al origen con SOURCE_MONGO_URI y -source-db")
	}

	defer func() { _ = source.Disconnect(context.Background()) }()

	target, err := mongodb.Connect(ctx, opts.targetURI, opts.targetDB)
	if err != nil {
		return errors.New("no se pudo conectar al Mongo local con MONGO_URI y -target-db: ¿corriste make db-up?")
	}

	defer func() { _ = target.Disconnect(context.Background()) }()

	p := pull{
		source: mongodb.NewPostRepository(source),
		target: mongodb.NewPostRepository(target),
		dryRun: opts.dryRun,
		out:    out,
	}

	return p.run(ctx)
}

func validate(opts options) error {
	switch {
	case opts.sourceURI == "":
		return errors.New("falta SOURCE_MONGO_URI (la URI de Atlas; make db-pull-posts la lee de Secret Manager)")
	case opts.targetURI == "":
		return errors.New("falta MONGO_URI (la del Mongo local, de .env)")
	case opts.sourceDB == "":
		return errors.New("falta -source-db")
	case opts.targetDB == "":
		return errors.New("falta -target-db")
	case !isLocalMongo(opts.targetURI):
		return errors.New("MONGO_URI no es un MongoDB de esta máquina: el destino solo puede ser el Mongo local")
	case opts.sourceURI == opts.targetURI && opts.sourceDB == opts.targetDB:
		return errors.New("el origen y el destino son la misma base")
	}

	return nil
}

// isLocalMongo acepta solo mongodb:// con todos sus hosts en esta máquina.
// mongodb+srv:// (Atlas) nunca es local.
func isLocalMongo(uri string) bool {
	rest, ok := strings.CutPrefix(uri, "mongodb://")
	if !ok {
		return false
	}

	hosts, _, _ := strings.Cut(rest, "/")
	if at := strings.LastIndex(hosts, "@"); at >= 0 {
		hosts = hosts[at+1:]
	}

	hosts, _, _ = strings.Cut(hosts, "?")
	if hosts == "" {
		return false
	}

	for host := range strings.SplitSeq(hosts, ",") {
		name := host
		if strings.HasPrefix(host, "[") {
			name, _, _ = strings.Cut(strings.TrimPrefix(host, "["), "]")
		} else if i := strings.LastIndex(host, ":"); i >= 0 {
			name = host[:i]
		}

		if name != "localhost" && name != "127.0.0.1" && name != "::1" {
			return false
		}
	}

	return true
}

// redact quita las URIs de un mensaje de error, por si alguna capa la incluyó.
func redact(message string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "<uri>")
		}
	}

	return message
}
