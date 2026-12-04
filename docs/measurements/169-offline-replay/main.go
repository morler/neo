// Command replay measures synthetic requests without invoking a model or tools.
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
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

// reduce models a task-specific local filter: retain all non-noise lines in
// order. Only the fixture grants eligibility. Small/no-benefit results pass.
func reduce(b llm.ContentBlock) llm.ContentBlock {
	if len(b.Content) < 4096 {
		return b
	}
	var kept strings.Builder
	dropped := 0
	for line := range strings.SplitAfterSeq(b.Content, "\n") {
		if line == noise {
			dropped++
			continue
		}
		kept.WriteString(line)
	}
	candidate := kept.String()
	if dropped > 0 {
		candidate += fmt.Sprintf("[filtered %d repeated success lines]\n", dropped)
	}
	if len(candidate) < len(b.Content) {
		b.Content = candidate
	}
	return b
}

func replaceResult(messages []llm.Message) []llm.Message {
	out := slices.Clone(messages)
	out[2].Content = slices.Clone(out[2].Content)
	out[2].Content[0] = reduce(out[2].Content[0])
	return out
}

type recorder struct {
	project bool
	inputs  []llm.Request
}

func (*recorder) Name() string { return "offline" }

func (r *recorder) Complete(_ context.Context, req llm.Request) (*llm.Response, error) {
	if r.project {
		req.Messages = replaceResult(req.Messages)
	}
	r.inputs = append(r.inputs, req)
	return &llm.Response{Content: []llm.ContentBlock{{Type: "text", Text: fixedSummary}}}, nil
}

func chat(messages []llm.Message, toolName string) llm.Request {
	return llm.Request{
		Model: "offline", System: "Synthetic replay instructions", Messages: messages,
		SystemBlocks: []llm.SystemBlock{{Text: "Synthetic replay instructions", Cache: true}},
		Tools:        []llm.ToolSpec{{Name: toolName, InputSchema: map[string]any{"type": "object"}}},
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

func replay(f fixture, arm string) []llm.Request {
	messages := []llm.Message{
		text(llm.RoleUser, constraint),
		{Role: llm.RoleAssistant, Content: f.calls},
		{Role: llm.RoleUser, Content: f.results},
		text(llm.RoleAssistant, "Evidence noted."),
		text(llm.RoleUser, recent),
	}
	source := wire(messages)
	if arm == "local-filter" && f.knownLog {
		messages = replaceResult(messages)
	}
	before := wire(messages)
	first := chat(messages[:3], f.calls[0].Name)
	for _, call := range f.calls[1:] {
		first.Tools = append(first.Tools, llm.ToolSpec{Name: call.Name, InputSchema: map[string]any{"type": "object"}})
	}
	second := first
	second.Messages = messages
	must(same(first.Messages, second.Messages[:3]), "old chat prefix changed")
	r := &recorder{project: arm == "boundary" && f.knownLog}
	summarizer := &compact.Summarizer{Provider: r, Model: "offline", KeepRecent: 2, TriggerTokens: 1,
		BeforeReplace: func(_ context.Context, old []llm.Message) error {
			must(same(old, messages[:3]), "archive input changed")
			return nil
		},
	}
	compacted, err := summarizer.Compact(context.Background(), messages, 100)
	if err != nil {
		panic(err)
	}
	must(len(r.inputs) == 1 && len(r.inputs[0].Messages) == 3, "unexpected summary split")
	must(same(compacted.Messages[1:], messages[3:]), "recent segment changed")
	must(bytes.Contains(wire(compacted.Messages[0]), []byte(constraint)), "constraint missing from fixed summary")
	third := first
	third.Messages = compacted.Messages
	fourth := third
	fourth.Messages = append(slices.Clone(third.Messages), text(llm.RoleAssistant, "Ready."), text(llm.RoleUser, "Continue."))
	must(same(third.Messages, fourth.Messages[:len(third.Messages)]), "new chat prefix changed")
	must(bytes.Equal(before, wire(messages)), "live source mutated")
	must(bytes.Equal(source, wire([]llm.Message{text(llm.RoleUser, constraint), {Role: llm.RoleAssistant, Content: f.calls}, {Role: llm.RoleUser, Content: f.results}, text(llm.RoleAssistant, "Evidence noted."), text(llm.RoleUser, recent)})), "fixture source mutated")
	requests := []llm.Request{first, second, r.inputs[0], third, fourth}
	for _, req := range requests {
		assertPair(req.Messages)
	}
	return requests
}

func check(f fixture, raw, local, candidate []llm.Request) {
	for i := range raw {
		if i != 2 {
			must(same(raw[i], candidate[i]), "projection escaped summary request")
		}
		if i >= 3 {
			must(same(raw[i], local[i]), "post-summary requests diverged")
		}
	}
	expected := raw[2]
	if f.knownLog {
		expected.Messages = replaceResult(expected.Messages)
	}
	must(same(expected, candidate[2]) && same(local[2], candidate[2]), "unexpected change to summary request")
	b := candidate[2].Messages[2].Content[0]
	original := f.results[0]
	restored := b
	restored.Content = original.Content
	must(same(restored, original), "result envelope changed")
	if original.IsError {
		must(strings.Contains(b.Content, diagnostic) && strings.Contains(b.Content, failure), "middle diagnostic or exit lost")
	}
	if f.knownLog {
		must(strings.HasPrefix(b.Content, header), "job identity lost")
		if b.Content != original.Content {
			marker := fmt.Sprintf("[filtered %d repeated success lines]\n", strings.Count(original.Content, noise))
			evidence, found := strings.CutSuffix(b.Content, marker)
			must(found && evidence == strings.ReplaceAll(original.Content, noise, ""), "non-noise evidence or omission count changed")
		}
	}
	if f.name == "short" || f.name == "live-read" {
		must(same(raw, local) && same(raw, candidate), "negative control changed")
	}
	if f.name == "parallel" {
		must(same(candidate[2].Messages[2].Content[1], f.results[1]), "opaque script output changed")
	}
}

func main() {
	w := csv.NewWriter(os.Stdout)
	w.Write([]string{"sample", "arm", "first_chat_bytes", "second_chat_bytes", "summary_bytes", "first_post_summary_bytes", "second_post_summary_bytes", "total_bytes"})
	for _, f := range fixtures() {
		arms := []string{"raw", "local-filter", "boundary"}
		raw, local, candidate := replay(f, arms[0]), replay(f, arms[1]), replay(f, arms[2])
		check(f, raw, local, candidate)
		for i, reqs := range [][]llm.Request{raw, local, candidate} {
			row := []string{f.name, arms[i]}
			total := 0
			for _, req := range reqs {
				n := len(wire(req))
				total += n
				row = append(row, strconv.Itoa(n))
			}
			w.Write(append(row, strconv.Itoa(total)))
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		panic(err)
	}
}
