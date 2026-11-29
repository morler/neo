package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/owainlewis/neo/internal/session"
)

func TestChatFileEditsPersistsCoordinatorAndSubagentScriptWrites(t *testing.T) {
	backend := &customBackend{respond: func(n int) (int, string) {
		switch n {
		case 0:
			return toolCallResponse("write", "write_file", `{"path":"shared.txt","content":"one\nkeep\n"}`)
		case 1:
			return toolCallResponse("delegate", "agent", `{"mode":"work","prompt":"update shared.txt"}`)
		case 2:
			return toolCallResponse("nested", "script", `{"source":"tools.edit_file({path: 'shared.txt', old_string: 'one', new_string: 'two'})"}`)
		case 3:
			return textResponse("child done")
		default:
			return textResponse("coordinator done")
		}
	}}
	server := backend.start(t)
	dir, _ := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "")
	if err := os.WriteFile("manual.txt", []byte("external edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := session.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.Create(t.Context(), session.Metadata{CWD: dir})
	if err != nil {
		t.Fatal(err)
	}
	id := sess.Metadata.ID
	runWorkflowChat(t, store, id, "update the shared file", func(ctx context.Context, streams stdio) bool {
		_, ok := runOneChatSession(ctx, store, sess, "", streams)
		return ok
	}, func(saved *session.Session) bool { return len(saved.Messages) > 0 })
	loaded, err := store.Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	rows := loaded.FileEdits
	if len(rows) != 2 || rows[0].Subagent != 0 || rows[1].Subagent != 1 ||
		rows[0].Added != 2 || rows[0].Deleted != 0 || rows[1].Added != 1 || rows[1].Deleted != 1 {
		t.Fatalf("wrong saved edits: %+v", rows)
	}
	for _, row := range rows {
		if filepath.Base(row.Path) != "shared.txt" || row.First.IsZero() || row.First != row.Last || row.Uncounted != 0 {
			t.Fatalf("wrong saved edit: %+v", row)
		}
	}
	runWorkflowChat(t, store, id, "/clear", func(ctx context.Context, streams stdio) bool {
		return resumeSession(ctx, id, "", streams) == 0
	}, func(saved *session.Session) bool { return len(saved.Messages) == 0 })
	loaded, err = store.Load(t.Context(), id)
	if err != nil || len(loaded.FileEdits) != 0 {
		t.Fatalf("/clear did not clear saved edits: %+v, %v", loaded, err)
	}
	if n := backend.chatRequestCount(); n != 5 {
		t.Fatalf("got %d provider requests, want 5", n)
	}
}
