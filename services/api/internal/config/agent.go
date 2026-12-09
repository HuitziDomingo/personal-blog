package config

import (
	"fmt"
	"time"
)

// Presupuesto inicial de una ejecución del agente editorial (ADR-035, punto
// 4). Son los mismos valores que agent.DefaultBudget; aquí se pueden cambiar
// por entorno mientras la fase 4 los mide.
const (
	defaultAgentMaxTurns           = 8
	defaultAgentMaxToolCalls       = 12
	defaultAgentMaxInputTokens     = 120_000
	defaultAgentMaxOutputTokens    = 16_000
	defaultAgentTimeoutSeconds     = 120
	defaultAgentMaxToolResultBytes = 8 << 10
	// defaultAgentRunsPerDay es el tope diario por usuario (ADR-035, punto
	// 4); el de por minuto es RATE_LIMIT_AGENT_PER_MINUTE.
	defaultAgentRunsPerDay = 20
	// maxAgentRunsPerDay es domain.MaxAgentRunsPerDay: el conteo del tope
	// diario lee como mucho esa cantidad de ejecuciones.
	maxAgentRunsPerDay = 100
)

// Agent es la configuración del agente editorial (ADR-035).
type Agent struct {
	// Enabled es false por defecto. Con false, sus endpoints responden 503 y
	// el orquestador no se crea.
	Enabled bool
	// MaxTurns son las llamadas al modelo con herramientas, sin el turno de
	// cierre.
	MaxTurns        int
	MaxToolCalls    int
	MaxInputTokens  int
	MaxOutputTokens int
	// Timeout es el tiempo total de una ejecución. La ruta que la lanza
	// alarga su WriteTimeout a este valor más un margen.
	Timeout            time.Duration
	MaxToolResultBytes int
	// RunsPerDay es el tope diario de ejecuciones por usuario.
	RunsPerDay int
}

// loadAgent lee AGENT_ENABLED, AGENT_MAX_TURNS, AGENT_MAX_TOOL_CALLS,
// AGENT_MAX_INPUT_TOKENS, AGENT_MAX_OUTPUT_TOKENS, AGENT_TIMEOUT_SECONDS,
// AGENT_MAX_TOOL_RESULT_BYTES y RATE_LIMIT_AGENT_PER_DAY. Encendido sin el
// asistente, la API no arranca: el agente usa su key, sus modelos y su nivel
// de razonamiento, y propose_cover_idea es una operación del asistente.
func loadAgent(assistant Assistant) (Agent, error) {
	enabled, err := loadBool("AGENT_ENABLED")
	if err != nil {
		return Agent{}, err
	}

	values := make([]int, 7)
	for i, spec := range []struct {
		key      string
		fallback int
	}{
		{"AGENT_MAX_TURNS", defaultAgentMaxTurns},
		{"AGENT_MAX_TOOL_CALLS", defaultAgentMaxToolCalls},
		{"AGENT_MAX_INPUT_TOKENS", defaultAgentMaxInputTokens},
		{"AGENT_MAX_OUTPUT_TOKENS", defaultAgentMaxOutputTokens},
		{"AGENT_TIMEOUT_SECONDS", defaultAgentTimeoutSeconds},
		{"AGENT_MAX_TOOL_RESULT_BYTES", defaultAgentMaxToolResultBytes},
		{"RATE_LIMIT_AGENT_PER_DAY", defaultAgentRunsPerDay},
	} {
		if values[i], err = positiveInt(spec.key, spec.fallback); err != nil {
			return Agent{}, err
		}
	}

	agent := Agent{
		Enabled:            enabled,
		MaxTurns:           values[0],
		MaxToolCalls:       values[1],
		MaxInputTokens:     values[2],
		MaxOutputTokens:    values[3],
		Timeout:            time.Duration(values[4]) * time.Second,
		MaxToolResultBytes: values[5],
		RunsPerDay:         values[6],
	}

	if agent.RunsPerDay > maxAgentRunsPerDay {
		return Agent{}, fmt.Errorf("RATE_LIMIT_AGENT_PER_DAY must be at most %d, got %d", maxAgentRunsPerDay, agent.RunsPerDay)
	}

	if enabled && !assistant.Enabled {
		return Agent{}, fmt.Errorf("AGENT_ENABLED is true but the writing assistant is disabled: set ASSISTANT_ENABLED=true")
	}

	return agent, nil
}
