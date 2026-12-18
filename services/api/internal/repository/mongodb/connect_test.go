package mongodb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnectUsesThePingTimeoutOption(t *testing.T) {
	start := time.Now()

	// Nada escucha en el puerto 1: el ping agota el plazo pedido, no los 5 s
	// por defecto.
	client, err := Connect(t.Context(), "mongodb://127.0.0.1:1", "unused", WithPingTimeout(200*time.Millisecond))

	require.Error(t, err)
	assert.Nil(t, client)
	assert.Less(t, time.Since(start), 3*time.Second)
}

func TestWithPingTimeoutIgnoresZero(t *testing.T) {
	config := connectConfig{pingTimeout: connectTimeout}

	WithPingTimeout(0)(&config)

	assert.Equal(t, connectTimeout, config.pingTimeout)
}
