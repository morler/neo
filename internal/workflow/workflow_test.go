package workflow

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/tools"
)

func TestToolCreateEmitsWorkflow(t *testing.T) {
	events := make(chan Event, 1)
	tool := Tool{Events: events}

	ctx := tools.WithConversationGeneration(context.Background(), 7)
	out, err := tool.Run(ctx, map[string]any{
		"action": "create",
		"title":  "Release",
		"items": []any{
			map[string]any{"id": "1", "text": "Review code"},
			map[string]any{"id": "2", "text": "Run tests"},
		},
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if out == "" {
		t.Fatal("expected JSON acknowledgement")
	}

	select {
	case ev := <-events:
		if ev.Generation != 7 {
			t.Fatalf("generation = %d, want 7", ev.Generation)
		}
		if ev.Action != "create" {
			t.Fatalf("action = %q, want create", ev.Action)
		}
		if ev.State.Title != "Release" {
			t.Fatalf("title = %q, want Release", ev.State.Title)
		}
		if len(ev.State.Items) != 2 {
			t.Fatalf("items = %d, want 2", len(ev.State.Items))
		}
		if ev.State.Items[0].Status != Pending {
			t.Fatalf("status = %q, want pending", ev.State.Items[0].Status)
		}
	default:
		t.Fatal("expected workflow event")
	}
}

func TestToolRequiresIDForStatusActions(t *testing.T) {
	tool := Tool{Events: make(chan Event, 1)}
	if _, err := tool.Run(context.Background(), map[string]any{"action": "start"}); err == nil {
		t.Fatal("expected missing id error")
	}
}

func TestToolRejectsUnknownActionWithoutEmittingEvent(t *testing.T) {
	events := make(chan Event, 1)
	tool := Tool{Events: events}

	if _, err := tool.Run(context.Background(), map[string]any{"action": "archive", "id": "1"}); err == nil {
		t.Fatal("expected unknown action error")
	}
	select {
	case ev := <-events:
		t.Fatalf("unexpected workflow event: %+v", ev)
	default:
	}
}

func TestToolRequiresEvidenceOnlyForOptedInItems(t *testing.T) {
	events := make(chan Event, 8)
	tool := Tool{Events: events}
	ctx := WithTurn(t.Context())
	run := func(ctx context.Context, input map[string]any, wantOK bool) {
		t.Helper()
		out, err := tool.Run(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			OK   *bool  `json:"ok"`
			Next string `json:"next"`
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil || result.OK == nil || *result.OK != wantOK {
			t.Fatalf("result = %s (%v), want ok=%t", out, err, wantOK)
		}
		if !wantOK && (!strings.Contains(result.Next, "run()") || !strings.Contains(result.Next, "retry")) {
			t.Fatalf("no actionable next step: %s", out)
		}
		if wantOK && result.Next != "" {
			t.Fatalf("success includes a hint: %s", out)
		}
	}
	create := map[string]any{"action": "create", "items": []any{
		map[string]any{"id": "verify", "text": "Verify", "requires_evidence": true},
		map[string]any{"id": "read", "text": "Read"},
		map[string]any{"id": "note", "text": "Note", "requires_evidence": false},
	}}
	complete := map[string]any{"action": "complete", "id": "verify"}
	run(ctx, create, true)
	if ev := <-events; !ev.State.Items[0].RequiresEvidence || ev.State.Items[1].RequiresEvidence || ev.State.Items[2].RequiresEvidence {
		t.Fatalf("unexpected evidence flags in create event: %+v", ev.State.Items)
	}
	for _, id := range []string{"read", "note"} {
		run(ctx, map[string]any{"action": "complete", "id": id}, true)
		if ev := <-events; ev.Action != "complete" || ev.ID != id {
			t.Fatalf("unexpected completion event: %+v", ev)
		}
	}
	run(ctx, map[string]any{"action": "start", "id": "verify"}, true)
	<-events
	run(ctx, complete, false)
	select {
	case ev := <-events:
		t.Fatalf("rejected completion sent a mutation: %+v", ev)
	default:
	}
	if _, err := (tools.WriteFile{}).Run(ctx, map[string]any{"path": filepath.Join(t.TempDir(), "proof"), "content": "ok"}); err != nil {
		t.Fatal(err)
	}
	run(ctx, complete, true)
	if ev := <-events; ev.Action != "complete" || ev.ID != "verify" {
		t.Fatalf("unexpected completion after evidence: %+v", ev)
	}

	fresh := WithTurn(ctx)
	run(fresh, create, true)
	<-events
	run(fresh, complete, false)
	run(fresh, map[string]any{"action": "clear"}, true)
	<-events
	run(fresh, complete, true)
}

func TestToolRejectsNonBooleanEvidenceFlag(t *testing.T) {
	_, err := (Tool{}).Run(WithTurn(t.Context()), map[string]any{
		"action": "create", "items": []any{map[string]any{"id": "a", "text": "Verify", "requires_evidence": "true"}},
	})
	if err == nil || !strings.Contains(err.Error(), "requires_evidence must be a boolean") {
		t.Fatalf("error = %v, want invalid evidence flag", err)
	}
}
