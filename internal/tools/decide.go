package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/owainlewis/neo/internal/decision"
	"github.com/owainlewis/neo/internal/llm"
)

// Decide passes only explicitly supplied state and questions to a decision API.
type Decide struct {
	Client *decision.Client
}

func (Decide) Name() string { return "decide" }

func (d Decide) Spec() llm.ToolSpec {
	type schema = map[string]any
	text := schema{"type": "string"}
	choice := schema{
		"type":       "object",
		"properties": schema{"value": text, "description": text},
		"required":   []string{"value", "description"},
	}
	question := schema{
		"type": "object",
		"properties": schema{
			"name":         text,
			"instructions": text,
			"choices":      schema{"type": "array", "items": choice, "minItems": 2},
		},
		"required": []string{"name", "instructions", "choices"},
	}
	return llm.ToolSpec{
		Name:        d.Name(),
		Description: "Ask the configured decision model a batch of named choice questions. Returns each choice and its upstream confidence. The state and questions are sent to the configured decision endpoint; include only the data it needs.",
		InputSchema: schema{
			"type": "object",
			"properties": schema{
				"state":     schema{"description": "Shared text or JSON object about which to decide", "anyOf": []schema{text, {"type": "object"}}},
				"questions": schema{"type": "array", "items": question, "minItems": 1},
			},
			"required": []string{"state", "questions"},
		},
	}
}

func (d Decide) Run(ctx context.Context, input map[string]any) (string, error) {
	request, err := json.Marshal(map[string]any{"state": input["state"], "questions": input["questions"]})
	if err != nil {
		return "", fmt.Errorf("invalid decision input")
	}
	var batch decision.Input
	if err := json.Unmarshal(request, &batch); err != nil {
		return "", fmt.Errorf("invalid decision input: expected state and a list of named choice questions")
	}
	answers, err := d.Client.Ask(ctx, batch)
	if err != nil {
		return "", err
	}
	result, err := json.Marshal(map[string]any{"answers": answers})
	if err != nil {
		return "", fmt.Errorf("could not encode decision answers")
	}
	if len(result) > MaxOutputBytes {
		return "", fmt.Errorf("decision answers exceed the tool output limit; send fewer questions")
	}
	return string(result), nil
}
