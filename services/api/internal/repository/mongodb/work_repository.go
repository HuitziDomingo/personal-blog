package mongodb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

const worksCollection = "works"

var _ domain.WorkRepository = (*WorkRepository)(nil)

// workDocument es la forma en que se guarda un trabajo en MongoDB (ADR-041).
// Las fechas sin fijar se guardan como null.
type workDocument struct {
	ID          bson.ObjectID      `bson:"_id"`
	Slug        string             `bson:"slug"`
	Client      string             `bson:"client"`
	Role        string             `bson:"role"`
	StartDate   *string            `bson:"start_date"`
	EndDate     *string            `bson:"end_date"`
	Stack       []string           `bson:"stack"`
	Links       []workLinkDocument `bson:"links"`
	Cover       *workCoverDocument `bson:"cover"`
	Status      string             `bson:"status"`
	Order       int                `bson:"order"`
	ES          workLocaleDocument `bson:"es"`
	EN          workLocaleDocument `bson:"en"`
	PublishedAt *time.Time         `bson:"published_at"`
	CreatedAt   time.Time          `bson:"created_at"`
	UpdatedAt   time.Time          `bson:"updated_at"`
}

type workLinkDocument struct {
	Label string `bson:"label"`
	Href  string `bson:"href"`
}

type workCoverDocument struct {
	URL string            `bson:"url"`
	Alt workCoverAltField `bson:"alt"`
}

type workCoverAltField struct {
	ES string `bson:"es"`
	EN string `bson:"en"`
}

type workLocaleDocument struct {
	Title   string `bson:"title"`
	Heading string `bson:"heading"`
	Summary string `bson:"summary"`
	Content string `bson:"content"`
}

func toWorkDocument(work *domain.Work, id bson.ObjectID) workDocument {
	document := workDocument{
		ID:          id,
		Slug:        work.Slug,
		Client:      work.Client,
		Role:        work.Role,
		StartDate:   nullableString(work.StartDate),
		EndDate:     nullableString(work.EndDate),
		Stack:       nonNilStrings(work.Stack),
		Links:       toWorkLinkDocuments(work.Links),
		Status:      string(work.Status),
		Order:       work.Order,
		ES:          workLocaleDocument(work.ES),
		EN:          workLocaleDocument(work.EN),
		PublishedAt: work.PublishedAt,
		CreatedAt:   work.CreatedAt,
		UpdatedAt:   work.UpdatedAt,
	}

	if work.Cover != nil {
		document.Cover = &workCoverDocument{URL: work.Cover.URL, Alt: workCoverAltField{ES: work.Cover.AltES, EN: work.Cover.AltEN}}
	}

	return document
}

func toWorkLinkDocuments(links []domain.WorkLink) []workLinkDocument {
	documents := make([]workLinkDocument, 0, len(links))
	for _, link := range links {
		documents = append(documents, workLinkDocument(link))
	}

	return documents
}

func toDomainWork(document workDocument) *domain.Work {
	links := make([]domain.WorkLink, 0, len(document.Links))
	for _, link := range document.Links {
		links = append(links, domain.WorkLink(link))
	}

	work := &domain.Work{
		ID:        document.ID.Hex(),
		Slug:      document.Slug,
		Client:    document.Client,
		Role:      document.Role,
		StartDate: valueOf(document.StartDate),
		EndDate:   valueOf(document.EndDate),
		Stack:     nonNilStrings(document.Stack),
		Links:     links,
		Status:    domain.WorkStatus(document.Status),
		Order:     document.Order,
		ES:        domain.WorkLocale(document.ES),
		EN:        domain.WorkLocale(document.EN),
		CreatedAt: document.CreatedAt.UTC(),
		UpdatedAt: document.UpdatedAt.UTC(),
	}

	if document.Cover != nil {
		work.Cover = &domain.WorkCover{URL: document.Cover.URL, AltES: document.Cover.Alt.ES, AltEN: document.Cover.Alt.EN}
	}

	if document.PublishedAt != nil {
		publishedAt := document.PublishedAt.UTC()
		work.PublishedAt = &publishedAt
	}

	return work
}

