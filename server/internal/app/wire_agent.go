package app

import (
	agenthttp "lumilio.dev/server/internal/agent/http"
	"lumilio.dev/server/internal/agent/ops"
	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
	llmops "lumilio.dev/server/internal/llm/ops"
	searchops "lumilio.dev/server/internal/search/ops"
	settingsops "lumilio.dev/server/internal/settings/ops"
	shareops "lumilio.dev/server/internal/share/ops"
)

// The agent service unit (manifest batch 28) registers, through huma, the
// seventeen operations of the signed-in user's assistant: the runs and their
// event streams, the session refs and effects, and the pin board. Its schema
// is registered by agent-core (schema_agent.go). A run's pump is a goroutine
// of the generation's run.Group (DESIGN 9.5); startup step 6 settles the runs
// a dead process left (agent-run H); the pin resolver of share-svc is the
// service's AssetIDs. The LLM configuration is read through the settings
// service and the chat model built by llm/ops. The pin gallery and the
// replays read through the services browse and search-svc provide, and the
// loop agent-janitor sweeps the expired refs, conversations and ref counters every 10 min
// (DESIGN 6.4, amendment 551).
func init() {
	Register(Wiring{Unit: "agent-svc", Batch: 28, Wire: wireAgent})
}

func wireAgent(g *Gen) error {
	settings, err := Provided[*settingsops.Service](g)
	if err != nil {
		return err
	}
	share, err := Provided[*shareops.Service](g)
	if err != nil {
		return err
	}
	browse, err := Provided[*browseops.Service](g)
	if err != nil {
		return err
	}
	search, err := Provided[*searchops.Service](g)
	if err != nil {
		return err
	}
	svc := ops.New(ops.Config{
		Foreground: g.Foreground,
		Background: g.Background,
		Reader:     g.Catalog.Reader,
		Clock:      g.Clock,
		Group:      g.Group,
		Log:        g.Logs.Named("agent"),
		LLM:        settings.LLM,
		Models:     llmops.NewChatModel,
		Browse:     browse,
		Search:     search,
	})
	if err := g.Step(StepSettle, "agent-runs", svc.Settle); err != nil {
		return err
	}
	if err := share.RegisterPins(svc); err != nil {
		return err
	}
	// The AgentEnabled guard reads the stored setting on each request
	// (legacy: api/setup_guards.go:15-32, RequireLLMAgentEnabled).
	g.SetAgentEnabled(func(dl wait.Deadline) (bool, error) {
		v, err := settings.System(g.Catalog.Reader, dl)
		return v.Settings.LLM.AgentEnabled, err
	})
	if err := g.Loop("agent-janitor", svc.RunJanitor); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { agenthttp.Register(api, svc, g.Clock) })
	return nil
}
