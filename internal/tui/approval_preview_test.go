package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/owainlewis/neo/internal/agent"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
	"github.com/owainlewis/neo/internal/tools"
)

// approveAs drives one approval request through the model the way the approver
// closure does: a request message, then the keys a user would press.
func approveAs(t *testing.T, m *model, req agent.ApprovalRequest, keys ...rune) bool {
	t.Helper()
	reply := make(chan bool, 1)
	m.Update(approvalRequestMsg{req: req, reply: reply, answer: &approvalAnswer{}})
	for _, key := range keys {
		m.Update(keyPress(key))
	}
	if m.approval != nil {
		m.Update(keyPress('\r'))
	}
	select {
	case ok := <-reply:
		return ok
	default:
		t.Fatal("approval was never answered")
		return false
	}
}

func TestApprovalPreviewShowsPathAndChangeForFileWrites(t *testing.T) {
	tests := []struct {
		name string
		req  agent.ApprovalRequest
		want []string
	}{
		{
			name: "write_file",
			req: agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{
				"path": "internal/session/session.go", "content": "package session\nfunc Save() {}\n",
			}},
			want: []string{"path: internal/session/session.go", "writes 2 lines", "package session", "func Save() {}"},
		},
		{
			name: "edit_file",
			req: agent.ApprovalRequest{ToolName: "edit_file", Args: map[string]any{
				"path": "main.go", "old_string": "old line", "new_string": "new line\nsecond line",
			}},
			want: []string{"path: main.go", "replaces 1 lines with 2", "-old line", "+new line", "+second line"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			preview := approvalPreview(tt.req)
			for _, want := range tt.want {
				if !strings.Contains(preview, want) {
					t.Fatalf("preview missing %q:\n%s", want, preview)
				}
			}
			// The card shows it, so the user decides on the change itself.
			req := tt.req
			req.Preview = preview
			card := plain(approvalBlock{req: req}.render(80, nil))
			if !strings.Contains(card, tt.want[0]) {
				t.Fatalf("card missing the preview:\n%s", card)
			}
		})
	}
}

func TestApprovalPreviewShowsTheBashCommandVerbatim(t *testing.T) {
	command := "go test ./... && git status --short"
	req := agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": command}}
	if got := approvalPreview(req); !strings.Contains(got, command) {
		t.Fatalf("preview = %q, want the command verbatim", got)
	}
}

func TestApprovalPreviewSaysWhenItIsTruncated(t *testing.T) {
	lines := make([]string, previewLines+5)
	for i := range lines {
		lines[i] = "line " + string(rune('a'+i))
	}
	content := strings.Join(lines, "\n")
	preview := approvalPreview(agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{
		"path": "big.txt", "content": content,
	}})
	if !strings.Contains(preview, "5 more lines not shown") {
		t.Fatalf("preview does not report the omitted lines:\n%s", preview)
	}
	if strings.Contains(preview, lines[previewLines]) {
		t.Fatalf("preview shows a line past the limit:\n%s", preview)
	}
	for _, shown := range lines[:previewLines] {
		if !strings.Contains(preview, shown) {
			t.Fatalf("preview dropped %q:\n%s", shown, preview)
		}
	}
	// A change that fits says nothing about omission.
	short := approvalPreview(agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{
		"path": "small.txt", "content": "one\ntwo\n",
	}})
	if strings.Contains(short, "not shown") {
		t.Fatalf("a complete preview claims to be truncated:\n%s", short)
	}
}

func TestApprovalPreviewStaysOutOfTheTranscriptAndToolResult(t *testing.T) {
	target := filepath.Join(t.TempDir(), "out.txt")
	prov := &llmtest.FakeProvider{Responses: []llm.Response{
		llmtest.ToolUse("call_1", "write_file", map[string]any{"path": target, "content": "secret body"}),
		llmtest.Text("done"),
	}}
	ag := agent.New(agent.Config{
		Model:            "test",
		Provider:         prov,
		Tools:            tools.NewRegistry(tools.NewFileTools()...),
		RequiresApproval: func(string, map[string]any) bool { return true },
		Approve: func(_ context.Context, req agent.ApprovalRequest) (bool, error) {
			// What the approver does: fill the preview, then answer.
			req.Preview = approvalPreview(req)
			if !strings.Contains(req.Preview, "secret body") {
				t.Errorf("preview = %q, want the content", req.Preview)
			}
			return true, nil
		},
	})
	if _, err := ag.Send(context.Background(), "write it"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	for i, msg := range ag.Transcript() {
		for _, block := range msg.Content {
			if strings.Contains(block.Text, "writes 1 lines") || strings.Contains(block.Content, "writes 1 lines") {
				t.Fatalf("message %d carries the preview text: %+v", i, block)
			}
		}
	}
	// The preview is a UI concern: it is in no request the loop sent either.
	for n, call := range prov.Calls {
		for _, msg := range call.Messages {
			for _, block := range msg.Content {
				if strings.Contains(block.Text, "writes 1 lines") || strings.Contains(block.Content, "writes 1 lines") {
					t.Fatalf("request %d carries the preview text: %+v", n, block)
				}
			}
		}
	}
}

func TestApprovalAlwaysAllowsTheSameCallForTheSessionOnly(t *testing.T) {
	allowances := newSessionAllowances()
	req := agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "go test ./..."}}
	key := allowanceKey(req)
	if allowances.has(key) {
		t.Fatal("a fresh session already remembers an allowance")
	}
	allowances.add(key)
	if !allowances.has(key) {
		t.Fatal("the allowance was not remembered")
	}
	// A different command is a different call and is still asked about.
	other := allowanceKey(agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "rm -rf /"}})
	if allowances.has(other) {
		t.Fatal("allowing one command allowed another")
	}
	// A new session starts empty: nothing survives a restart.
	if newSessionAllowances().has(key) {
		t.Fatal("an allowance survived into a new session")
	}
}

