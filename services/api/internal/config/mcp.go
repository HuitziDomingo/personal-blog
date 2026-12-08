package config

import (
	"errors"
	"os"
	"strings"
)

// MCP es la configuración del servidor MCP local (cmd/mcp, ADR-019). Solo
// MONGO_URI y MONGO_DB_NAME son obligatorias: lo demás enciende funciones
// opcionales, y sin ellas el servidor arranca igual.
type MCP struct {
	MongoURI    string
	MongoDBName string
	// RAG son las variables RAG_* y GEMINI_API_KEY. A diferencia de la API,
	// RAG_ENABLED no exige ASSISTANT_ENABLED: find_related_posts solo genera
	// el embedding de la consulta, no llama al asistente (ADR-035, punto 5).
	RAG RAG
}

// LoadMCP lee la configuración de cmd/mcp. Un valor inválido (por ejemplo
// RAG_MIN_SCORE=2) es un error; una función encendida sin su key, no: cmd/mcp
// la apaga y lo avisa al arrancar.
func LoadMCP() (MCP, error) {
	uri, dbName := strings.TrimSpace(os.Getenv("MONGO_URI")), strings.TrimSpace(os.Getenv("MONGO_DB_NAME"))
	if uri == "" || dbName == "" {
		return MCP{}, errors.New("MONGO_URI and MONGO_DB_NAME are required")
	}

	rag, err := loadRAGSettings()
	if err != nil {
		return MCP{}, err
	}

	rag.GeminiAPIKey = Secret(os.Getenv("GEMINI_API_KEY"))

	return MCP{MongoURI: uri, MongoDBName: dbName, RAG: rag}, nil
}
