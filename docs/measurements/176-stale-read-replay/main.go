// Command stale-read-replay measures synthetic requests without invoking a
// model or tools. It tests only reads whose content a later write provably
// replaced; no production code is exercised or changed.
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/owainlewis/neo/internal/compact"
	"github.com/owainlewis/neo/internal/llm"
)

const fixedSummary = "Synthetic control: " + constraint

func must(ok bool, why string) {
	if !ok {
		panic(why)
	}
}

func wire(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
func same(a, b any) bool { return bytes.Equal(wire(a), wire(b)) }

func text(role llm.Role, s string) llm.Message {
	return llm.Message{Role: role, Content: []llm.ContentBlock{{Type: "text", Text: s}}}
}

type recorder struct {
	project bool
	inputs  []llm.Request
}

func (*recorder) Name() string { return "offline" }
func (r *recorder) Complete(_ context.Context, req llm.Request) (*llm.Response, error) {
	if r.project {
		req.Messages = projectSummary(req.Messages)
	}
	r.inputs = append(r.inputs, req)
	return &llm.Response{Content: []llm.ContentBlock{{Type: "text", Text: fixedSummary}}}, nil
}

func chat(messages []llm.Message) llm.Request {
	return llm.Request{
		Model: "offline", System: "Synthetic replay instructions", Messages: messages,
		SystemBlocks: []llm.SystemBlock{{Text: "Synthetic replay instructions", Cache: true}},
		Tools:        []llm.ToolSpec{{Name: "read_file", InputSchema: map[string]any{"type": "object"}}},
	}
}

func assertPair(messages []llm.Message) {
	pending := map[string]bool{}
	for _, m := range messages {
		if len(pending) > 0 {
			must(m.Role == llm.RoleUser, "not a user result turn")
		}
		for _, b := range m.Content {
			switch b.Type {
			case "tool_use":
				must(m.Role == llm.RoleAssistant && b.ID != "" && !pending[b.ID], "invalid tool call")
				pending[b.ID] = true
			case "tool_result":
				must(m.Role == llm.RoleUser && pending[b.ToolUseID] && utf8.ValidString(b.Content), "orphan or invalid result")
				delete(pending, b.ToolUseID)
			}
		}
		must(m.Role == llm.RoleAssistant || len(pending) == 0, "incomplete parallel results")
	}
	must(len(pending) == 0, "missing result")
}

// source builds one transcript: a user constraint, one parallel tool batch
// containing all reads, writes, and optional opaque output, then a short
// recent segment. Supersession evidence comes from the fixture, never from
// a tool name or text pattern.
func source(f fixture) ([]llm.Message, []llm.ContentBlock) {
	calls := make([]llm.ContentBlock, 0, len(f.reads)+len(f.writes)+1)
	results := make([]llm.ContentBlock, 0, cap(calls))
	add := func(name, id, out string) {
		call, result := tool(name, id, out)
		calls = append(calls, call)
		results = append(results, result)
	}
	for _, read := range f.reads {
		add("read_file", read.id, read.content)
	}
	for _, w := range f.writes {
		add("edit_file", "write-"+w.supersedes, w.newContent)
	}
	if f.opaque != "" {
		add("script", "opaque", f.opaque)
	}
	msgs := []llm.Message{
		text(llm.RoleUser, constraint),
		{Role: llm.RoleAssistant, Content: calls},
		{Role: llm.RoleUser, Content: results},
		text(llm.RoleAssistant, "Evidence noted."),
		text(llm.RoleUser, recent),
	}
	return msgs, results
}

var projectIDs map[string]bool

// projectSummary removes only reads with explicit supersession evidence. The
// marker records the count; full bytes stay in the archive hook input.
func projectSummary(messages []llm.Message) []llm.Message {
	out := slices.Clone(messages)
	if len(out) < 3 {
		return out
	}
	out[2].Content = slices.Clone(out[2].Content)
	removed := 0
	kept := make([]llm.ContentBlock, 0, len(out[2].Content))
	for _, b := range out[2].Content {
		if b.Type == "tool_result" && projectIDs[b.ToolUseID] {
			removed++
			continue
		}
		kept = append(kept, b)
	}
	if removed == 0 {
		return out
	}
	// Remove the matching tool_use blocks too, so the summary request keeps
	// the tool_call/tool_result pairing invariant. The archive hook still
	// receives the original messages with every call and result intact.
	out[1].Content = slices.DeleteFunc(slices.Clone(out[1].Content), func(b llm.ContentBlock) bool {
		return b.Type == "tool_use" && projectIDs[b.ID]
	})
	marker := llm.ContentBlock{Type: "text",
		Text: fmt.Sprintf("[%d stale read result(s) omitted from the summary request; full bytes remain in the pre-replacement archive]\n", removed)}
	out[2].Content = append(kept, marker)
	return out
}

func replay(f fixture, arm string) []llm.Request {
	msgs, _ := source(f)
	projectIDs = map[string]bool{}
	if arm == "boundary" {
		for _, read := range f.reads {
			if qualifies(f, read) {
				projectIDs[read.id] = true
			}
		}
	}
	sourceWire := wire(msgs)
	first := chat(msgs[:3])
	second := first
	second.Messages = msgs
	must(same(first.Messages, second.Messages[:3]), "old chat prefix changed")

	r := &recorder{project: arm == "boundary"}
	summarizer := &compact.Summarizer{Provider: r, Model: "offline", KeepRecent: 2, TriggerTokens: 1,
		BeforeReplace: func(_ context.Context, old []llm.Message) error {
			must(same(old, msgs[:3]), "archive input changed: original bytes must be kept")
			return nil
		},
	}
	compacted, err := summarizer.Compact(context.Background(), msgs, 100)
	if err != nil {
		panic(err)
	}
	must(len(r.inputs) == 1 && len(r.inputs[0].Messages) == 3, "unexpected summary split")
	must(same(compacted.Messages[1:], msgs[3:]), "recent segment changed")
	must(bytes.Contains(wire(compacted.Messages[0]), []byte(constraint)), "constraint missing")
	third := first
	third.Messages = compacted.Messages
	fourth := third
	fourth.Messages = append(slices.Clone(third.Messages), text(llm.RoleAssistant, "Ready."), text(llm.RoleUser, "Continue."))
	must(same(third.Messages, fourth.Messages[:len(third.Messages)]), "new chat prefix changed")
	must(bytes.Equal(sourceWire, wire(msgs)), "source mutated")

	requests := []llm.Request{first, second, r.inputs[0], third, fourth}
	for _, req := range requests {
		assertPair(req.Messages)
	}
	return requests
}

func check(f fixture, raw, candidate []llm.Request) {
	for i := range raw {
		if i == 2 {
			continue
		}
		must(same(raw[i], candidate[i]), "projection escaped summary request")
	}
	must(same(raw[1].Messages[1], candidate[1].Messages[1]), "tool calls changed")
	must(same(raw[1].Messages[2], candidate[1].Messages[2]), "live source result changed")
	must(same(raw[3].Messages, candidate[3].Messages), "post-summary prefix changed")
	rawResults := raw[2].Messages[2].Content
	candResults := candidate[2].Messages[2].Content
	for _, b := range rawResults {
		if b.Type != "tool_result" {
			continue
		}
		eligible := false
		for _, read := range f.reads {
			if b.ToolUseID == read.id && qualifies(f, read) {
				eligible = true
			}
		}
		if eligible {
			continue
		}
		found := false
		for _, c := range candResults {
			if same(b, c) {
				found = true
				break
			}
		}
		must(found, "non-eligible result changed: "+b.ToolUseID)
	}
}

// runReplay renders the CSV into a byte slice for the regression test.
func runReplay() []byte {
	var buf bytes.Buffer
	writeReplay(&buf)
	return buf.Bytes()
}

func writeReplay(out io.Writer) {
	w := csv.NewWriter(out)
	writeRows(w)
	w.Flush()
	if err := w.Error(); err != nil {
		panic(err)
	}
}

func writeRows(w *csv.Writer) {
	w.Write([]string{"sample", "arm", "eligible_bytes", "first_chat_bytes", "second_chat_bytes", "summary_bytes", "first_post_summary_bytes", "second_post_summary_bytes", "total_bytes"})
	for _, f := range fixtures() {
		raw := replay(f, "raw")
		candidate := replay(f, "boundary")
		check(f, raw, candidate)
		for i, reqs := range [][]llm.Request{raw, candidate} {
			arms := []string{"raw", "boundary"}
			row := []string{f.name, arms[i], strconv.Itoa(eligibleBytes(f))}
			total := 0
			for _, req := range reqs {
				n := len(wire(req))
				total += n
				row = append(row, strconv.Itoa(n))
			}
			w.Write(append(row, strconv.Itoa(total)))
		}
	}
}

func main() { writeReplay(os.Stdout) }
