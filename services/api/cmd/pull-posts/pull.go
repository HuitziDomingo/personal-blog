package main

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/repository/mongodb"
)

// sourceReader es lo único que el comando hace en el origen: leer posts.
type sourceReader interface {
	RawPosts(ctx context.Context) ([]mongodb.RawPost, error)
}

// targetStore es lo que el comando lee y escribe en el Mongo local.
type targetStore interface {
	RawPostsMatching(ctx context.Context, ids []bson.ObjectID, slugs []string) ([]mongodb.RawPost, error)
	UpsertRawPost(ctx context.Context, post mongodb.RawPost) error
}

// action es lo que se hace con un post del origen.
type action string

const (
	actionCreate    action = "nuevo"
	actionReplace   action = "reemplaza"
	actionUnchanged action = "igual"
)

// step es un post del origen con lo que se hará con él.
type step struct {
	post   mongodb.RawPost
	action action
	// newerLocal indica que la copia local se editó después que la del origen
	// y que se pierde esa edición.
	newerLocal bool
}

// pull es una corrida del comando.
type pull struct {
	source sourceReader
	target targetStore
	dryRun bool
	out    io.Writer
}

// run arma el plan, lo informa y, fuera del simulacro y sin conflictos, lo
// aplica.
func (p pull) run(ctx context.Context) error {
	posts, err := p.source.RawPosts(ctx)
	if err != nil {
		return fmt.Errorf("leer el origen: %w", err)
	}

	steps, conflicts, err := p.plan(ctx, posts)
	if err != nil {
		return err
	}

	r := reporter{out: p.out}

	if p.dryRun {
		r.line("Simulacro (DRY_RUN=1): no se escribe nada.")
	} else {
		r.line("Escritura real (DRY_RUN=0) en el Mongo local.")
	}

	r.linef("\nPosts en el origen: %d.", len(posts))

	for _, s := range steps {
		note := ""
		if s.newerLocal {
			note = " (la copia local es más reciente: se pierde esa edición)"
		}

		r.linef("  %-9s %s [%s]%s", s.action, s.post.Slug, s.post.Status, note)
	}

	for _, c := range conflicts {
		r.linef("  conflicto %s", c)
	}

	if len(conflicts) > 0 {
		return r.done(fmt.Errorf("%d conflicto(s) de slug: no se escribe nada", len(conflicts)))
	}

	if p.dryRun {
		r.line("\nSimulacro: no se escribió nada. Para escribir, DRY_RUN=0.")

		return r.err
	}

	written := 0

	for _, s := range steps {
		if s.action == actionUnchanged {
			continue
		}

		if err := p.target.UpsertRawPost(ctx, s.post); err != nil {
			return r.done(fmt.Errorf("escribir %s: %w", s.post.Slug, err))
		}

		written++
	}

	r.linef("\nListo: %d post(s) escritos en local.", written)

	return r.err
}

// plan compara cada post del origen con el local que tiene su _id o su slug.
// Un slug que en local tiene otro _id es un conflicto: el índice único de slug
// rechazaría la escritura.
func (p pull) plan(ctx context.Context, posts []mongodb.RawPost) ([]step, []string, error) {
	ids := make([]bson.ObjectID, 0, len(posts))
	slugs := make([]string, 0, len(posts))

	for _, post := range posts {
		ids = append(ids, post.ID)
		slugs = append(slugs, post.Slug)
	}

	locals, err := p.target.RawPostsMatching(ctx, ids, slugs)
	if err != nil {
		return nil, nil, fmt.Errorf("leer el Mongo local: %w", err)
	}

	byID := make(map[bson.ObjectID]mongodb.RawPost, len(locals))
	bySlug := make(map[string]mongodb.RawPost, len(locals))

	for _, local := range locals {
		byID[local.ID] = local
		bySlug[local.Slug] = local
	}

	var (
		steps     []step
		conflicts []string
	)

	for _, post := range posts {
		if local, ok := bySlug[post.Slug]; ok && local.ID != post.ID {
			conflicts = append(conflicts, fmt.Sprintf("%s: en local tiene el _id %s y en el origen %s",
				post.Slug, local.ID.Hex(), post.ID.Hex()))

			continue
		}

		local, ok := byID[post.ID]
		if !ok {
			steps = append(steps, step{post: post, action: actionCreate})

			continue
		}

		same, err := sameDoc(post.Doc, local.Doc)
		if err != nil {
			return nil, nil, err
		}

		if same {
			steps = append(steps, step{post: post, action: actionUnchanged})

			continue
		}

		steps = append(steps, step{post: post, action: actionReplace, newerLocal: local.UpdatedAt.After(post.UpdatedAt)})
	}

	return steps, conflicts, nil
}

// sameDoc compara dos documentos por sus bytes BSON: mismo contenido y mismo
// orden de campos.
func sameDoc(a, b bson.D) (bool, error) {
	rawA, err := bson.Marshal(a)
	if err != nil {
		return false, fmt.Errorf("marshal post: %w", err)
	}

	rawB, err := bson.Marshal(b)
	if err != nil {
		return false, fmt.Errorf("marshal post: %w", err)
	}

	return bytes.Equal(rawA, rawB), nil
}

// reporter escribe el informe y guarda el primer error de escritura.
type reporter struct {
	out io.Writer
	err error
}

func (r *reporter) line(text string) {
	if r.err != nil {
		return
	}

	if _, err := fmt.Fprintln(r.out, text); err != nil {
		r.err = fmt.Errorf("write report: %w", err)
	}
}

func (r *reporter) linef(format string, args ...any) {
	r.line(fmt.Sprintf(format, args...))
}

// done devuelve err, o el error de escritura si no hay otro.
func (r *reporter) done(err error) error {
	if err != nil {
		return err
	}

	return r.err
}
