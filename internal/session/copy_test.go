package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/llm"
)

func copyFixture() *Session {
	return &Session{
		Metadata: Metadata{Title: "Copy fixture", CWD: "/project", Provider: "openai", Model: "test"},
		Usage:    llm.Usage{InputTokens: 11, OutputTokens: 3},
		Messages: []llm.Message{
			{Role: llm.RoleUser, DisplayText: "/review", Content: []llm.ContentBlock{{Type: "text", Text: "expanded prompt"}}},
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "tool_use", ID: "c", Name: "read_file", Input: map[string]any{"path": "private argument"}, Raw: json.RawMessage("{\"opaque\":\"private raw\"}")}}},
			{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "tool_result", ToolUseID: "c", Content: "private result", IsError: true}, {Type: "text", Text: "Steering"}}},
			{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: "text", Text: "First answer"}}},
			{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: "Second question"}}},
		},
	}
}

func TestForkEnd(t *testing.T) {
	ctx := context.Background()
	st := NewStore(t.TempDir())
	src := copyFixture()
	if err := st.Save(ctx, src); err != nil {
		t.Fatal(err)
	}
	hash := func() [32]byte {
		b, err := os.ReadFile(st.sessionPath(src.Metadata.ID))
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	before := hash()
	for _, turn := range []int{0, 2} {
		id, err := st.Fork(ctx, src.Metadata.ID, turn)
		if err != nil {
			t.Fatal(err)
		}
		got, err := st.Load(ctx, id)
		want, seedErr := st.Load(ctx, src.Metadata.ID)
		if seedErr != nil {
			t.Fatal(seedErr)
		}
		if err != nil || id == src.Metadata.ID || got.Metadata.ID != id || got.Usage != src.Usage || !reflect.DeepEqual(got.Messages, want.Messages) || got.Metadata.CWD != src.Metadata.CWD || got.Metadata.Provider != src.Metadata.Provider || got.Metadata.Model != src.Metadata.Model {
			t.Fatalf("unexpected fork: %+v, %v", got, err)
		}
	}
	for _, tc := range []struct {
		turn int
		want string
	}{{1, "no per-turn usage checkpoint"}, {3, "does not exist"}} {
		_, err := st.Fork(ctx, src.Metadata.ID, tc.turn)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("turn %d: %v", tc.turn, err)
		}
	}
	if after := hash(); after != before {
		t.Fatal("source file changed")
	}
	rows, err := st.List(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatalf("index: %+v, %v", rows, err)
	}
}

func TestWriteMarkdown(t *testing.T) {
	var out strings.Builder
	if err := WriteMarkdown(&out, copyFixture()); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"# Copy fixture", "Created:", "Updated:", "Provider: openai", "Model: test", "## Turn 1", "## Turn 2", "/review", "Tool call: read_file", "Tool result: read_file (error)", "Steering", "First answer", "Second question"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("missing %q", s)
		}
	}
	for _, s := range []string{"expanded prompt", "private argument", "private result", "private raw", "## Turn 3"} {
		if strings.Contains(out.String(), s) {
			t.Errorf("unexpected %q", s)
		}
	}
}