func nullableString(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func valueOf(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

// WorkRepository implementa domain.WorkRepository sobre MongoDB.
type WorkRepository struct {
	works *mongo.Collection
}

// NewWorkRepository crea el repositorio de trabajos.
func NewWorkRepository(client *Client) *WorkRepository {
	return &WorkRepository{works: client.database.Collection(worksCollection)}
}

// Create guarda el trabajo y le asigna un ID nuevo.
func (r *WorkRepository) Create(ctx context.Context, work *domain.Work) error {
	id := bson.NewObjectID()

	if _, err := r.works.InsertOne(ctx, toWorkDocument(work, id)); err != nil {
		return fmt.Errorf("create work: %w", translateWorkWriteError(err))
	}

	work.ID = id.Hex()

	return nil
}

// GetByID devuelve el trabajo con ese ID. Un ID con formato inválido no puede
// existir, así que también devuelve domain.ErrNotFound.
func (r *WorkRepository) GetByID(ctx context.Context, id string) (*domain.Work, error) {
	objectID, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, fmt.Errorf("get work by id: %w", domain.ErrNotFound)
	}

	work, err := r.findOne(ctx, bson.D{{Key: "_id", Value: objectID}})
	if err != nil {
		return nil, fmt.Errorf("get work by id: %w", err)
	}

	return work, nil
}

// GetBySlug devuelve el trabajo con ese slug, en cualquier estado.
func (r *WorkRepository) GetBySlug(ctx context.Context, slug string) (*domain.Work, error) {
	work, err := r.findOne(ctx, bson.D{{Key: "slug", Value: slug}})
	if err != nil {
		return nil, fmt.Errorf("get work by slug: %w", err)
	}

	return work, nil
}

// List devuelve hasta domain.MaxWorks trabajos por order, desempatando por _id.
func (r *WorkRepository) List(ctx context.Context, status domain.WorkStatus) ([]*domain.Work, error) {
	query := bson.D{}
	if status != "" {
		query = append(query, bson.E{Key: "status", Value: string(status)})
	}

	findOptions := options.Find().
		SetSort(bson.D{{Key: "order", Value: 1}, {Key: "_id", Value: 1}}).
		SetLimit(domain.MaxWorks)

	cursor, err := r.works.Find(ctx, query, findOptions)
	if err != nil {
		return nil, fmt.Errorf("list works: %w", err)
	}

	var documents []workDocument
	if err := cursor.All(ctx, &documents); err != nil {
		return nil, fmt.Errorf("decode works: %w", err)
	}

	works := make([]*domain.Work, 0, len(documents))
	for _, document := range documents {
		works = append(works, toDomainWork(document))
	}

	return works, nil
}

// Count devuelve cuántos trabajos hay.
func (r *WorkRepository) Count(ctx context.Context) (int64, error) {
	count, err := r.works.CountDocuments(ctx, bson.D{})
	if err != nil {
		return 0, fmt.Errorf("count works: %w", err)
	}

	return count, nil
}

// Update guarda los datos editables; order y created_at no cambian.
func (r *WorkRepository) Update(ctx context.Context, work *domain.Work) error {
	objectID, err := bson.ObjectIDFromHex(work.ID)
	if err != nil {
		return fmt.Errorf("update work: %w", domain.ErrNotFound)
	}

	document := toWorkDocument(work, objectID)

	result, err := r.works.UpdateByID(ctx, objectID, bson.D{{Key: "$set", Value: bson.D{
		{Key: "slug", Value: document.Slug},
		{Key: "client", Value: document.Client},
		{Key: "role", Value: document.Role},
		{Key: "start_date", Value: document.StartDate},
		{Key: "end_date", Value: document.EndDate},
		{Key: "stack", Value: document.Stack},
		{Key: "links", Value: document.Links},
		{Key: "cover", Value: document.Cover},
		{Key: "status", Value: document.Status},
		{Key: "es", Value: document.ES},
		{Key: "en", Value: document.EN},
		{Key: "published_at", Value: document.PublishedAt},
		{Key: "updated_at", Value: document.UpdatedAt},
	}}})
	if err != nil {
		return fmt.Errorf("update work: %w", translateWorkWriteError(err))
	}

	if result.MatchedCount == 0 {
		return fmt.Errorf("update work: %w", domain.ErrNotFound)
	}

	return nil
}

// SetOrder fija la posición de cada id con un solo BulkWrite. Sin
// transacciones (CLAUDE.md), un fallo a medias puede dejar dos trabajos con
// la misma posición: List desempata por _id y el siguiente Reorder lo corrige.
func (r *WorkRepository) SetOrder(ctx context.Context, ids []string) error {
	models := make([]mongo.WriteModel, 0, len(ids))

	for position, id := range ids {
		objectID, err := bson.ObjectIDFromHex(id)
		if err != nil {
			return fmt.Errorf("set work order: %w", domain.ErrNotFound)
		}

		models = append(models, mongo.NewUpdateOneModel().
			SetFilter(bson.D{{Key: "_id", Value: objectID}}).
			SetUpdate(bson.D{{Key: "$set", Value: bson.D{{Key: "order", Value: position}}}}))
	}

	if len(models) == 0 {
		return nil
	}

	if _, err := r.works.BulkWrite(ctx, models); err != nil {
		return fmt.Errorf("set work order: %w", err)
	}

	return nil
}

func (r *WorkRepository) findOne(ctx context.Context, filter bson.D) (*domain.Work, error) {
	var document workDocument

	err := r.works.FindOne(ctx, filter).Decode(&document)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, domain.ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	return toDomainWork(document), nil
}

// workIndexes son los de ADR-041, punto 2: slug único y (status, order) para
// los listados.
func workIndexes() []mongo.IndexModel {
	return []mongo.IndexModel{
		{Keys: bson.D{{Key: "slug", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "order", Value: 1}}},
	}
}

// translateWorkWriteError traduce la clave duplicada al error del dominio: el
// único índice único aparte de _id es el de slug.
func translateWorkWriteError(err error) error {
	if mongo.IsDuplicateKeyError(err) {
		return domain.ErrDuplicateSlug
	}

	return err
}