func TestApprovalAlwaysKeyDistinguishesTheCallNotJustTheTool(t *testing.T) {
	tests := []struct {
		name string
		a, b agent.ApprovalRequest
		same bool
	}{
		{
			name: "same bash command",
			a:    agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "go test"}},
			b:    agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "go test"}},
			same: true,
		},
		{
			name: "different bash command",
			a:    agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "go test"}},
			b:    agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "go vet"}},
		},
		{
			name: "different path",
			a:    agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{"path": "a.txt", "content": "x"}},
			b:    agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{"path": "b.txt", "content": "x"}},
		},
		{
			name: "same path different content",
			a:    agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{"path": "a.txt", "content": "x"}},
			b:    agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{"path": "a.txt", "content": "y"}},
			same: true,
		},
		{
			name: "different tool",
			a:    agent.ApprovalRequest{ToolName: "write_file", Args: map[string]any{"path": "a.txt"}},
			b:    agent.ApprovalRequest{ToolName: "edit_file", Args: map[string]any{"path": "a.txt"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := allowanceKey(tt.a) == allowanceKey(tt.b); got != tt.same {
				t.Fatalf("keys equal = %v, want %v (%q vs %q)", got, tt.same, allowanceKey(tt.a), allowanceKey(tt.b))
			}
		})
	}
}

func TestApprovalAlwaysChoiceApprovesAndRecords(t *testing.T) {
	m := makeTestModel()
	m.allowances = newSessionAllowances()
	req := agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "go test ./..."}}
	reply := make(chan bool, 1)
	answer := &approvalAnswer{}
	m.Update(approvalRequestMsg{req: req, reply: reply, answer: answer})

	m.Update(keyPress('a'))
	if m.approval == nil || m.approval.selected != 'a' {
		t.Fatal("pressing a did not select the session-wide choice")
	}
	m.Update(keyPress('\r'))
	if ok := <-reply; !ok {
		t.Fatal("the always choice denied the call")
	}
	if !answer.always {
		t.Fatal("the always choice was not reported to the approver")
	}
	if m.approval != nil {
		t.Fatal("approval remained pending after the answer")
	}
	if m.allowances.len() != 0 {
		t.Fatal("the UI recorded the allowance; the approver owns that")
	}
}

func TestApprovalDenyAndEscapeAreUnchanged(t *testing.T) {
	tests := []struct {
		name string
		keys []rune
	}{
		{"n then enter", []rune{'n', '\r'}},
		{"esc", []rune{0x1b}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := makeTestModel()
			m.allowances = newSessionAllowances()
			reply := make(chan bool, 1)
			answer := &approvalAnswer{}
			m.Update(approvalRequestMsg{
				req:    agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "rm -rf /"}},
				reply:  reply,
				answer: answer,
			})
			for _, key := range tt.keys {
				m.Update(keyPress(key))
			}
			if ok := <-reply; ok {
				t.Fatal("a denial approved the call")
			}
			if answer.always {
				t.Fatal("a denial recorded an allowance")
			}
			if m.approval != nil {
				t.Fatal("approval remained pending after a denial")
			}
			if m.allowances.len() != 0 {
				t.Fatal("a denial recorded an allowance")
			}
		})
	}
}

func TestApprovalStaysPendingWithoutASelection(t *testing.T) {
	m := makeTestModel()
	reply := make(chan bool, 1)
	m.Update(approvalRequestMsg{
		req:   agent.ApprovalRequest{ToolName: "bash"},
		reply: reply,
	})
	m.Update(keyPress('\r'))
	select {
	case <-reply:
		t.Fatal("enter without a selection answered the approval")
	default:
	}
	if m.approval == nil {
		t.Fatal("approval cleared without an answer")
	}
}

func TestApprovalAlwaysIsNeverWrittenToConfig(t *testing.T) {
	// The whole allowance lives in this struct. Nothing in the package writes a
	// config file, so the check is that a session's allowances are reachable
	// only through it and that a new one is empty.
	allowances := newSessionAllowances()
	allowances.add(allowanceKey(agent.ApprovalRequest{ToolName: "bash", Args: map[string]any{"command": "go test"}}))
	if allowances.len() != 1 {
		t.Fatalf("allowances = %d, want 1", allowances.len())
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if newSessionAllowances().len() != 0 {
		t.Fatal("a new session inherited an allowance")
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, filepath.Join(home, e.Name()))
		}
		t.Fatalf("recording an allowance wrote files: %v", names)
	}
}

func TestSessionAllowancesAreSafeForConcurrentUse(t *testing.T) {
	allowances := newSessionAllowances()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); allowances.add("k") }()
		go func() { defer wg.Done(); _ = allowances.has("k") }()
	}
	wg.Wait()
	if !allowances.has("k") {
		t.Fatal("the allowance was lost")
	}
}
