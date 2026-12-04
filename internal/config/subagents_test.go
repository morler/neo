package config

import (
	"strings"
	"testing"
	"time"
)

func TestSubagentLimits(t *testing.T) {
	cfg, err := parseConfig([]byte("subagents: {max_agents: 3, max_wall: 2m30s}"), "test.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Subagents.MaxAgents != 3 || cfg.Subagents.MaxWall != 150*time.Second || cfg.SubagentsConfigured() {
		t.Fatalf("unexpected subagent config: %+v", cfg.Subagents)
	}
	for _, tc := range []struct{ key, value string }{
		{"max_agents", "0"}, {"max_agents", "-1"}, {"max_agents", "2.5"}, {"max_agents", "'2'"}, {"max_agents", "null"},
		{"max_wall", "0s"}, {"max_wall", "-1s"}, {"max_wall", "soon"}, {"max_wall", "null"}, {"max_wall", "15"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			_, err := parseConfig([]byte("subagents: {"+tc.key+": "+tc.value+"}"), "test.yaml")
			if err == nil || !strings.Contains(err.Error(), "test.yaml: subagents."+tc.key) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
