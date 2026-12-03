package mongodb

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// PostContent es el contenido Markdown de un post, con lo justo para
// identificarlo. Lo usa la migración de imágenes en línea (BLOG-181).
type PostContent struct {
	ID      string
	Slug    string
	Content string
}

type postContentDocument struct {
	ID      bson.ObjectID `bson:"_id"`
	Slug    string        `bson:"slug"`
	Content string        `bson:"content"`
}

// PostContents devuelve el contenido de todos los posts, en cualquier estado,
// ordenados por slug.
func (r *PostRepository) PostContents(ctx context.Context) ([]PostContent, error) {
	opts := options.Find().
		SetProjection(bson.D{{Key: "slug", Value: 1}, {Key: "content", Value: 1}}).
		SetSort(bson.D{{Key: "slug", Value: 1}})

	cursor, err := r.posts.Find(ctx, bson.D{}, opts)
	if err != nil {
		return nil, fmt.Errorf("post contents: %w", err)
	}

	var docs []postContentDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("post contents: %w", err)
	}

	contents := make([]PostContent, 0, len(docs))
	for _, doc := range docs {
		contents = append(contents, PostContent{ID: doc.ID.Hex(), Slug: doc.Slug, Content: doc.Content})
	}

	return contents, nil
}

// ReplaceContentIfUnchanged cambia el contenido del post solo si sigue siendo
// previous: si el autor lo editó entre la lectura y la escritura, no lo pisa
// y devuelve false. No cambia updated_at: es una migración de datos, no una
// edición del autor.
func (r *PostRepository) ReplaceContentIfUnchanged(ctx context.Context, id, previous, content string) (bool, error) {
	objectID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return false, fmt.Errorf("replace content: invalid id %q: %w", id, err)
	}

	filter := bson.D{{Key: "_id", Value: objectID}, {Key: "content", Value: previous}}

	result, err := r.posts.UpdateOne(ctx, filter, bson.D{{Key: "$set", Value: bson.D{{Key: "content", Value: content}}}})
	if err != nil {
		return false, fmt.Errorf("replace content: %w", err)
	}

	return result.MatchedCount == 1, nil
}
