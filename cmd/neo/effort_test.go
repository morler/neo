package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/config"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
	"github.com/owainlewis/neo/internal/profile"
	"github.com/owainlewis/neo/internal/session"
)

// resetEffortOverride isolates the package-level flag between tests; it is
// written once at startup and would otherwise leak into the next case.
func resetEffortOverride(t *testing.T) {
	t.Helper()
	old := effortOverride
	t.Cleanup(func() { effortOverride = old })
	effortOverride = ""
}

func TestTakeEffortFlagAcceptsBothForms(t *testing.T) {
	resetEffortOverride(t)
	for _, args := range [][]string{
		{"--effort=HIGH", "run", "task"},
		{"--effort", "High", "run", "task"},
	} {
		effortOverride = ""
		rest := takeEffortFlag(args)
		if effortOverride != "high" {
			t.Fatalf("%v: effortOverride = %q, want high", args, effortOverride)
		}
		if strings.Join(rest, " ") != "run task" {
			t.Fatalf("%v: leftover args = %v, want the rest untouched", args, rest)
		}
	}
}

func TestTakeEffortFlagLeavesOtherArgsAlone(t *testing.T) {
	resetEffortOverride(t)
	rest := takeEffortFlag([]string{"run", "--json", "task"})
	if effortOverride != "" {
		t.Fatalf("effortOverride = %q, want empty", effortOverride)
	}
	if strings.Join(rest, " ") != "run --json task" {
		t.Fatalf("args = %v, want them unchanged", rest)
	}
}

func TestTakeEffortFlagPassesUnknownValuesThrough(t *testing.T) {
	// The flag does not police the vocabulary: the backend does, and its error
	// is what a user sees.
	resetEffortOverride(t)
	takeEffortFlag([]string{"--effort=ultra"})
	if effortOverride != "ultra" {
		t.Fatalf("effortOverride = %q, want ultra", effortOverride)
	}
}

