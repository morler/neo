package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/agent"
	"github.com/owainlewis/neo/internal/compact"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
	"github.com/owainlewis/neo/internal/profile"
	"github.com/owainlewis/neo/internal/session"
)

// archiveExchange returns one completed tool round. Every archive test builds
// its transcript from these, so a replaced segment always carries a user
// constraint, a tool_use/tool_result pair, and a failed tool result.
func archiveExchange(marker string) []llm.Message {
	return []llm.Message{
		{Role: llm.RoleUser, Content: []llm.ContentBlock{{
			Type: "text", Text: "constraint " + marker + ": do not touch internal/agent " + strings.Repeat("x", 400),
		}}},
		{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: "tool_use", ID: "read_" + marker, Name: "read_file", Input: map[string]any{"path": marker + ".go"}},
			{Type: "tool_use", ID: "test_" + marker, Name: "bash", Input: map[string]any{"command": "go test ./..."}},
		}},
		{Role: llm.RoleUser, Content: []llm.ContentBlock{
			{Type: "tool_result", ToolUseID: "read_" + marker, Content: "package " + marker + "\n"},
			{Type: "tool_result", ToolUseID: "test_" + marker, Content: "FAIL " + marker, IsError: true},
		}},
	}
}

func archiveTranscript(n int) []llm.Message {
	var msgs []llm.Message
	for i := 0; i < n; i++ {
		msgs = append(msgs, archiveExchange(string(rune('a'+i)))...)
	}
	return msgs
}

// archiveSummarizer is the real summarizer with the session's archive hook, the
// way buildChatRuntime assembles it. The trigger is lowered so a short fixture
// transcript compacts.
func archiveSummarizer(prov llm.Provider, hook compact.BeforeReplaceFunc) *compact.Summarizer {
	s := compact.NewSummarizer(prov, "m")
	s.TriggerTokens = 1
	s.KeepRecent = 3
	s.BeforeReplace = hook
	return s
}

func archiveAgent(prov llm.Provider, hook compact.BeforeReplaceFunc, messages []llm.Message) *agent.Agent {
	return agent.New(agent.Config{Model: "m", Provider: prov, Compactor: archiveSummarizer(prov, hook), Messages: messages})
}

func summarizerOf(t *testing.T, ag *agent.Agent) *compact.Summarizer {
	t.Helper()
	s, ok := ag.Compactor().(*compact.Summarizer)
	if !ok {
		t.Fatalf("compactor is %T, want *compact.Summarizer", ag.Compactor())
	}
	return s
}

// readableText is the text of every block in messages, so a test can prove a
// constraint or a tool result is still readable in an archive.
func readableText(messages []llm.Message) string {
	var b strings.Builder
	for _, msg := range messages {
		for _, block := range msg.Content {
			b.WriteString(block.Type + ":" + block.ID + ":" + block.ToolUseID + ":" + block.Text + ":" + block.Content + "\n")
		}
	}
	return b.String()
}

func toolPairs(messages []llm.Message) (uses, results []string) {
	for _, msg := range messages {
		for _, block := range msg.Content {
			switch block.Type {
			case "tool_use":
				uses = append(uses, block.ID)
			case "tool_result":
				results = append(results, block.ToolUseID)
			}
		}
	}
	return uses, results
}

