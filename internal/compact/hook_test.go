package compact

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
)

// exchange returns a completed tool round: a user turn, the assistant's two
// tool calls, and both results. A segment built from these can be split at any
// exchange boundary without orphaning a tool_result.
func exchange(marker string) []llm.Message {
	return []llm.Message{
		userText("do " + marker + " " + strings.Repeat("x", 400)),
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: "tool_use", ID: "a_" + marker, Name: "read_file", Input: map[string]any{"path": marker + ".go"}},
			{Type: "tool_use", ID: "b_" + marker, Name: "bash", Input: map[string]any{"command": "go test"}},
		}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{
			{Type: "tool_result", ToolUseID: "a_" + marker, Content: "package " + marker + "\n"},
			{Type: "tool_result", ToolUseID: "b_" + marker, Content: "ok", IsError: true},
		}},
	}
}

func transcript(n int) []llm.Message {
	var msgs []llm.Message
	for i := 0; i < n; i++ {
		msgs = append(msgs, exchange(string(rune('a'+i)))...)
	}
	return msgs
}

func hookSummarizer(prov llm.Provider, hook BeforeReplaceFunc) *Summarizer {
	return &Summarizer{Provider: prov, Model: "m", TriggerTokens: 1, KeepRecent: 3, BeforeReplace: hook}
}

func TestSummarizer_HookReceivesTheReplacedSegment(t *testing.T) {
	prov := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("the summary")}}
	msgs := transcript(4) // 12 messages; split at 9 leaves the last exchange as the tail
	var got []llm.Message
	s := hookSummarizer(prov, func(_ context.Context, replaced []llm.Message) error {
		got = replaced
		return nil
	})

	result, err := s.Compact(context.Background(), msgs, 0)
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if len(prov.Calls) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(prov.Calls))
	}
	if !reflect.DeepEqual(got, msgs[:9]) {
		t.Fatalf("hook received %#v, want the nine messages the compaction replaced", got)
	}
	if len(result.Messages) != 4 || !strings.Contains(result.Messages[0].Content[0].Text, "the summary") {
		t.Fatalf("compacted transcript = %#v", result.Messages)
	}
}

func TestSummarizer_HookRunsAfterTheSummaryAndTheSplit(t *testing.T) {
	prov := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("the summary")}}
	calls := 0
	s := hookSummarizer(prov, func(_ context.Context, replaced []llm.Message) error {
		calls++
		if len(prov.Calls) != 1 {
			t.Errorf("hook ran with %d provider calls, want the summary already made", len(prov.Calls))
		}
		if strings.TrimSpace(prov.Responses[0].Content[0].Text) == "" {
			t.Error("hook ran for an unusable summary")
		}
		// The split must be safe: the replaced segment ends on a completed tool
		// exchange, so nothing retained loses its tool_use.
		if len(replaced) == 0 || replaced[len(replaced)-1].Role != llm.RoleUser {
			t.Errorf("replaced segment does not end on a boundary: %#v", replaced)
		}
		return nil
	})

	if _, err := s.Compact(context.Background(), transcript(4), 0); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if calls != 1 {
		t.Fatalf("hook calls = %d, want 1", calls)
	}
}

func TestSummarizer_HookIsNotCalledWhenNothingIsReplaced(t *testing.T) {
	prov := &llmtest.FakeProvider{}
	calls := 0
	s := hookSummarizer(prov, func(context.Context, []llm.Message) error { calls++; return nil })

	// Below the trigger.
	s.TriggerTokens = 1_000_000
	if _, err := s.Compact(context.Background(), transcript(4), 0); err != nil {
		t.Fatalf("Compact below trigger: %v", err)
	}
	// No safe split point: one exchange, keep everything.
	s.TriggerTokens = 1
	s.KeepRecent = 12
	if _, err := s.Compact(context.Background(), transcript(1), 0); err != nil {
		t.Fatalf("Compact with no split: %v", err)
	}
	if calls != 0 {
		t.Fatalf("hook calls = %d, want 0 when nothing is replaced", calls)
	}
}

func TestSummarizer_HookIsNotCalledWhenTheSummaryFails(t *testing.T) {
	// No scripted response: the summary call errors.
	prov := &llmtest.FakeProvider{}
	calls := 0
	s := hookSummarizer(prov, func(context.Context, []llm.Message) error { calls++; return nil })

	if _, err := s.Compact(context.Background(), transcript(4), 0); err == nil {
		t.Fatal("expected the summary failure to propagate")
	}
	if calls != 0 {
		t.Fatalf("hook calls = %d, want 0 when the summary fails", calls)
	}
}

func TestSummarizer_HookFailureKeepsTheTranscript(t *testing.T) {
	summaryResponse := llmtest.Text("the summary")
	summaryResponse.Usage = llm.Usage{InputTokens: 7, OutputTokens: 3}
	prov := &llmtest.FakeProvider{Responses: []llm.Response{summaryResponse}}
	wantErr := errors.New("archive unavailable")
	s := hookSummarizer(prov, func(context.Context, []llm.Message) error { return wantErr })
	msgs := transcript(4)

	result, err := s.Compact(context.Background(), msgs, 0)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Compact error = %v, want the hook error", err)
	}
	if result.Messages != nil {
		t.Fatalf("failed compaction returned a transcript: %#v", result.Messages)
	}
	// The summary call still cost tokens, so its usage is still reported.
	if result.Usage != summaryResponse.Usage {
		t.Fatalf("usage = %+v, want the summary usage %+v", result.Usage, summaryResponse.Usage)
	}
	if s.LastCompactedTokens != 0 {
		t.Fatalf("LastCompactedTokens = %d, want 0 so the next turn can try again", s.LastCompactedTokens)
	}
}

func TestSummarizer_HookFailureDoesNotBlockTheNextAttempt(t *testing.T) {
	prov := &llmtest.FakeProvider{Responses: []llm.Response{
		llmtest.Text("first summary"),
		llmtest.Text("second summary"),
	}}
	fail := true
	s := hookSummarizer(prov, func(context.Context, []llm.Message) error {
		if fail {
			return errors.New("archive unavailable")
		}
		return nil
	})
	msgs := transcript(4)

	if _, err := s.Compact(context.Background(), msgs, 0); err == nil {
		t.Fatal("expected the first attempt to fail")
	}
	fail = false
	result, err := s.Compact(context.Background(), msgs, 0)
	if err != nil {
		t.Fatalf("second attempt: %v", err)
	}
	if len(prov.Calls) != 2 {
		t.Fatalf("provider calls = %d, want 2", len(prov.Calls))
	}
	if len(result.Messages) != 4 {
		t.Fatalf("second attempt did not compact: %d messages", len(result.Messages))
	}
}

func TestSummarizer_WithoutHookBehavesAsBefore(t *testing.T) {
	prov := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("the summary")}}
	s := &Summarizer{Provider: prov, Model: "m", TriggerTokens: 1, KeepRecent: 3}

	result, err := s.Compact(context.Background(), transcript(4), 0)
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if len(result.Messages) != 4 || !strings.Contains(result.Messages[0].Content[0].Text, "the summary") {
		t.Fatalf("compacted transcript = %#v", result.Messages)
	}
	if s.LastCompactedTokens <= 0 {
		t.Fatal("a successful compaction must record the triggering size")
	}
}
