package tools

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestFileEditCounts(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		added, deleted      int
		ok                  bool
	}{
		{"create", "", "one\ntwo", 2, 0, true},
		{"delete", "one\n\n", "", 0, 2, true},
		{"same", "one\n", "one\n", 0, 0, true},
		{"multiple hunks", "a\nold\nkeep\nremove\nz\n", "a\nnew\nkeep\nz\n", 1, 2, true},
		{"line ending", "last", "last\n", 1, 1, true},
		{"binary", "\x00", "text", 0, 0, false},
		{"oversized", strings.Repeat("x", maxEditBytes+1), "text", 0, 0, false},
		{"comparison limit", strings.Repeat("a\n", 2000), strings.Repeat("b\n", 2000), 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			added, deleted, ok := countLineEdits(tc.before, tc.after)
			if added != tc.added || deleted != tc.deleted || ok != tc.ok {
				t.Fatalf("got +%d -%d (%t), want +%d -%d (%t)", added, deleted, ok, tc.added, tc.deleted, tc.ok)
			}
		})
	}
}

func TestFileEditsCountOnlySuccessfulWritesAndKeepSourcesOnResume(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "text")
	journal := NewFileEdits(nil)
	ctx := WithFileEdits(t.Context(), journal)
	write := WriteFile{}
	edit := EditFile{}
	if _, err := write.Run(ctx, map[string]any{"path": path, "content": "old\nkeep\n"}); err != nil {
		t.Fatal(err)
	}
	first := journal.Snapshot()[0].First
	if _, err := edit.Run(ctx, map[string]any{"path": path, "old_string": "missing", "new_string": "no"}); err == nil {
		t.Fatal("unexpected successful edit")
	}
	if _, err := write.Run(ctx, map[string]any{"path": dir, "content": "no"}); err == nil {
		t.Fatal("unexpected successful overwrite of a directory")
	}
	if rows := journal.Snapshot(); len(rows) != 1 || !rows[0].Last.Equal(first) {
		t.Fatalf("failed tools changed accounting: %+v", rows)
	}
	if _, err := edit.Run(ctx, map[string]any{"path": path, "old_string": "old", "new_string": "new"}); err != nil {
		t.Fatal(err)
	}
	sub := WithSubagentFileEdits(ctx, 1)
	if _, err := edit.Run(sub, map[string]any{"path": path, "old_string": "new\n", "new_string": ""}); err != nil {
		t.Fatal(err)
	}
	rows := journal.Snapshot()
	if len(rows) != 2 || rows[0].Added != 3 || rows[0].Deleted != 1 || rows[0].First != first || rows[0].Last.Before(first) ||
		rows[1].Subagent != 1 || rows[1].Added != 0 || rows[1].Deleted != 1 {
		t.Fatalf("wrong cumulative edits: %+v", rows)
	}
	resumed := NewFileEdits(rows)
	child := WithSubagentFileEdits(WithFileEdits(t.Context(), resumed), 1)
	if _, err := write.Run(child, map[string]any{"path": path, "content": "changed\n"}); err != nil {
		t.Fatal(err)
	}
	if rows := resumed.Snapshot(); len(rows) != 3 || rows[2].Subagent != 2 || rows[2].Added != 1 || rows[2].Deleted != 1 {
		t.Fatalf("new child merged with a previous one: %+v", rows)
	}
	if err := os.WriteFile(path, []byte("\x00old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := write.Run(child, map[string]any{"path": path, "content": "plain text"}); err != nil {
		t.Fatal(err)
	}
	if row := resumed.Snapshot()[2]; row.Uncounted != 1 || row.Added != 1 || row.Deleted != 1 {
		t.Fatalf("uncountable overwrite invented line counts: %+v", row)
	}
}

func TestFileEditsConcurrentWritersAreCountedOnceEach(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.txt")
	journal := NewFileEdits(nil)
	ctx := WithFileEdits(t.Context(), journal)
	var wg sync.WaitGroup
	for i, text := range []string{"first\n", "second\n"} {
		wg.Go(func() {
			child := WithSubagentFileEdits(ctx, i+1)
			if _, err := (WriteFile{}).Run(child, map[string]any{"path": path, "content": text}); err != nil {
				t.Error(err)
			}
		})
	}
	// A read while writes are in flight must be safe and return detached data.
	_ = journal.Snapshot()
	wg.Wait()
	rows := journal.Snapshot()
	if len(rows) != 2 || rows[0].Added != 1 || rows[1].Added != 1 || rows[0].Deleted+rows[1].Deleted != 1 {
		t.Fatalf("concurrent replaces did not observe each other: %+v", rows)
	}
}
