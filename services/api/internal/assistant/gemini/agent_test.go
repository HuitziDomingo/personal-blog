package gemini

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/domain"
)

// functionCallBody es una respuesta de Gemini 3 que pide una herramienta,
// con su firma de pensamiento.
const functionCallBody = `{
  "candidates": [{
    "content": {"role": "model", "parts": [
      {"functionCall": {"id": "abc", "name": "get_post", "args": {"slug": "mcp-en-go"}}, "thoughtSignature": "c2lnbmF0dXJl"}
    ]},
    "finishReason": "STOP"
  }],
  "usageMetadata": {"promptTokenCount": 1200, "candidatesTokenCount": 20, "thoughtsTokenCount": 80},
  "modelVersion": "gemini-test"
}`

func (f *scriptedGemini) agentModel(t *testing.T) *AgentModel {
	t.Helper()

	model, err := NewAgentModel(t.Context(), AgentModelConfig{
		APIKey:     testKey,
		BaseURL:    f.server.URL + "/",
		HTTPClient: f.server.Client(),
		retry:      fastRetries(),
	})
	require.NoError(t, err)

	return model
}

func agentRequest(singleAttempt bool) agent.ModelRequest {
	return agent.ModelRequest{
		Model:    testModel,
		Contents: []*genai.Content{genai.NewContentFromText(`{"title":"Hola"}`, genai.RoleUser)},
		Config: &genai.GenerateContentConfig{
			Tools: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{{
				Name: "get_post", ParametersJsonSchema: map[string]any{"type": "object"},
			}}}},
			ToolConfig: &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{
				Mode: genai.FunctionCallingConfigModeAuto,
			}},
		},
		SingleAttempt: singleAttempt,
	}
}

func TestNewAgentModelRequiresKey(t *testing.T) {
	_, err := NewAgentModel(t.Context(), AgentModelConfig{})

	require.Error(t, err)
}

func TestAgentModelReturnsTheFunctionCallWithItsSignature(t *testing.T) {
	fake := newScriptedGemini(t, step{status: http.StatusOK, body: functionCallBody})

	response, err := fake.agentModel(t).Generate(t.Context(), agentRequest(false))

	require.NoError(t, err)
	part := response.Candidates[0].Content.Parts[0]
	require.NotNil(t, part.FunctionCall)
	assert.Equal(t, "get_post", part.FunctionCall.Name)
	assert.Equal(t, []byte("signature"), part.ThoughtSignature)

	// La petición lleva las herramientas y el modo.
	var body struct {
		Tools []struct {
			FunctionDeclarations []struct {
				Name string `json:"name"`
			} `json:"functionDeclarations"`
		} `json:"tools"`
		ToolConfig struct {
			FunctionCallingConfig struct {
				Mode string `json:"mode"`
			} `json:"functionCallingConfig"`
		} `json:"toolConfig"`
	}
	require.NoError(t, json.Unmarshal(fake.bodies[0], &body))
	assert.Equal(t, "AUTO", body.ToolConfig.FunctionCallingConfig.Mode)
	require.Len(t, body.Tools, 1)
	assert.Equal(t, "get_post", body.Tools[0].FunctionDeclarations[0].Name)
}

func TestAgentModelErrors(t *testing.T) {
	tests := []struct {
		name          string
		step          step
		singleAttempt bool
		want          error
		hits          int
	}{
		{"503 tras los reintentos", step{status: http.StatusServiceUnavailable, body: unavailableBody}, false, domain.ErrProviderUnavailable, 3},
		{"503 en un solo intento", step{status: http.StatusServiceUnavailable, body: unavailableBody}, true, domain.ErrProviderUnavailable, 1},
		{"504", step{status: http.StatusGatewayTimeout, body: `{"error":{"code":504,"status":"DEADLINE_EXCEEDED"}}`}, false, domain.ErrProviderUnavailable, 1},
		{"429 sin reintentos", step{status: http.StatusTooManyRequests, body: quotaBody}, false, domain.ErrQuotaExhausted, 1},
		{"400", step{status: http.StatusBadRequest, body: `{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"Texto privado"}}`}, false, domain.ErrProviderRejected, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newScriptedGemini(t, tt.step)

			_, err := fake.agentModel(t).Generate(t.Context(), agentRequest(tt.singleAttempt))

			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, tt.hits, fake.hits())
			assert.NotContains(t, err.Error(), "Texto privado", "nunca el mensaje del proveedor")
		})
	}
}

func TestAgentModelQuotaKeepsRetryAfter(t *testing.T) {
	fake := newScriptedGemini(t, step{status: http.StatusTooManyRequests, body: quotaBody, header: map[string]string{"Retry-After": "42"}})

	_, err := fake.agentModel(t).Generate(t.Context(), agentRequest(false))

	require.ErrorIs(t, err, domain.ErrQuotaExhausted)
	retry, ok := errors.AsType[*domain.ProviderRetryAfterError](err)
	require.True(t, ok)
	assert.Equal(t, 42*time.Second, retry.RetryAfter)
}
