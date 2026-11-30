package config

import (
	"strings"
	"testing"
)

func TestLoadDecisionModel(t *testing.T) {
	for _, tc := range []struct{ name, yaml, wantError string }{
		{"omitted", "", ""},
		{"configured", "decision_model: {provider: ' typesafe ', model: ' local-model ', endpoint: ' http://127.0.0.1:8070/v1/systemone '}", ""},
		{"unknown provider", "decision_model: {provider: cloudflare}", "decision_model.provider"},
		{"missing provider", "decision_model: {model: local-model}", "decision_model.provider"},
		{"relative endpoint", "decision_model: {provider: openai, endpoint: /v1/decisions}", "decision_model.endpoint"},
		{"insecure endpoint", "decision_model: {provider: openai, endpoint: 'http://example.test/decisions'}", "decision_model.endpoint"},
		{"embedded credentials", "decision_model: {provider: openrouter, endpoint: 'https://user:secret@example.test/decisions'}", "decision_model.endpoint"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := parseConfig([]byte(tc.yaml), "fixture.yaml")
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || strings.Contains(err.Error(), "secret") {
					t.Fatalf("error = %v, want %q without credentials", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.Provider != "anthropic" {
				t.Fatalf("chat provider changed: %q", c.Provider)
			}
			if tc.yaml == "" {
				if c.DecisionModel.Provider != "" {
					t.Fatal("decision model is enabled by default")
				}
			} else if d := c.DecisionModel; d.Provider != "typesafe" || d.Model != "local-model" || d.Endpoint != "http://127.0.0.1:8070/v1/systemone" {
				t.Fatalf("unexpected decision config: %+v", d)
			}
		})
	}
}
