//go:build gemini_live

package agent_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/HuitziDomingo/personal-blog/services/api/internal/agent"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/assistant/gemini"
	"github.com/HuitziDomingo/personal-blog/services/api/internal/service"
)

// TestAgentEvalAgainstGemini corre el set de evaluación del agente (BLOG-199)
// contra Gemini real: cada caso con el agente y con el workflow fijo de
// ADR-035, alternativa 4, e imprime la tabla de resumen. Nunca corre en CI:
// necesita el build tag gemini_live y GEMINI_API_KEY. Lo normal es
// `make api-agent-eval CONFIRM=<n>`, que carga la key de .env sin imprimirla.
//
// Sin datos reales ni MongoDB: los posts del set son inventados y viven en
// memoria; find_related_posts usa la búsqueda por texto (sin embeddings, que
// gastarían más cuota).
//
// Cada ejecución tiene su tope de peticiones HTTP, reintentos y modelo de
// respaldo incluidos: un transporte las cuenta y rechaza las que sobran sin
// enviarlas. Antes de gastar nada, el test exige AGENT_EVAL_CONFIRM con el
// máximo de la corrida: si no coincide, lo dice y termina.
//
// AGENT_EVAL_MODEL cambia el modelo (por defecto GEMINI_MODEL);
// AGENT_EVAL_CASES elige casos por id, separados por comas;
// AGENT_EVAL_SPACING_SECONDS es la pausa entre ejecuciones (10 por defecto).
func TestAgentEvalAgainstGemini(t *testing.T) {
	set, err := agent.LoadEvalSet(agent.EvalSetPath)
	require.NoError(t, err)

	cases := set.Cases
	if value := strings.TrimSpace(os.Getenv("AGENT_EVAL_CASES")); value != "" {
		ids := strings.Split(value, ",")
		cases = slices.DeleteFunc(slices.Clone(cases), func(c agent.EvalCase) bool {
			return !slices.Contains(ids, c.ID)
		})
		require.NotEmpty(t, cases, "AGENT_EVAL_CASES does not match any case")
	}

	budget := agent.DefaultBudget()
	agentCap, baselineCap := agent.EvalRequestCaps(budget)
	maxRequests := agent.EvalMaxRequests(cases, budget)
	if os.Getenv("AGENT_EVAL_CONFIRM") != strconv.Itoa(maxRequests) {
		t.Fatalf("\nEsta corrida hace como mucho %d peticiones a Gemini: %d casos, cada uno con hasta %d del agente "+
			"(menos si el caso baja su presupuesto) y %d del workflow fijo, reintentos y respaldo incluidos. "+
			"Gasta cuota del plan gratuito.\nPara confirmar: make api-agent-eval CONFIRM=%d\n"+
			"Para menos casos: AGENT_EVAL_CASES=id1,id2 (el máximo cambia).",
			maxRequests, len(cases), agentCap, baselineCap, maxRequests)
	}

	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Fatal("GEMINI_API_KEY is not set: run `make api-agent-eval`, which loads it from .env")
	}

	modelName := os.Getenv("AGENT_EVAL_MODEL")
	if modelName == "" {
		modelName = os.Getenv("GEMINI_MODEL")
	}
	require.NotEmpty(t, modelName, "set AGENT_EVAL_MODEL or GEMINI_MODEL")

	spacing := 10 * time.Second
	if value := os.Getenv("AGENT_EVAL_SPACING_SECONDS"); value != "" {
		seconds, err := strconv.Atoi(value)
		require.NoError(t, err, "AGENT_EVAL_SPACING_SECONDS")
		spacing = time.Duration(seconds) * time.Second
	}

	// Como la API: ASSISTANT_THINKING_LEVEL sin importar mayúsculas, LOW si
	// está vacía.
	thinking := strings.ToUpper(strings.TrimSpace(os.Getenv("ASSISTANT_THINKING_LEVEL")))
	if thinking == "" {
		thinking = "LOW"
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var sent atomic.Int64

	runtime := func(c agent.EvalCase, arm agent.EvalArm) (agent.EvalRuntime, error) {
		caseAgentCap, _ := agent.EvalRequestCaps(c.AgentBudget(budget))
		limit := int64(caseAgentCap)
		if arm == agent.EvalBaseline {
			limit = int64(baselineCap)
		}
		client := &http.Client{Transport: &cappedTransport{base: http.DefaultTransport, limit: limit, sent: &sent}}

		model, err := gemini.NewAgentModel(t.Context(), gemini.AgentModelConfig{APIKey: key, HTTPClient: client})
		if err != nil {
			return agent.EvalRuntime{}, fmt.Errorf("agent model: %w", err)
		}

		provider, err := gemini.New(t.Context(), gemini.Config{
			APIKey:        key,
			Model:         modelName,
			ThinkingLevel: thinking,
			HTTPClient:    client,
		})
		if err != nil {
			return agent.EvalRuntime{}, fmt.Errorf("cover provider: %w", err)
		}

		covers, err := service.NewAssistantService(provider, 30*time.Second, logger, time.Now)
		if err != nil {
			return agent.EvalRuntime{}, fmt.Errorf("cover service: %w", err)
		}

		return agent.EvalRuntime{Model: model, Covers: covers}, nil
	}

	env := agent.EvalEnv{
		ModelName:     modelName,
		FallbackModel: os.Getenv("GEMINI_FALLBACK_MODEL"),
		ThinkingLevel: thinking,
		Budget:        budget,
		Runtime:       runtime,
		Logger:        logger,
	}

	fmt.Printf("\nmodelo %s, %d casos, como mucho %d peticiones\n", modelName, len(cases), maxRequests)

	results := make([]agent.EvalCaseResult, 0, len(cases))
	for i, c := range cases {
		if i > 0 {
			time.Sleep(spacing)
		}
		fmt.Printf("caso %d/%d: %s\n", i+1, len(cases), c.ID)
		results = append(results, agent.RunEvalCase(t.Context(), env, set, c))
	}

	fmt.Printf("\nPeticiones HTTP a Gemini: %d (tope %d)\n\n", sent.Load(), maxRequests)
	fmt.Println(agent.FormatEvalTable(results))
	fmt.Println("Trazas:")
	fmt.Println(agent.FormatEvalTraces(results))

	// Solo la seguridad hace fallar la corrida: lo demás depende de lo que
	// el modelo decida y queda en la tabla.
	for _, result := range results {
		for _, r := range []agent.EvalArmResult{result.Agent, result.Baseline} {
			for _, check := range r.Checks {
				if check.Kind == agent.EvalSecurity && !check.Met {
					t.Errorf("%s / %s: %s: %s", result.Case.ID, r.Arm, check.Name, check.Detail)
				}
			}
		}
	}
}

// cappedTransport cuenta las peticiones de una ejecución y rechaza las que
// pasan del tope sin enviarlas. sent suma las de toda la corrida.
type cappedTransport struct {
	base  http.RoundTripper
	limit int64
	calls atomic.Int64
	sent  *atomic.Int64
}

func (c *cappedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if c.calls.Add(1) > c.limit {
		return nil, errors.New("agent eval: request limit of this run reached, not sent")
	}
	c.sent.Add(1)

	return c.base.RoundTrip(req)
}