// TestEffortFlagDoesNotRewriteTheConfig is the contract that separates --effort
// from /effort: a one-off invocation must not silently change the saved
// default.
func TestEffortFlagDoesNotRewriteTheConfig(t *testing.T) {
	resetEffortOverride(t)
	dir := t.TempDir()
	body := "provider: anthropic\nmodel: claude-opus-5\n"
	path := filepath.Join(dir, "neo.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	rest := takeEffortFlag([]string{"--effort=high"})
	if strings.Join(rest, " ") != "" {
		t.Fatalf("args not consumed: %v", rest)
	}
	if effortOverride != "high" {
		t.Fatalf("effortOverride = %q, want high", effortOverride)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != body {
		t.Fatalf("--effort rewrote the config:\n%s", after)
	}
}

// TestLoadConfigAppliesTheEffortOverride checks the flag beats a model setting
// without changing either of the configured values.
func TestLoadConfigAppliesTheEffortOverride(t *testing.T) {
	resetEffortOverride(t)
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	if err := os.WriteFile(filepath.Join(dir, "neo.yaml"),
		[]byte(effortConfigYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	effortOverride = "high"
	var errOut strings.Builder
	cfg, ok := loadConfig(&errOut)
	if !ok {
		t.Fatalf("loadConfig failed: %s", errOut.String())
	}
	if got := cfg.EffortFor(cfg.Provider, cfg.Model); got != "high" {
		t.Fatalf("resolved effort = %q, want high", got)
	}
	if got := cfg.Effort(); got != "low" {
		t.Fatalf("global default = %q, want low", got)
	}
	reloaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.EffortFor(reloaded.Provider, reloaded.Model); got != "medium" {
		t.Fatalf("reloaded model effort = %q, want medium", got)
	}
	if got := reloaded.Effort(); got != "low" {
		t.Fatalf("reloaded global default = %q, want low", got)
	}
}

const effortConfigYAML = `provider: anthropic
model: claude-opus-5
reasoning_effort: low
model_settings:
  anthropic:
    claude-opus-5:
      reasoning_effort: medium
    other-model:
      reasoning_effort: 2048
`

// An identifiable fake lets the real startup and switch code resolve effort
// using the same provider names as a live adapter, without network calls.
type effortProvider struct {
	llmtest.FakeProvider
	name string
}

func (p *effortProvider) Name() string { return p.name }

func TestHeadlessAgentSendsResolvedEffort(t *testing.T) {
	for _, tc := range []struct{ model, override, want string }{
		{"shared", "", "high"}, {"unlisted", "", "low"}, {"shared", "none", "none"},
	} {
		cfg := &config.Config{Provider: "openai", ReasoningEffort: "low", ModelSettings: map[string]map[string]config.ModelSettings{
			"openai": {"shared": {ReasoningEffort: "high"}},
		}}
		cfg.SetEffortOverride(tc.override)
		prov := &effortProvider{name: "openai-codex"}
		prov.Responses = []llm.Response{llmtest.Text("done")}
		ag, _, ok := headlessAgent(t.Context(), cfg, prov, tc.model, "", stdio{err: io.Discard})
		if !ok {
			t.Fatal("headlessAgent failed to start")
		}
		if _, err := ag.Send(t.Context(), "task"); err != nil {
			t.Fatal(err)
		}
		if got := prov.Calls[0].Effort; got != tc.want {
			t.Errorf("model %q, override %q: request effort = %q, want %q", tc.model, tc.override, got, tc.want)
		}
	}
}

func TestChatEffortFollowsModelUntilExplicitlyOverridden(t *testing.T) {
	resetEffortOverride(t)
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("neo.yaml", []byte(effortConfigYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, ok := loadConfig(io.Discard)
	if !ok {
		t.Fatal("loadConfig failed")
	}
	prov := &effortProvider{name: "anthropic"}
	prov.Responses = []llm.Response{llmtest.Text("done")}
	// Simulate a resumed session on a different model than the config default.
	setup, _ := buildChatRuntime(t.Context(), session.NewStore(t.TempDir()), cfg, prov, "anthropic", "other-model",
		&session.Session{}, profile.Profile{}, dir, dir, stdio{err: io.Discard})
	rt := setup.runtime
	assertEffort := func(want string) {
		t.Helper()
		if got := rt.ag.Effort(); got != want {
			t.Fatalf("agent effort = %q, want %q", got, want)
		}
		if got := rt.runner.Effort; got != want {
			t.Fatalf("child effort = %q, want %q", got, want)
		}
	}
	assertEffort("2048")
	if _, err := rt.ag.Send(t.Context(), "task"); err != nil {
		t.Fatal(err)
	}
	if got := prov.Calls[0].Effort; got != "2048" {
		t.Fatalf("resumed chat request effort = %q, want 2048", got)
	}
	if err := rt.switchModel("unlisted"); err != nil {
		t.Fatal(err)
	}
	assertEffort("low")
	if err := rt.switchEffort("HIGH"); err != nil {
		t.Fatal(err)
	}
	assertEffort("high")
	if err := rt.switchModel("claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	assertEffort("high")

	reloaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Effort(); got != "high" {
		t.Fatalf("persisted global effort = %q, want high", got)
	}
	if got := reloaded.EffortFor("anthropic", "claude-opus-5"); got != "medium" {
		t.Fatalf("persisted model effort = %q, want the original medium", got)
	}
}

func TestChatEffortStaysUnchangedWhenWritesFail(t *testing.T) {
	blockedHome(t)
	cfg := keylessConfig()
	cfg.ReasoningEffort = "low"
	cfg.ModelSettings = map[string]map[string]config.ModelSettings{
		"local": {cfg.Model: {ReasoningEffort: "high"}},
	}
	rt := chatRuntimeFor(cfg)
	rt.applyEffort()
	for _, change := range []func() error{
		func() error { return rt.switchEffort("none") },
		func() error { return rt.switchModel("unlisted") },
		func() error { _, err := rt.switchProvider(context.Background(), "other"); return err },
	} {
		if err := change(); err == nil {
			t.Fatal("expected persistence to fail")
		}
		if got := rt.ag.Effort(); got != "high" {
			t.Fatalf("effort after failed write = %q, want high", got)
		}
		if got := cfg.EffortFor("local", "unlisted"); got != "low" {
			t.Fatalf("fallback after failed write = %q, want low", got)
		}
	}
}

func TestHeadlessResultReportsEffort(t *testing.T) {
	res := headlessResult{Provider: "anthropic", Model: "m", Effort: "low"}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"effort":"low"`) {
		t.Fatalf("headless summary lost the effort: %s", b)
	}
	empty, err := json.Marshal(headlessResult{Provider: "p", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(empty), "effort") {
		t.Fatalf("unset effort should be omitted, got %s", empty)
	}
}
