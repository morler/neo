package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/owainlewis/neo/internal/tools"
)

func TestSessionDiffShowsOnlyRecordedWritesBySource(t *testing.T) {
	m := makeTestModel()
	m.files.root = t.TempDir()
	path := filepath.Join(m.files.root, "shared.txt")
	first := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	last := first.Add(time.Minute)
	m.fileEdits = tools.NewFileEdits([]tools.FileEdit{
		{Path: path, Subagent: 3, Added: 2, Deleted: 0, First: last, Last: last},
		{Path: path, Added: 4, Deleted: 1, Uncounted: 1, First: first, Last: last},
	})
	if cmd := m.handleSlashCommand("/diff"); cmd != nil {
		t.Fatal("/diff should not dispatch commands or ask a provider")
	}
	block, ok := m.blocks[len(m.blocks)-1].(fileEditsBlock)
	if !ok {
		t.Fatalf("/diff appended %T", m.blocks[len(m.blocks)-1])
	}
	got := plain(block.render(0, nil))
	for _, want := range []string{
		"Session file edits (not Git diff)", "Successful write_file/edit_file calls only",
		"Coordinator\n  \"shared.txt\"  +4 -1", "Subagent #3\n  \"shared.txt\"  +2 -0",
		"first 2026-11-29T12:00:00Z · last 2026-11-29T12:01:00Z", "line counts unavailable for 1 write",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("/diff output missing %q: %q", want, got)
		}
	}
	m.handleSlashCommand("/clear")
	m.handleSlashCommand("/diff")
	if got := renderBlocks(m); !strings.Contains(got, "No file writes in this session.") || strings.Contains(got, "shared.txt") {
		t.Fatalf("/diff after reset = %q", got)
	}
}

func TestSessionDiffWithoutJournalAndWithArgs(t *testing.T) {
	m := makeTestModel()
	m.handleSlashCommand("/diff")
	if got := renderBlocks(m); !strings.Contains(got, "No file writes in this session.") {
		t.Fatalf("empty /diff = %q", got)
	}
	m.handleSlashCommand("/diff --staged")
	if got := renderBlocks(m); !strings.Contains(got, "/diff takes no arguments") {
		t.Fatalf("argument error missing: %q", got)
	}
}
