package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/owainlewis/neo/internal/goal"
	"github.com/owainlewis/neo/internal/session"
	"github.com/owainlewis/neo/internal/workflow"
)

func TestChatSavesWorkflowAndResumeContinuesIt(t *testing.T) {
	backend := &customBackend{respond: func(n int) (int, string) {
		switch n {
		case 0:
			return toolCallResponse("create", "workflow", `{"action":"create","title":"Release plan","items":[{"id":"a","text":"Inspect"},{"id":"b","text":"Verify"}]}`)
		case 1:
			return toolCallResponse("finish", "workflow", `{"action":"complete","id":"a","detail":"Sources checked"}`)
		case 2:
			return toolCallResponse("start", "workflow", `{"action":"start","id":"b","detail":"Verify the saved result"}`)
		case 3:
			return textResponse("Checked the sources.")
		default:
			return textResponse("Resumed the saved work.")
		}
	}}
	server := backend.start(t)
	dir, _ := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "")
	store, err := session.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	sess, err := store.Create(ctx, session.Metadata{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	id := sess.Metadata.ID
	want := &workflow.State{Title: "Release plan", Items: []workflow.Item{
		{ID: "a", Text: "Inspect", Status: workflow.Done, Detail: "Sources checked"},
		{ID: "b", Text: "Verify", Status: workflow.Running, Detail: "Verify the saved result"},
	}}

	runWorkflowChat(t, store, id, "check the source", func(ctx context.Context, streams stdio) bool {
		_, ok := runOneChatSession(ctx, store, sess, "", streams)
		return ok
	}, func(saved *session.Session) bool {
		// Wait for the final assistant message, not merely the progress update.
		for _, msg := range saved.Messages {
			for _, block := range msg.Content {
				if block.Text == "Checked the sources." {
					return true
				}
			}
		}
		return false
	})
	sess, err = store.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sess.Workflow, want) || sess.Goal != nil {
		t.Fatalf("workflow = %#v, goal = %#v; want %#v, nil", sess.Workflow, sess.Goal, want)
	}

	mgr, err := goal.NewManager(nil, goal.Limits{MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Start("follow the plan"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Pause("close the first TUI"); err != nil {
		t.Fatal(err)
	}
	sess.Goal = mgr.Snapshot()
	if err := store.Save(ctx, sess); err != nil {
		t.Fatal(err)
	}
	runWorkflowChat(t, store, id, "/goal resume", func(ctx context.Context, streams stdio) bool {
		return resumeSession(ctx, id, "", streams) == 0
	}, func(saved *session.Session) bool { return saved.Goal != nil && saved.Goal.Status == goal.BudgetLimited })
	calls := backend.recorded(t)
	if len(calls) != 5 {
		t.Fatalf("got %d model requests, want four original and one resumed", len(calls))
	}
	msg := calls[4].Messages[len(calls[4].Messages)-1]
	prompt, _ := msg.Content.(string)
	if msg.Role != "user" || !strings.HasPrefix(prompt, "↳ goal continuation 1/") ||
		!strings.Contains(prompt, "[running] \"Verify\": \"Verify the saved result\"") ||
		strings.Contains(prompt, "Sources checked") {
		t.Fatalf("first continuation after neo resume did not carry only the unfinished item: %#v", msg)
	}

	runWorkflowChat(t, store, id, "/clear", func(ctx context.Context, streams stdio) bool {
		return resumeSession(ctx, id, "", streams) == 0
	}, func(saved *session.Session) bool { return len(saved.Messages) == 0 })
	data, err := os.ReadFile(filepath.Join(store.Dir(), id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"workflow"`) || strings.Contains(string(data), `"goal"`) {
		t.Fatalf("/clear did not remove the saved workflow and goal: %s", data)
	}
	if n := backend.chatRequestCount(); n != 5 {
		t.Fatalf("resume/clear made a model request: got %d requests, want 5", n)
	}
}

func TestChatWorkflowRequiresEvidenceBeforeCompleting(t *testing.T) {
	const finished = "Verification finished."
	backend := &customBackend{respond: func(n int) (int, string) {
		switch n {
		case 0:
			return toolCallResponse("create", "workflow", `{"action":"create","items":[{"id":"verify","text":"Verify","requires_evidence":true}]}`)
		case 1:
			return toolCallResponse("start", "workflow", `{"action":"start","id":"verify"}`)
		case 2:
			return toolCallResponse("early", "workflow", `{"action":"complete","id":"verify"}`)
		case 3:
			return toolCallResponse("check", "bash", `{"command":"exit 0"}`)
		case 4:
			return toolCallResponse("finish", "workflow", `{"action":"complete","id":"verify","detail":"Check passed"}`)
		default:
			return textResponse(finished)
		}
	}}
	server := backend.start(t)
	dir, _ := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "")
	store, err := session.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	sess, err := store.Create(ctx, session.Metadata{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	id := sess.Metadata.ID
	runWorkflowChat(t, store, id, "verify the work", func(ctx context.Context, streams stdio) bool {
		_, ok := runOneChatSession(ctx, store, sess, "", streams)
		return ok
	}, func(saved *session.Session) bool {
		for _, msg := range saved.Messages {
			for _, block := range msg.Content {
				if block.Text == finished {
					return true
				}
			}
		}
		return false
	})
	saved, err := store.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := []workflow.Item{{ID: "verify", Text: "Verify", Status: workflow.Done, Detail: "Check passed", RequiresEvidence: true}}
	if saved.Workflow == nil || !reflect.DeepEqual(saved.Workflow.Items, want) {
		t.Fatalf("saved workflow = %#v, want items %+v", saved.Workflow, want)
	}
	calls := backend.recorded(t)
	if len(calls) != 6 {
		t.Fatalf("model received %d requests, want 6", len(calls))
	}
	msg := calls[3].Messages[len(calls[3].Messages)-1]
	text, _ := msg.Content.(string)
	var result struct {
		OK   *bool  `json:"ok"`
		Next string `json:"next"`
	}
	if err := json.Unmarshal([]byte(text), &result); err != nil || msg.Role != "tool" || result.OK == nil || *result.OK || result.Next == "" {
		t.Fatalf("model did not receive an actionable rejection: %#v (%v)", msg, err)
	}
}

// Drive the real Bubble Tea event loop with a pipe, waiting for the atomic
// session write before quitting. The fake provider never leaves localhost.
func runWorkflowChat(t *testing.T, store *session.Store, id, input string, chat func(context.Context, stdio) bool, saved func(*session.Session) bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	var stderr strings.Builder
	done := make(chan bool, 1)
	go func() {
		done <- chat(ctx, stdio{in: r, out: io.Discard, err: &stderr})
	}()
	go func() {
		_, _ = io.WriteString(w, input+"\r")
	}()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case ok := <-done:
			t.Fatalf("TUI exited before saving (ok=%t): %s", ok, stderr.String())
		case <-ctx.Done():
			go func() { _, _ = io.WriteString(w, "\x03") }()
			select {
			case <-done:
			case <-time.After(time.Second):
			}
			t.Fatalf("TUI did not save after %q", input)
		case <-ticker.C:
			loaded, err := store.Load(ctx, id)
			if err == nil && saved(loaded) {
				go func() { _, _ = io.WriteString(w, "\x03") }()
				select {
				case ok := <-done:
					if !ok {
						t.Fatalf("TUI failed to quit: %s", stderr.String())
					}
				case <-ctx.Done():
					t.Fatal("TUI did not quit")
				}
				return
			}
		}
	}
}
