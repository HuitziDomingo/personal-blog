// Package mongodb implementa la persistencia de la API sobre MongoDB.
package mongodb

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

const (
	connectTimeout = 5 * time.Second
	indexTimeout   = 10 * time.Second
)

// Client es la conexión a una base de datos de MongoDB.
type Client struct {
	database *mongo.Database
}

// ConnectOption ajusta cómo Connect abre la conexión.
type ConnectOption func(*connectConfig)

type connectConfig struct {
	pingTimeout time.Duration
}

// WithPingTimeout cambia el plazo del primer ping, que por defecto es de 5 s.
// Lo usan los tests de integración: en CI comparten la máquina con otros
// paquetes compilados con -race y 5 s a veces no alcanzan.
func WithPingTimeout(timeout time.Duration) ConnectOption {
	return func(config *connectConfig) {
		if timeout > 0 {
			config.pingTimeout = timeout
		}
	}
}

// Connect abre la conexión y comprueba que MongoDB responde.
func Connect(ctx context.Context, uri, dbName string, opts ...ConnectOption) (*Client, error) {
	config := connectConfig{pingTimeout: connectTimeout}
	for _, opt := range opts {
		opt(&config)
	}

	mongoClient, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, fmt.Errorf("connect to mongo: %w", err)
	}

	client := &Client{database: mongoClient.Database(dbName)}

	pingCtx, cancel := context.WithTimeout(ctx, config.pingTimeout)
	defer cancel()

	if err := client.Ping(pingCtx); err != nil {
		return nil, errors.Join(err, client.Disconnect(ctx))
	}

	return client, nil
}

// Ping comprueba que MongoDB responde.
func (c *Client) Ping(ctx context.Context) error {
	if err := c.database.Client().Ping(ctx, readpref.Primary()); err != nil {
		return fmt.Errorf("ping mongo: %w", err)
	}

	return nil
}

// EnsureIndexes crea los índices que necesita la API. MongoDB no hace nada si
// un índice con la misma definición ya existe.
func (c *Client) EnsureIndexes(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()

	emailIndex := mongo.IndexModel{
		Keys:    bson.D{{Key: "email", Value: 1}},
		Options: options.Index().SetUnique(true),
	}

	if _, err := c.database.Collection(usersCollection).Indexes().CreateOne(ctx, emailIndex); err != nil {
		return fmt.Errorf("create users email index: %w", err)
	}

	if _, err := c.database.Collection(refreshTokensCollection).Indexes().CreateMany(ctx, refreshTokenIndexes()); err != nil {
		return fmt.Errorf("create refresh token indexes: %w", err)
	}

	if _, err := c.database.Collection(postsCollection).Indexes().CreateMany(ctx, postIndexes()); err != nil {
		return fmt.Errorf("create post indexes: %w", err)
	}

	if _, err := c.database.Collection(worksCollection).Indexes().CreateMany(ctx, workIndexes()); err != nil {
		return fmt.Errorf("create work indexes: %w", err)
	}

	if _, err := c.database.Collection(commentsCollection).Indexes().CreateMany(ctx, commentIndexes()); err != nil {
		return fmt.Errorf("create comment indexes: %w", err)
	}

	if _, err := c.database.Collection(cvVersionsCollection).Indexes().CreateMany(ctx, cvVersionIndexes()); err != nil {
		return fmt.Errorf("create cv version indexes: %w", err)
	}

	if _, err := c.database.Collection(chunksCollection).Indexes().CreateMany(ctx, chunkIndexes()); err != nil {
		return fmt.Errorf("create chunk indexes: %w", err)
	}

	if _, err := c.database.Collection(agentRunsCollection).Indexes().CreateMany(ctx, agentRunIndexes()); err != nil {
		return fmt.Errorf("create agent run indexes: %w", err)
	}

	return nil
}

// Disconnect cierra la conexión con MongoDB.
func (c *Client) Disconnect(ctx context.Context) error {
	if err := c.database.Client().Disconnect(ctx); err != nil {
		return fmt.Errorf("disconnect from mongo: %w", err)
	}

	return nil
}
