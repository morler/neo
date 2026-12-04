package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/owainlewis/neo/internal/config"
	"github.com/owainlewis/neo/internal/subagent"
)

func TestSubagentBudget(t *testing.T) {
	defaults := subagent.DefaultBudget()
	if got := subagentBudget(nil); got != defaults || got.MaxAgents != 20 || got.MaxWall != 15*time.Minute {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	for _, tc := range []struct {
		cfg  config.Backend
		want subagent.Budget
	}{
		{config.Backend{MaxAgents: 3}, subagent.Budget{MaxAgents: 3, MaxWall: defaults.MaxWall}},
		{config.Backend{MaxWall: 2 * time.Minute}, subagent.Budget{MaxAgents: defaults.MaxAgents, MaxWall: 2 * time.Minute}},
	} {
		if got := subagentBudget(&config.Config{Subagents: tc.cfg}); got != tc.want {
			t.Errorf("got %+v, want %+v", got, tc.want)
		}
	}
}

func TestDoctorReportsSubagentBudget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	for _, tc := range []struct{ body, want string }{
		{"{}", "max_agents=20, max_wall=15m0s per subagent"},
		{"subagents: {max_agents: 3, max_wall: 42s}", "max_agents=3, max_wall=42s per subagent"},
	} {
		if err := os.WriteFile("neo.yaml", []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		runDoctor(context.Background(), &out)
		if !strings.Contains(out.String(), tc.want) {
			t.Fatalf("doctor did not report %q:\n%s", tc.want, &out)
		}
	}
}