func TestChatCompactionArchivesTheReplacedSegment(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(ctx, session.Metadata{CWD: "/repo", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	prov := &llmtest.FakeProvider{Responses: []llm.Response{
		llmtest.Text("summary of the earlier work"),
		llmtest.Text("answer"),
	}}
	original := archiveTranscript(4)
	ag := archiveAgent(prov, sessionArchiveHook(store, sess.Metadata.ID), original)

	if _, err := ag.Send(ctx, "continue"); err != nil {
		t.Fatalf("Send: %v", err)
	}

	refs, warnings, err := store.ListArchives(ctx, sess.Metadata.ID)
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(warnings) != 0 || len(refs) != 1 {
		t.Fatalf("archives = %#v, warnings = %#v", refs, warnings)
	}
	archived, err := store.LoadArchive(ctx, sess.Metadata.ID, refs[0].ID)
	if err != nil {
		t.Fatalf("LoadArchive: %v", err)
	}
	// The archive holds exactly the segment the compaction replaced: the first
	// three exchanges, user constraint, tool calls, and tool results included.
	if len(archived.Messages) != 9 {
		t.Fatalf("archived %d messages, want the 9 that were replaced", len(archived.Messages))
	}
	uses, results := toolPairs(archived.Messages)
	wantIDs := []string{"read_a", "test_a", "read_b", "test_b", "read_c", "test_c"}
	if !reflect.DeepEqual(uses, wantIDs) || !reflect.DeepEqual(results, wantIDs) {
		t.Fatalf("archived tool ids: uses %v results %v", uses, results)
	}
	text := readableText(archived.Messages)
	for _, want := range []string{"constraint a: do not touch internal/agent", "package a", "FAIL a", "FAIL c"} {
		if !strings.Contains(text, want) {
			t.Fatalf("archive lost %q:\n%s", want, text)
		}
	}
	// The live transcript is the summary plus the retained tail and the turn
	// that followed, and the request that followed carried the compacted
	// transcript.
	live := ag.Transcript()
	if len(live) != 6 || !strings.Contains(live[0].Content[0].Text, "summary of the earlier work") {
		t.Fatalf("live transcript = %#v", live)
	}
	if got := prov.Calls[len(prov.Calls)-1].Messages; len(got) != 5 {
		t.Fatalf("final request carried %d messages, want the compacted transcript", len(got))
	}
}

func TestChatCompactionArchiveSurvivesReload(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(ctx, session.Metadata{CWD: "/repo", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	prov := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("summary"), llmtest.Text("answer")}}
	original := archiveTranscript(4)
	ag := archiveAgent(prov, sessionArchiveHook(store, sess.Metadata.ID), original)
	if _, err := ag.Send(ctx, "continue"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := saveChatSession(ctx, store, sess, ag, nil, "/repo", ""); err != nil {
		t.Fatalf("saveChatSession: %v", err)
	}

	// A fresh store over the same directory: what a later resume sees.
	reopened := session.NewStore(store.Dir())
	reloaded, err := reopened.Load(ctx, sess.Metadata.ID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(reloaded.Messages) != 6 || !strings.Contains(reloaded.Messages[0].Content[0].Text, "summary") {
		t.Fatalf("saved transcript = %#v", reloaded.Messages)
	}
	refs, warnings, err := reopened.ListArchives(ctx, sess.Metadata.ID)
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(warnings) != 0 || len(refs) != 1 {
		t.Fatalf("archives = %#v, warnings = %#v", refs, warnings)
	}
	archived, err := reopened.LoadArchive(ctx, sess.Metadata.ID, refs[0].ID)
	if err != nil {
		t.Fatalf("LoadArchive: %v", err)
	}
	if !reflect.DeepEqual(archived.Messages, original[:9]) {
		t.Fatalf("reloaded archive differs from the replaced segment:\n got %#v\nwant %#v", archived.Messages, original[:9])
	}
}

func TestChatCompactionArchivesEachReplacement(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(ctx, session.Metadata{CWD: "/repo", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	prov := &llmtest.FakeProvider{Responses: []llm.Response{
		llmtest.Text("first summary"),
		llmtest.Text("first answer"),
		llmtest.Text("second summary"),
		llmtest.Text("second answer"),
	}}
	s := archiveSummarizer(prov, sessionArchiveHook(store, sess.Metadata.ID))
	first := archiveTranscript(4)
	ag := agent.New(agent.Config{Model: "m", Provider: prov, Compactor: s, Messages: first})

	if _, err := ag.Send(ctx, "continue"); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	// Grow past the recorded floor with new exchanges so the next turn compacts
	// again, replacing the summary and the older retained turns.
	grown := append(ag.Transcript(), archiveTranscript(6)...)
	second := agent.New(agent.Config{Model: "m", Provider: prov, Compactor: s, Messages: grown})
	if _, err := second.Send(ctx, "continue"); err != nil {
		t.Fatalf("second Send: %v", err)
	}

	refs, warnings, err := store.ListArchives(ctx, sess.Metadata.ID)
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(warnings) != 0 || len(refs) != 2 {
		t.Fatalf("archives = %#v, warnings = %#v", refs, warnings)
	}
	if refs[0].CreatedAt.After(refs[1].CreatedAt) {
		t.Fatalf("archives are not ordered oldest first: %v then %v", refs[0].CreatedAt, refs[1].CreatedAt)
	}
	firstArchive, err := store.LoadArchive(ctx, sess.Metadata.ID, refs[0].ID)
	if err != nil {
		t.Fatalf("LoadArchive first: %v", err)
	}
	if !reflect.DeepEqual(firstArchive.Messages, first[:9]) {
		t.Fatalf("first archive changed after the second compaction:\n got %#v\nwant %#v", firstArchive.Messages, first[:9])
	}
	secondArchive, err := store.LoadArchive(ctx, sess.Metadata.ID, refs[1].ID)
	if err != nil {
		t.Fatalf("LoadArchive second: %v", err)
	}
	// The second replacement starts at the first summary: nothing is lost twice.
	if len(secondArchive.Messages) == 0 || !strings.Contains(secondArchive.Messages[0].Content[0].Text, "first summary") {
		t.Fatalf("second archive does not begin with the first summary: %#v", secondArchive.Messages)
	}
	if !strings.Contains(readableText(secondArchive.Messages), "constraint b") {
		t.Fatal("the second archive lost an earlier user constraint")
	}
}

func TestChatCompactionKeepsTheTranscriptWhenTheSummaryFails(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(ctx, session.Metadata{CWD: "/repo", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	// No scripted response: the summary call fails.
	prov := &llmtest.FakeProvider{}
	original := archiveTranscript(4)
	ag := archiveAgent(prov, sessionArchiveHook(store, sess.Metadata.ID), original)

	if _, err := ag.Send(ctx, "continue"); err == nil {
		t.Fatal("expected the turn to fail when compaction cannot summarize")
	}
	want := append(append([]llm.Message(nil), original...), llm.Message{
		Role:    llm.RoleUser,
		Content: []llm.ContentBlock{{Type: "text", Text: "continue"}},
	})
	if got := ag.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript changed after a failed summary:\n got %#v\nwant %#v", got, want)
	}
	refs, _, err := store.ListArchives(ctx, sess.Metadata.ID)
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(refs) != 0 {
		t.Fatalf("a failed summary archived %d segments, want 0", len(refs))
	}
}

func TestChatCompactionKeepsTheTranscriptWhenTheArchiveFails(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(ctx, session.Metadata{CWD: "/repo", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	// A regular file where the session's archive directory belongs makes every
	// archive write fail without touching the transcript.
	blocked := filepath.Join(store.Dir(), "archive", sess.Metadata.ID)
	if err := os.MkdirAll(filepath.Dir(blocked), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	prov := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("summary")}}
	original := archiveTranscript(4)
	ag := archiveAgent(prov, sessionArchiveHook(store, sess.Metadata.ID), original)
	var events []agent.Event
	ag.SetEventHandler(func(e agent.Event) { events = append(events, e) })

	_, err = ag.Send(ctx, "continue")
	if err == nil {
		t.Fatal("expected the turn to fail when the archive cannot be written")
	}
	if !strings.Contains(err.Error(), "archive") {
		t.Fatalf("error = %v, want it to name the archive failure", err)
	}
	// The user sees it: the loop emits the error as an event as well as
	// returning it.
	visible := false
	for _, e := range events {
		if e.Kind == agent.EventError && e.Err != nil && strings.Contains(e.Err.Error(), "archive") {
			visible = true
		}
	}
	if !visible {
		t.Fatal("the archive failure was not emitted as an error event")
	}
	want := append(append([]llm.Message(nil), original...), llm.Message{
		Role:    llm.RoleUser,
		Content: []llm.ContentBlock{{Type: "text", Text: "continue"}},
	})
	if got := ag.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the old segment was dropped:\n got %#v\nwant %#v", got, want)
	}
	// Only the summary call was made; the compacted transcript was never sent.
	if len(prov.Calls) != 1 {
		t.Fatalf("provider calls = %d, want only the summary call", len(prov.Calls))
	}
}

func TestChatCompactionLeavesAnOrphanArchiveWhenTheSaveFails(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(ctx, session.Metadata{CWD: "/repo", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	prov := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("summary"), llmtest.Text("answer")}}
	original := archiveTranscript(4)
	ag := archiveAgent(prov, sessionArchiveHook(store, sess.Metadata.ID), original)
	// What is on disk before this turn is the previous turn's save: the
	// transcript as it was, before compaction replaced any of it.
	if err := saveChatSession(ctx, store, sess, ag, nil, "/repo", ""); err != nil {
		t.Fatalf("saveChatSession before the turn: %v", err)
	}
	if _, err := ag.Send(ctx, "continue"); err != nil {
		t.Fatalf("Send: %v", err)
	}

	// The session file can no longer be written: a regular file sits where the
	// sessions directory belongs.
	blocked := session.NewStore(filepath.Join(t.TempDir(), "blocked"))
	if err := os.MkdirAll(filepath.Dir(blocked.Dir()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked.Dir(), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveChatSession(ctx, blocked, sess, ag, nil, "/repo", ""); err == nil {
		t.Fatal("expected the session save to fail")
	}

	// The archive written before the save is still there and still verifiable,
	// so no original history is missing.
	refs, warnings, err := store.ListArchives(ctx, sess.Metadata.ID)
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(warnings) != 0 || len(refs) != 1 {
		t.Fatalf("archives = %#v, warnings = %#v", refs, warnings)
	}
	archived, err := store.LoadArchive(ctx, sess.Metadata.ID, refs[0].ID)
	if err != nil {
		t.Fatalf("LoadArchive: %v", err)
	}
	if !reflect.DeepEqual(archived.Messages, original[:9]) {
		t.Fatal("the orphan archive does not hold the replaced segment")
	}
	// The orphan is identifiable: the session file still holds the
	// uncompacted transcript, and the archive holds the segment this turn
	// replaced. Between them no original history is missing.
	saved, err := store.Load(ctx, sess.Metadata.ID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(saved.Messages, original) {
		t.Fatalf("the session on disk changed:\n got %#v\nwant %#v", saved.Messages, original)
	}
}

func TestChatCompactionDoesNotChangeRecentTailOrUsage(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(ctx, session.Metadata{CWD: "/repo", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	summary := llmtest.Text("summary")
	summary.Usage = llm.Usage{InputTokens: 10, OutputTokens: 20, CacheCreationTokens: 30, CacheReadTokens: 40}
	answer := llmtest.Text("answer")
	answer.Usage = llm.Usage{InputTokens: 1, OutputTokens: 2, CacheCreationTokens: 3, CacheReadTokens: 4}
	prov := &llmtest.FakeProvider{Responses: []llm.Response{summary, answer}}
	original := archiveTranscript(4)
	ag := archiveAgent(prov, sessionArchiveHook(store, sess.Metadata.ID), original)

	if _, err := ag.Send(ctx, "continue"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	live := ag.Transcript()
	// The retained tail is the last exchange, unchanged by the archive.
	if !reflect.DeepEqual(live[1:4], original[9:]) {
		t.Fatalf("retained tail changed:\n got %#v\nwant %#v", live[1:4], original[9:])
	}
	want := llm.Usage{InputTokens: 11, OutputTokens: 22, CacheCreationTokens: 33, CacheReadTokens: 44}
	if got := ag.Usage(); got != want {
		t.Fatalf("usage = %+v, want summary plus answer exactly once: %+v", got, want)
	}
}

func TestChatCompactionWithoutASessionStoreIsUnchanged(t *testing.T) {
	ctx := context.Background()
	prov := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("summary"), llmtest.Text("answer")}}
	original := archiveTranscript(4)
	ag := archiveAgent(prov, sessionArchiveHook(nil, "sess_x"), original)

	if _, err := ag.Send(ctx, "continue"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(ag.Transcript()) != 6 {
		t.Fatalf("transcript = %#v", ag.Transcript())
	}
	if summarizerOf(t, ag).BeforeReplace != nil {
		t.Fatal("a headless-style compactor must carry no archive hook")
	}
}

func TestChatRuntimeCarriesTheArchiveHookThroughSwitches(t *testing.T) {
	tempHome(t)
	cfg := keylessConfig()
	store := session.NewStore(t.TempDir())
	sess, err := store.Create(context.Background(), session.Metadata{CWD: t.TempDir(), Model: "qwen3-coder"})
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	var out, errOut bytes.Buffer

	rt, _ := buildChatRuntime(context.Background(), store, cfg, &llmtest.FakeProvider{}, "local", "qwen3-coder",
		sess, profile.Profile{}, cwd, cwd, stdio{out: &out, err: &errOut})
	if rt.runtime.beforeReplace == nil {
		t.Fatal("a saved session must carry the archive hook")
	}
	if err := rt.runtime.switchModel("other-model"); err != nil {
		t.Fatalf("switchModel: %v", err)
	}
	if summarizerOf(t, rt.runtime.ag).BeforeReplace == nil {
		t.Fatal("/model dropped the archive hook")
	}
	if _, err := rt.runtime.switchProvider(context.Background(), "other"); err != nil {
		t.Fatalf("switchProvider: %v", err)
	}
	if summarizerOf(t, rt.runtime.ag).BeforeReplace == nil {
		t.Fatal("/provider dropped the archive hook")
	}

	// A session that is not saved to disk keeps none.
	rt, _ = buildChatRuntime(context.Background(), session.NewStore(t.TempDir()), cfg, &llmtest.FakeProvider{}, "local", "qwen3-coder",
		&session.Session{}, profile.Profile{}, cwd, cwd, stdio{out: &out, err: &errOut})
	if rt.runtime.beforeReplace != nil {
		t.Fatal("a session without an id must carry no archive hook")
	}
}

func TestArchiveIDsAreDistinctAndNotReused(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	hook := sessionArchiveHook(store, "sess_a")
	for i := 0; i < 5; i++ {
		if err := hook(ctx, archiveTranscript(1)); err != nil {
			t.Fatalf("hook: %v", err)
		}
	}
	refs, warnings, err := store.ListArchives(ctx, "sess_a")
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(warnings) != 0 || len(refs) != 5 {
		t.Fatalf("archives = %d, warnings = %#v", len(refs), warnings)
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		if seen[ref.ID] {
			t.Fatalf("archive id %q was reused", ref.ID)
		}
		seen[ref.ID] = true
		if !strings.HasPrefix(ref.ID, "compact_") {
			t.Fatalf("archive id %q does not name a compaction", ref.ID)
		}
	}
}

func TestSessionArchiveHookReportsAWriteFailure(t *testing.T) {
	ctx := context.Background()
	store := session.NewStore(t.TempDir())
	blocked := filepath.Join(store.Dir(), "archive", "sess_a")
	if err := os.MkdirAll(filepath.Dir(blocked), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sessionArchiveHook(store, "sess_a")(ctx, archiveTranscript(1)); err == nil {
		t.Fatal("expected the hook to report the write failure")
	}
}
