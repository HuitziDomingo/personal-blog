// Package agent es el orquestador del agente editorial (ADR-035): un ciclo
// ReAct con tool calling de Gemini sobre las herramientas de solo lectura del
// servidor MCP del blog, conectado en memoria. El código pone las reglas y los
// límites; el modelo solo decide qué herramienta pedir y qué proponer.
//
// No escribe nada ni guarda la traza: la ejecución devuelve un
// domain.AgentRun y lo demás es de BLOG-195 y BLOG-196.
package agent

import (
	"context"

	"google.golang.org/genai"
)

// Model es el puerto del modelo con tool calling. Usa los tipos de genai a
// propósito: el orquestador tiene que reenviar el Content del modelo tal cual,
// con sus firmas de pensamiento (ADR-035, punto 3.7), y reconstruirlo en un
// tipo propio las perdería. domain no ve estos tipos.
//
// El adaptador devuelve errores que envuelven domain.ErrProviderUnavailable,
// domain.ErrQuotaExhausted o domain.ErrProviderRejected.
type Model interface {
	Generate(ctx context.Context, req ModelRequest) (*genai.GenerateContentResponse, error)
}

// ModelRequest es una llamada al modelo.
type ModelRequest struct {
	Model    string
	Contents []*genai.Content
	Config   *genai.GenerateContentConfig
	// SingleAttempt pide un solo intento, sin los reintentos de ADR-033: es la
	// llamada al modelo de respaldo (ADR-034, punto 2).
	SingleAttempt bool
}

// Tool es una herramienta tal como la publica el servidor MCP en tools/list.
type Tool struct {
	Name        string
	Description string
	// InputSchema es el JSON Schema de los argumentos.
	InputSchema map[string]any
	// ReadOnly es la anotación ReadOnlyHint. El orquestador la exige.
	ReadOnly bool
}

// ToolResult es la respuesta de tools/call.
type ToolResult struct {
	// Text es el contenido de texto del resultado (el JSON de la salida, o el
	// mensaje de error si IsError).
	Text string
	// IsError indica un error de la herramienta que el modelo puede corregir,
	// por ejemplo «post not found».
	IsError bool
}

// Tools es el puerto del catálogo de herramientas: un cliente MCP.
type Tools interface {
	List(ctx context.Context) ([]Tool, error)
	Call(ctx context.Context, name string, args map[string]any) (ToolResult, error)
}
