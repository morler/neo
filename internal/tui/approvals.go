package tui

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"

	"github.com/owainlewis/neo/internal/agent"
)

// previewLines is how many lines of a pending change the approval card shows.
// The rest is reported as omitted, so a truncated preview never reads like the
// whole change.
const previewLines = 12

// sessionAllowances remembers the calls the user chose to allow for the rest of
// this session. It is process memory and nothing else: no config file, no
// session file, and no allow list that survives a restart. A new program starts
// with an empty set, so the same call is asked about again.
//
// The approval goroutine reads it and the UI loop writes it, so it is guarded.
type sessionAllowances struct {
	mu    sync.Mutex
	allow map[string]bool
}

func newSessionAllowances() *sessionAllowances {
	return &sessionAllowances{allow: map[string]bool{}}
}

func (s *sessionAllowances) has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.allow[key]
}

func (s *sessionAllowances) add(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allow[key] = true
}

func (s *sessionAllowances) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.allow)
}

// allowanceKey identifies the call the user allowed. A tool name alone is too
// broad for bash, where the confirmation is about the command, so the key is
// the tool plus the literal argument that makes the prompt specific: the command
// for bash, the path for the file tools, and the sorted arguments for anything
// else. It is deliberately not a policy: it only repeats the answer the user
// already gave for this exact call.
func allowanceKey(req agent.ApprovalRequest) string {
	switch req.ToolName {
	case "bash":
		return "bash\n" + stringArg(req.Args, "command")
	case "write_file", "edit_file", "read_file":
		return req.ToolName + "\n" + stringArg(req.Args, "path")
	}
	keys := make([]string, 0, len(req.Args))
	for k := range req.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(req.ToolName)
	for _, k := range keys {
		fmt.Fprintf(&b, "\n%s=%v", k, req.Args[k])
	}
	return b.String()
}

// approvalPreview describes what a pending call would change, for a prompt that
// shows more than the tool name. It reads only the request: it never opens a
// file, never runs anything, and is never written to the transcript, a tool
// result, or a saved session.
func approvalPreview(req agent.ApprovalRequest) string {
	switch req.ToolName {
	case "bash":
		if command := stringArg(req.Args, "command"); command != "" {
			return "command:\n" + previewBody(command)
		}
	case "write_file":
		path, content := stringArg(req.Args, "path"), stringArg(req.Args, "content")
		if path == "" && content == "" {
			return ""
		}
		return fmt.Sprintf("path: %s\nwrites %d lines:\n%s", path, countLines(content), previewBody(content))
	case "edit_file":
		path := stringArg(req.Args, "path")
		oldStr, newStr := stringArg(req.Args, "old_string"), stringArg(req.Args, "new_string")
		if path == "" && oldStr == "" && newStr == "" {
			return ""
		}
		return fmt.Sprintf("path: %s\nreplaces %d lines with %d:\n%s\n%s",
			path, countLines(oldStr), countLines(newStr), prefixLines("-", previewBody(oldStr)), prefixLines("+", previewBody(newStr)))
	}
	return ""
}

// previewBody shows the first previewLines lines and says how many were left
// out, so the user knows the preview is partial.
func previewBody(text string) string {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) <= previewLines {
		return text
	}
	return strings.Join(lines[:previewLines], "\n") +
		fmt.Sprintf("\n… %d more lines not shown", len(lines)-previewLines)
}

// prefixLines marks every line of a previewed replacement, so a multi-line
// change reads as one change rather than as surrounding context.
func prefixLines(prefix, text string) string {
	if text == "" {
		return prefix
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

func countLines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
}

// approvalBarView renders the action bar shown in place of the composer while a
// tool call awaits approval. The pending command itself is shown by the
// approval card in the scrollback, so the bar carries only the choices. It uses
// foreground-only styling (no background card) to avoid background bleed across
// the inner styled segments, and pads to the input bar's footprint so the
// layout does not jump.
func (m *model) approvalBarView() string {
	yesStyle, noStyle, alwaysStyle := styTool, styTool, styTool
	switch m.approval.selected {
	case 'y':
		yesStyle = styAccent
	case 'n':
		noStyle = styAccent
	case 'a':
		alwaysStyle = styAccent
	}
	choices := strings.Join([]string{
		yesStyle.Render("y") + styMuted.Render(" yes"),
		noStyle.Render("n") + styMuted.Render(" no"),
		alwaysStyle.Render("a") + styMuted.Render(" always this session"),
		styTool.Render("enter") + styMuted.Render(" confirm"),
		styTool.Render("esc") + styMuted.Render(" deny"),
	}, "    ")
	line := styAccent.Render("approve?") + "  " + choices
	width := max(m.width, 1)
	if width <= 2 {
		return truncate(line, width)
	}
	return lipgloss.NewStyle().Padding(1, 1).Render(truncate(line, width-2))
}
