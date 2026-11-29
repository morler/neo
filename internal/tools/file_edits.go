package tools

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// FileEdit summarizes successful writes to one path by one session actor.
// It does not retain file contents. Subagent zero is the coordinator.
type FileEdit struct {
	Path      string    `json:"path"`
	Subagent  int       `json:"subagent,omitempty"`
	Added     int       `json:"added"`
	Deleted   int       `json:"deleted"`
	Uncounted int       `json:"uncounted,omitempty"`
	First     time.Time `json:"first"`
	Last      time.Time `json:"last"`
}

// FileEdits belongs to one interactive session. writeMu serializes observed
// writes so actors cannot count each other's writes as their own. Snapshots
// and resets only take mu and never wait for file I/O.
type FileEdits struct {
	writeMu sync.Mutex
	mu      sync.Mutex
	rows    map[editKey]FileEdit
	// Supervisor node IDs restart on resume; offset keeps their groups distinct.
	subagentOffset int
}

type editKey struct {
	path     string
	subagent int
}

func NewFileEdits(saved []FileEdit) *FileEdits {
	j := &FileEdits{rows: make(map[editKey]FileEdit)}
	for _, row := range saved {
		j.rows[editKey{row.Path, row.Subagent}] = row
		j.subagentOffset = max(j.subagentOffset, row.Subagent)
	}
	return j
}

func (j *FileEdits) Snapshot() []FileEdit {
	j.mu.Lock()
	defer j.mu.Unlock()
	var rows []FileEdit
	for _, row := range j.rows {
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b FileEdit) int {
		if a.Subagent != b.Subagent {
			if a.Subagent < b.Subagent {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return rows
}

func (j *FileEdits) Clear() {
	j.mu.Lock()
	defer j.mu.Unlock()
	clear(j.rows)
}

type fileEditsKey struct{}
type editActor struct {
	journal  *FileEdits
	subagent int
}

// WithFileEdits observes writes through the shared file tools, including script
// sub-calls, without changing the registry or headless execution.
func WithFileEdits(ctx context.Context, journal *FileEdits) context.Context {
	return context.WithValue(ctx, fileEditsKey{}, editActor{journal: journal})
}

func WithSubagentFileEdits(ctx context.Context, node int) context.Context {
	actor := fileEditActor(ctx)
	if actor.journal == nil {
		return ctx
	}
	actor.subagent = actor.journal.subagentOffset + node
	return context.WithValue(ctx, fileEditsKey{}, actor)
}

func fileEditActor(ctx context.Context) editActor {
	actor, _ := ctx.Value(fileEditsKey{}).(editActor)
	return actor
}

func (a editActor) lock() func() {
	if a.journal == nil {
		return func() {}
	}
	a.journal.writeMu.Lock()
	return a.journal.writeMu.Unlock
}

func (a editActor) record(path, before, after string, readable bool, at time.Time) {
	if a.journal == nil {
		return
	}
	path = stateKey(path)
	// Resolve directory aliases, not the final component: an atomic rename
	// replaces a final symlink itself, not the symlink's target.
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(dir, filepath.Base(path))
	}
	added, deleted, ok := 0, 0, false
	if readable {
		added, deleted, ok = countLineEdits(before, after)
	}
	a.journal.mu.Lock()
	defer a.journal.mu.Unlock()
	key := editKey{path, a.subagent}
	row, exists := a.journal.rows[key]
	if !exists {
		row = FileEdit{Path: path, Subagent: a.subagent, First: at}
	}
	row.Last = at
	if ok {
		row.Added += added
		row.Deleted += deleted
	} else {
		row.Uncounted++
	}
	a.journal.rows[key] = row
}

const maxEditBytes = 1 << 20
const maxEditComparisons = 1 << 20

// beforeOverwrite is best-effort and must never prevent a write. In particular,
// do not open FIFOs or devices just to measure a successful replacement.
func (a editActor) beforeOverwrite(path string) (string, bool) {
	if a.journal == nil {
		return "", false
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", true
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxEditBytes {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxEditBytes+1))
	return string(b), err == nil && len(b) <= maxEditBytes
}

func countLineEdits(before, after string) (added, deleted int, ok bool) {
	if len(before) > maxEditBytes || len(after) > maxEditBytes || !isEditText(before) || !isEditText(after) {
		return 0, 0, false
	}
	if before == after {
		return 0, 0, true
	}
	a, b := editLines(before), editLines(after)
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	if len(a) == 0 || len(b) == 0 {
		return len(b), len(a), true
	}
	if len(a) > maxEditComparisons/len(b) {
		return 0, 0, false
	}
	// A longest common subsequence counts unchanged lines without building a
	// patch. Common ends are already removed; the DP uses just one row.
	// Intern lines once so the bounded loop compares integers, even for
	// long lines with nearly identical contents.
	ids := make(map[string]int, len(a)+len(b))
	encode := func(lines []string) []int {
		result := make([]int, len(lines))
		for i, line := range lines {
			id, ok := ids[line]
			if !ok {
				id = len(ids)
				ids[line] = id
			}
			result[i] = id
		}
		return result
	}
	left, right := encode(a), encode(b)
	dp := make([]int, len(right)+1)
	for _, line := range left {
		previous := 0
		for i, other := range right {
			above := dp[i+1]
			if line == other {
				dp[i+1] = previous + 1
			} else {
				dp[i+1] = max(above, dp[i])
			}
			previous = above
		}
	}
	return len(b) - dp[len(b)], len(a) - dp[len(b)], true
}

func isEditText(s string) bool {
	return utf8.ValidString(s) && strings.IndexByte(s, 0) < 0
}

func editLines(s string) []string {
	var lines []string
	for line := range strings.SplitAfterSeq(s, "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
