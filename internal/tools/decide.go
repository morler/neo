package tools

import (
	"bytes"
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
	object := schema{"type": "object"}
	array := schema{"type": "array"}
	question := schema{
		"type": "object",
		"properties": schema{
			"name":         text,
			"type":         schema{"type": "string", "enum": []string{"choice", "noul", "score"}, "description": "Defaults to choice for the legacy choices array."},
			"instructions": schema{"description": "What to decide; text or structured instructions", "anyOf": []schema{text, object, array}},
			"choices":      schema{"type": "array", "items": choice, "minItems": 2, "maxItems": 255, "description": "Choice only; use this array or criteria, not both."},
			"criteria":     schema{"description": "Explicit choice: option-to-description object. Noul: optional true/false descriptions (System One only). Score: 2–10 ordered level descriptions, lowest first.", "anyOf": []schema{object, array}},
		},
		"required": []string{"name", "instructions"},
	}
	return llm.ToolSpec{
		Name:        d.Name(),
		Description: "Ask the configured decision model a batch of named choice, noul, or score questions. Returns named answers: choice plus confidence, noul (probability of true), or score plus confidence, legend, and probabilities. The state and questions go to the configured endpoint; include only the data it needs.",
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
	decoder := json.NewDecoder(bytes.NewReader(request))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&batch); err != nil {
		return "", fmt.Errorf("invalid decision input: expected state and named choice, noul, or score questions with supported fields")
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
