package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/tools"
)

type Status string

const (
	Pending Status = "pending"
	Running Status = "running"
	Done    Status = "done"
	Failed  Status = "failed"
	Skipped Status = "skipped"
)

type Item struct {
	ID               string `json:"id"`
	Text             string `json:"text"`
	Status           Status `json:"status,omitempty"`
	Detail           string `json:"detail,omitempty"`
	RequiresEvidence bool   `json:"requires_evidence,omitempty"`
}

type State struct {
	Title string `json:"title,omitempty"`
	Items []Item `json:"items"`
}

type Event struct {
	Generation uint64 `json:"generation,omitempty"`
	Action     string `json:"action"`
	State      State  `json:"state,omitempty"`
	ID         string `json:"id,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

type turnKey struct{}

type turnChecklist struct {
	items []Item // set by create/clear; workflow calls run serially
}

// WithTurn tracks evidence and the checklist created in this user turn.
// Neither the evidence nor this live checklist reference survives the turn.
func WithTurn(ctx context.Context) context.Context {
	return context.WithValue(tools.WithTurnEvidence(ctx), turnKey{}, &turnChecklist{})
}

func (t *turnChecklist) requiresEvidence(id string) bool {
	for _, item := range t.items {
		if item.ID == id {
			return item.RequiresEvidence
		}
	}
	return false
}

type Tool struct {
	Events chan<- Event
}

func (Tool) Name() string { return "workflow" }

func (Tool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Name:        "workflow",
		Description: "Track work with a checklist.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{
					"type": "string",
					"enum": []string{"create", "start", "complete", "fail", "skip", "clear"},
				},
				"title": map[string]any{"type": "string"},
				"items": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":                map[string]any{"type": "string"},
							"text":              map[string]any{"type": "string"},
							"requires_evidence": map[string]any{"type": "boolean", "description": "Require evidence to complete. Default: false."},
						},
						"required": []string{"id", "text"},
					},
				},
				"id":     map[string]any{"type": "string"},
				"detail": map[string]any{"type": "string"},
			},
			"required": []string{"action"},
		},
	}
}

func (t Tool) Run(ctx context.Context, input map[string]any) (string, error) {
	action := strings.TrimSpace(stringValue(input["action"]))
	if action == "" {
		return "", fmt.Errorf("workflow: missing action")
	}
	switch action {
	case "create", "start", "complete", "fail", "skip", "clear":
	default:
		return "", fmt.Errorf("workflow: unknown action %q", action)
	}
	ev := Event{
		Generation: tools.ConversationGenerationFrom(ctx),
		Action:     action,
		ID:         strings.TrimSpace(stringValue(input["id"])),
		Detail:     strings.TrimSpace(stringValue(input["detail"])),
	}
	if action == "create" {
		ev.State.Title = strings.TrimSpace(stringValue(input["title"]))
		items, err := parseItems(input["items"])
		if err != nil {
			return "", err
		}
		if len(items) == 0 {
			return "", fmt.Errorf("workflow create: provide at least one item")
		}
		ev.State.Items = items
	}
	if action != "create" && action != "clear" && ev.ID == "" {
		return "", fmt.Errorf("workflow %s: missing id", action)
	}
	if turn, _ := ctx.Value(turnKey{}).(*turnChecklist); turn != nil {
		switch action {
		case "create", "clear":
			turn.items = ev.State.Items
		case "complete":
			if turn.requiresEvidence(ev.ID) && !tools.HasTurnEvidence(ctx) {
				b, _ := json.Marshal(map[string]any{
					"ok": false, "action": action, "id": ev.ID,
					"next": "Run a relevant check with script run() or bash, or make the required edit with write_file or edit_file. After a successful call, retry workflow complete for this item.",
				})
				return string(b), nil
			}
		}
	}
	if t.Events != nil {
		select {
		case t.Events <- ev:
		default:
		}
	}
	b, _ := json.Marshal(map[string]any{"ok": true, "action": action})
	return string(b), nil
}

func parseItems(v any) ([]Item, error) {
	raw, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("workflow create: items must be an array")
	}
	items := make([]Item, 0, len(raw))
	for i, rv := range raw {
		m, ok := rv.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("workflow create: item %d must be an object", i+1)
		}
		id := strings.TrimSpace(stringValue(m["id"]))
		text := strings.TrimSpace(stringValue(m["text"]))
		if id == "" || text == "" {
			return nil, fmt.Errorf("workflow create: item %d needs id and text", i+1)
		}
		requiresEvidence := false
		if v, present := m["requires_evidence"]; present {
			var ok bool
			requiresEvidence, ok = v.(bool)
			if !ok {
				return nil, fmt.Errorf("workflow create: item %d requires_evidence must be a boolean", i+1)
			}
		}
		items = append(items, Item{ID: id, Text: text, Status: Pending, RequiresEvidence: requiresEvidence})
	}
	return items, nil
}

func stringValue(v any) string {
	s, _ := v.(string)
	return s
}
