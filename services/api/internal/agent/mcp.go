package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// clientName es como se presenta el orquestador al servidor MCP.
const clientName = "personal-blog-agent"

// MCPTools es el cliente MCP del orquestador, conectado al servidor del blog
// por un transporte en memoria (ADR-035, punto 2): el mismo protocolo que usa
// Claude Desktop por stdio, sin red ni otro proceso.
type MCPTools struct {
	client *sdk.ClientSession
	server *sdk.ServerSession
}

var _ Tools = (*MCPTools)(nil)

// ConnectMCP conecta un cliente al servidor en memoria. Close cierra las dos
// puntas.
func ConnectMCP(ctx context.Context, server *sdk.Server, version string) (*MCPTools, error) {
	clientTransport, serverTransport := sdk.NewInMemoryTransports()

	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		return nil, fmt.Errorf("connect mcp server: %w", err)
	}

	client := sdk.NewClient(&sdk.Implementation{Name: clientName, Version: version}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("connect mcp client: %w", err), serverSession.Close())
	}

	return &MCPTools{client: clientSession, server: serverSession}, nil
}

// Close cierra la sesión del cliente y espera a que termine la del servidor.
func (m *MCPTools) Close() error {
	err := m.client.Close()

	return errors.Join(err, m.server.Wait())
}

// List devuelve las herramientas de tools/list, con todas sus páginas.
func (m *MCPTools) List(ctx context.Context) ([]Tool, error) {
	var tools []Tool
	for tool, err := range m.client.Tools(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf("list mcp tools: %w", err)
		}

		schema, err := schemaMap(tool.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("list mcp tools: %s: %w", tool.Name, err)
		}

		tools = append(tools, Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: schema,
			ReadOnly:    tool.Annotations != nil && tool.Annotations.ReadOnlyHint,
		})
	}

	return tools, nil
}

// Call ejecuta tools/call. Un error de la herramienta (IsError) no es un
// error de Go: vuelve al modelo para que corrija.
func (m *MCPTools) Call(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
	result, err := m.client.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return ToolResult{}, fmt.Errorf("call mcp tool %s: %w", name, err)
	}

	var text strings.Builder
	for _, content := range result.Content {
		if part, ok := content.(*sdk.TextContent); ok {
			text.WriteString(part.Text)
		}
	}

	return ToolResult{Text: text.String(), IsError: result.IsError}, nil
}

// schemaMap normaliza el esquema que llega del protocolo: del lado del
// cliente suele ser ya un map[string]any, pero el tipo es any.
func schemaMap(schema any) (map[string]any, error) {
	if schema == nil {
		return nil, errors.New("tool has no input schema")
	}

	if m, ok := schema.(map[string]any); ok {
		return m, nil
	}

	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("encode input schema: %w", err)
	}

	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode input schema: %w", err)
	}

	return m, nil
}
