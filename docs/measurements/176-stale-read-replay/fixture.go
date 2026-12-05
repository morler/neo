package main

import (
	"fmt"
	"strings"

	"github.com/owainlewis/neo/internal/llm"
)

// A stale read is eligible only when the fixture supplies explicit evidence:
// the exact bytes later written by edit_file or read_file, verified against the
// original tool result. Nothing here infers provenance from a tool name, a text
// pattern, or a script source in a real transcript.
const (
	constraint = "Keep the billing evidence; never infer a success from missing lines."
	recent     = "Continue using the exact values already read; do not rerun the job."
	path       = "docs/billing.md"
)

type fixture struct {
	name string
	// reads and writes alternate in transcript order. reads hold the content a
	// read_file result observed; writes hold the exact text that superseded it
	// or the later read of the same range. The last read with no later write is
	// current and must stay intact.
	reads  []readRecord
	writes []writeRecord
	// opaque content has no provenance and must never be reduced.
	opaque string
}

type readRecord struct {
	id      string
	content string
}

type writeRecord struct {
	// supersedes names the read id whose content is provably replaced.
	supersedes string
	newContent string
}

func tool(name, id, out string) (llm.ContentBlock, llm.ContentBlock) {
	return llm.ContentBlock{Type: "tool_use", ID: id, Name: name},
		llm.ContentBlock{Type: "tool_result", ToolUseID: id, Content: out}
}

const line = "账单-47=%d total=%d\n"

func ledger(start, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, line, start+i, (start+i)*2)
	}
	return b.String()
}

func fixtures() []fixture {
	old := ledger(1, 3000)
	edited := ledger(1, 2999) + "账单-47=999 total=1998\n"
	reread := ledger(1, 2800) + "账单-2801=2801 total=5602\n"
	current := ledger(5000, 3000)
	// A run of alternating edits: each old read is replaced, then a newer read
	// is itself replaced. Only the final read is current. This models the
	// cumulative case without claiming it occurs in real sessions.
	chain := []readRecord{
		{id: "r1", content: ledger(1, 1200)},
		{id: "r2", content: ledger(2000, 1200)},
		{id: "r3", content: ledger(4000, 1200)},
		{id: "r4", content: current},
	}
	chainWrites := []writeRecord{
		{supersedes: "r1", newContent: ledger(1000, 1200)},
		{supersedes: "r2", newContent: ledger(3000, 1200)},
		{supersedes: "r3", newContent: ledger(4500, 1200)},
	}
	return []fixture{
		{
			name:   "edited-read",
			reads:  []readRecord{{id: "read-1", content: old}},
			writes: []writeRecord{{supersedes: "read-1", newContent: edited}},
		},
		{
			name:   "superseded-by-reread",
			reads:  []readRecord{{id: "read-2", content: old}},
			writes: []writeRecord{{supersedes: "read-2", newContent: reread}},
		},
		{
			name:  "current-read",
			reads: []readRecord{{id: "read-3", content: current}},
		},
		{
			name:   "unknown-script-output",
			reads:  []readRecord{{id: "script-1", content: old}},
			opaque: "unclassified script output: " + old,
		},
		{
			name:   "long-chain-current",
			reads:  chain,
			writes: chainWrites,
		},
	}
}

// qualifies reports whether a read has provable removal evidence: the fixture
// names it in a write whose new bytes differ from the read's observed bytes.
func qualifies(f fixture, read readRecord) bool {
	for _, w := range f.writes {
		if w.supersedes == read.id && w.newContent != read.content {
			return true
		}
	}
	return false
}

// eligibleBytes counts the bytes a candidate may remove from the summary
// request. Only exact read results are eligible; the write's replacement text,
// the constraint, the recent segment, and opaque output are never eligible.
func eligibleBytes(f fixture) int {
	total := 0
	for _, read := range f.reads {
		if qualifies(f, read) {
			total += len(read.content)
		}
	}
	return total
}
