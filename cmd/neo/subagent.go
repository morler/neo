package main

import (
	"context"
	"fmt"
	"time"

	"github.com/owainlewis/neo/internal/config"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/subagent"
	"github.com/owainlewis/neo/internal/tools/outputarchive"
)

// subagentBackend resolves the optional worker backend. The zero-value config
// keeps the existing behavior: workers follow the coordinator. A configured
// backend stays independent, and credential/setup failures become worker
// failures so the coordinator can report them and continue.
func subagentBackend(ctx context.Context, cfg *config.Config, fallback llm.Provider, fallbackModel string) (llm.Provider, string, bool) {
	if cfg == nil || !cfg.SubagentsConfigured() {
		return fallback, fallbackModel, true
	}
	prov, err := checkedProvider(ctx, cfg, cfg.Subagents.Provider)
	if err != nil {
		prov = unavailableProvider{
			name: cfg.Subagents.Provider,
			err: fmt.Errorf("subagent backend %s/%s is unavailable: %w",
				cfg.Subagents.Provider, cfg.Subagents.Model, err),
		}
	}
	return prov, cfg.Subagents.Model, false
}

type unavailableProvider struct {
	name string
	err  error
}

func (p unavailableProvider) Name() string { return p.name }

func (p unavailableProvider) Complete(context.Context, llm.Request) (*llm.Response, error) {
	return nil, p.err
}

// chatAgentTool builds the agent tool for an interactive chat session.
func chatAgentTool(prov llm.Provider, model, cwd, root string, cfg *config.Config, archive outputarchive.Store) (subagent.AgentTool, <-chan subagent.Event, *subagent.AgentRunner) {
	runner := &subagent.AgentRunner{
		Provider:     prov,
		DefaultModel: model,
		// A child may run on a different model than the coordinator, so the
		// window is resolved when the worker is built rather than copied from
		// the parent's setting.
		WindowFor: func(provider, workerModel string) int {
			return cfg.ContextWindowFor(provider, workerModel)
		},
		Root:        root,
		BashTimeout: 5 * time.Minute,
		// Same decision as the coordinator's registry (registryFor), so a
		// session that enabled the tool does not end up with children that
		// cannot use it.
		Script:   cfg != nil && cfg.ScriptEnabled(),
		CodeMode: cfg == nil || !cfg.ClassicCodeMode(),
		Archive:  archive,
	}
	sup := subagent.NewSupervisor(runner, subagentBudget(cfg))
	return subagent.AgentTool{Sup: sup, Dir: cwd}, sup.Events, runner
}

func subagentBudget(cfg *config.Config) subagent.Budget {
	budget := subagent.DefaultBudget()
	if cfg != nil {
		if cfg.Subagents.MaxAgents > 0 {
			budget.MaxAgents = cfg.Subagents.MaxAgents
		}
		if cfg.Subagents.MaxWall > 0 {
			budget.MaxWall = cfg.Subagents.MaxWall
		}
	}
	return budget
}
