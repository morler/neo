package tui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"charm.land/glamour/v2"

	"github.com/owainlewis/neo/internal/tools"
)

type fileEditsBlock struct {
	rows []tools.FileEdit
	cwd  string
}

func (b fileEditsBlock) render(width int, _ *glamour.TermRenderer) string {
	var out strings.Builder
	out.WriteString(styLabel.Render("Session file edits (not Git diff)"))
	if len(b.rows) == 0 {
		return out.String() + "\nNo file writes in this session."
	}
	out.WriteString("\nSuccessful write_file/edit_file calls only; line counts sum each write.")
	actor := -1
	for _, row := range b.rows {
		if actor != row.Subagent {
			actor = row.Subagent
			if actor == 0 {
				out.WriteString("\n\nCoordinator")
			} else {
				fmt.Fprintf(&out, "\n\nSubagent #%d", actor)
			}
		}
		path := row.Path
		if rel, err := filepath.Rel(b.cwd, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			path = rel
		}
		fmt.Fprintf(&out, "\n  %s  +%d -%d", strconv.Quote(path), row.Added, row.Deleted)
		if row.Uncounted > 0 {
			fmt.Fprintf(&out, " (line counts unavailable for %d write(s))", row.Uncounted)
		}
		fmt.Fprintf(&out, "\n    first %s · last %s", row.First.Format(time.RFC3339Nano), row.Last.Format(time.RFC3339Nano))
	}
	return wrap(out.String(), width)
}
