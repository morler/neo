package conformance_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/agent"
	"github.com/owainlewis/neo/internal/compact"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/anthropic"
	"github.com/owainlewis/neo/internal/llm/chatcompletions"
	"github.com/owainlewis/neo/internal/llm/custom"
	"github.com/owainlewis/neo/internal/llm/google"
	"github.com/owainlewis/neo/internal/llm/openai"
	"github.com/owainlewis/neo/internal/llm/openrouter"
	"github.com/owainlewis/neo/internal/tools"
)

const endpoint = "https://provider.invalid/v1"

type adapter struct {
	name                  string
	newClient             func(*testing.T, *http.Client) llm.Provider
	wire                  protocol
	cacheWrite, cacheRead bool
	// Narrow fingerprints for known failures, not a blanket skip.
	masksUnknown, dropsCacheUsage bool
}

func TestProviderConformance(t *testing.T) {
	codexWire := responsesWire
	codexWire.encode = codexResponse
	adapters := []adapter{
		{name: "anthropic", wire: anthropicWire, cacheWrite: true, cacheRead: true, newClient: func(_ *testing.T, h *http.Client) llm.Provider {
			return &anthropic.Client{Endpoint: endpoint, HTTP: h, MaxRetries: 2, BaseDelay: 1}
		}},
		{name: "gemini", wire: googleWire, cacheRead: true, newClient: func(_ *testing.T, h *http.Client) llm.Provider {
			return &google.Client{Endpoint: endpoint, HTTP: h, MaxRetries: 2, BaseDelay: 1}
		}},
		{name: "openai", wire: responsesWire, cacheRead: true, masksUnknown: true, newClient: func(_ *testing.T, h *http.Client) llm.Provider {
			return &openai.Client{Endpoint: endpoint, HTTP: h, MaxRetries: 2, BaseDelay: 1}
		}},
		{name: "codex", wire: codexWire, cacheRead: true, masksUnknown: true, newClient: func(_ *testing.T, h *http.Client) llm.Provider {
			return &openai.CodexClient{Endpoint: endpoint, Source: stubCredentials{}, HTTP: h, MaxRetries: 2, BaseDelay: 1}
		}},
		{name: "chat_completions", wire: chatWire, masksUnknown: true, dropsCacheUsage: true, newClient: func(_ *testing.T, h *http.Client) llm.Provider {
			return &chatcompletions.Client{ProviderName: "chat-completions", Endpoint: endpoint, HTTP: h, MaxRetries: 2, BaseDelay: 1}
		}},
		{name: "openrouter", wire: chatWire, masksUnknown: true, dropsCacheUsage: true, newClient: func(t *testing.T, h *http.Client) llm.Provider {
			t.Setenv("OPENROUTER_API_KEY", "test-placeholder")
			c, err := openrouter.New()
			if err != nil {
				t.Fatal(err)
			}
			c.HTTP, c.BaseDelay = h, 1
			return c
		}},
		{name: "custom", wire: chatWire, masksUnknown: true, dropsCacheUsage: true, newClient: func(t *testing.T, h *http.Client) llm.Provider {
			c, err := custom.New(custom.Spec{Name: "test-custom", Endpoint: endpoint})
			if err != nil {
				t.Fatal(err)
			}
			c.HTTP, c.BaseDelay = h, 1
			return c
		}},
	}
	for _, a := range adapters {
		t.Run(a.name, func(t *testing.T) { runContracts(t, a) })
	}
}

type stubCredentials struct{}

func (stubCredentials) Token(context.Context) (string, string, error) {
	return "test-token", "test-account", nil
}

type recordingTransport struct {
	replies  []string
	requests []object
}

func (r *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	var body object
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return nil, err
	}
	r.requests = append(r.requests, body)
	n := len(r.requests)
	// Extra requests still receive a valid deterministic response so we can
	// assert the exact count without triggering transport retries or any network.
	reply := r.replies[min(n, len(r.replies))-1]
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(reply)), Request: req}, nil
}
func (a adapter) replay(t *testing.T, cases ...wireCase) (llm.Provider, *recordingTransport) {
	r := &recordingTransport{}
	for _, c := range cases {
		r.replies = append(r.replies, a.wire.encode(c))
	}
	return a.newClient(t, &http.Client{Transport: r}), r
}
func (r *recordingTransport) requireCalls(t *testing.T, n int) {
	t.Helper()
	if len(r.requests) != n {
		t.Fatalf("expected %d wire requests without retries; recorded %d", n, len(r.requests))
	}
}

func runContracts(t *testing.T, a adapter) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T, adapter)
	}{
		{"tool_use_round_trip", func(t *testing.T, a adapter) { checkTool(t, a, false) }},
		{"zero_argument_tool_use", func(t *testing.T, a adapter) { checkTool(t, a, true) }},
		{"empty_tool_use_stop", checkEmptyStop},
		{"unknown_stop_reason_no_retry", checkUnknownStop},
		{"usage_includes_compaction_once", checkAggregateUsage},
		{"cache_usage_partition", checkCacheUsage},
		{"image_input", checkImage},
		{"reasoning_effort", checkEffort},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.run(t, a) })
	}
}

type echo struct{ calls []object }

func (*echo) Name() string { return toolName }
func (*echo) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: toolName, InputSchema: object{"type": "object"}}
}
func (e *echo) Run(_ context.Context, input map[string]any) (string, error) {
	e.calls = append(e.calls, input)
	return toolOutput, nil
}

func checkTool(t *testing.T, a adapter, empty bool) {
	p, r := a.replay(t, wireCase{tool: true, emptyArgs: empty}, wireCase{text: "complete"})
	tool := &echo{}
	ag := agent.New(agent.Config{Model: "fixture", Provider: p, Tools: tools.NewRegistry(tool), MaxTurns: 3})
	text, err := ag.Send(t.Context(), "use the echo tool")
	r.requireCalls(t, 2)
	if err != nil || text != "complete" || len(tool.calls) != 1 {
		t.Fatalf("tool execution: answer=%q error=%v calls=%v", text, err, tool.calls)
	}
	args := object{"value": "sample"}
	if empty {
		args = object{}
	}
	if !reflect.DeepEqual(tool.calls[0], args) {
		t.Fatalf("decoded tool arguments = %#v; expected %#v", tool.calls[0], args)
	}
	wire := a.wire
	request := r.requests[1]
	requireField(t, request, wire.replayID, toolID)
	requireField(t, request, wire.replayName, toolName)
	if wire.resultName != "" {
		requireField(t, request, wire.resultName, toolName)
	}
	requireField(t, request, wire.resultID, toolID)
	requireField(t, request, wire.resultText, toolOutput)
	got := readField(request, wire.replayArgs)
	if encoded, ok := got.(string); ok {
		var decoded object
		if err := json.Unmarshal([]byte(encoded), &decoded); err != nil {
			t.Fatalf("replayed arguments not JSON: %q: %v", encoded, err)
		}
		got = decoded
	}
	if !reflect.DeepEqual(got, args) {
		t.Fatalf("wire %s must replay an argument object %#v, got %#v", wire.replayArgs, args, got)
	}
}

func checkEmptyStop(t *testing.T, a adapter) {
	if !a.wire.emptyToolStop {
		t.Skip("wire protocol has no distinct tool stop without a tool item; zero-argument replay is tested separately")
	}
	p, r := a.replay(t, wireCase{text: "partial", emptyToolStop: true})
	ag := agent.New(agent.Config{Provider: p, Model: "fixture", MaxTurns: 3})
	text, err := ag.Send(t.Context(), "begin")
	r.requireCalls(t, 1)
	if !errors.Is(err, agent.ErrMissingToolCall) || text != "partial" {
		t.Fatalf("empty tool stop: answer=%q error=%v; expected ErrMissingToolCall with partial text", text, err)
	}
}

func checkUnknownStop(t *testing.T, a adapter) {
	p, r := a.replay(t, wireCase{text: "partial", unknownStop: true})
	ag := agent.New(agent.Config{Provider: p, Model: "fixture", MaxTurns: 3})
	text, err := ag.Send(t.Context(), "begin")
	r.requireCalls(t, 1)
	// Gemini rejects at translation; Anthropic forwards the reason and the
	// agent must reject it with the typed sentinel while preserving partial text.
	good := errors.Is(err, agent.ErrUnexpectedStopReason) && text == "partial" && strings.Contains(err.Error(), unknownStop)
	if a.name == "gemini" {
		good = err != nil && text == "" && strings.Contains(err.Error(), unknownStop)
	}
	if a.masksUnknown {
		if good {
			t.Fatal("known failure resolved: remove masksUnknown and update the contract table")
		}
		if err == nil && text == "partial" {
			knownFailure(t, "unknown stop normalized to successful end_turn")
			return
		}
	}
	if !good {
		t.Fatalf("unknown stop %s: answer=%q error=%v; expected a failure carrying the reason", unknownStop, text, err)
	}
}

func checkAggregateUsage(t *testing.T, a adapter) {
	summary := llm.Usage{InputTokens: 13, OutputTokens: 5}
	answer := llm.Usage{InputTokens: 23, OutputTokens: 11}
	if a.cacheWrite {
		summary.CacheCreationTokens, answer.CacheCreationTokens = 7, 17
	}
	if a.cacheRead {
		summary.CacheReadTokens, answer.CacheReadTokens = 3, 19
	}
	p, r := a.replay(t, wireCase{text: "compacted facts", usage: summary}, wireCase{text: "final answer", usage: answer})
	var history []llm.Message
	for i := range 8 {
		role := llm.RoleUser
		if i%2 != 0 {
			role = llm.RoleAssistant
		}
		history = append(history, llm.Message{Role: role, Content: []llm.ContentBlock{{Type: "text", Text: strings.Repeat("old", 100)}}})
	}
	ag := agent.New(agent.Config{Provider: p, Model: "fixture", Messages: history, MaxTurns: 3, Compactor: &compact.Summarizer{Provider: p, Model: "fixture", TriggerTokens: 1, KeepRecent: 2}})
	text, err := ag.Send(t.Context(), "continue")
	r.requireCalls(t, 2)
	want := llm.Usage{InputTokens: 36, OutputTokens: 16, CacheCreationTokens: summary.CacheCreationTokens + answer.CacheCreationTokens, CacheReadTokens: summary.CacheReadTokens + answer.CacheReadTokens}
	if err != nil || text != "final answer" || ag.Usage() != want || !strings.Contains(jsonText(r.requests[1]), "compacted facts") {
		t.Fatalf("summary plus final answer exactly once: answer=%q error=%v usage=%+v; expected %+v and summary replay", text, err, ag.Usage(), want)
	}
}

func checkCacheUsage(t *testing.T, a adapter) {
	want := llm.Usage{InputTokens: 13, OutputTokens: 11}
	if a.cacheWrite || a.dropsCacheUsage {
		want.CacheCreationTokens = 7
	}
	if a.cacheRead || a.dropsCacheUsage {
		want.CacheReadTokens = 5
	}
	p, r := a.replay(t, wireCase{text: "cached", usage: want})
	resp, err := p.Complete(t.Context(), request())
	r.requireCalls(t, 1)
	if err != nil || resp == nil {
		t.Fatalf("decode cached response: %v", err)
	}
	if a.dropsCacheUsage {
		if resp.Usage == want {
			t.Fatal("known failure resolved: remove dropsCacheUsage and update the contract table")
		}
		if resp.Usage == (llm.Usage{InputTokens: want.PromptTokens(), OutputTokens: want.OutputTokens}) {
			knownFailure(t, "Chat Completions ignores both cache counters and reports inclusive input")
			return
		}
	}
	if resp.Usage != want {
		t.Fatalf("cache counters must partition total prompt tokens: got %+v, expected %+v", resp.Usage, want)
	}
}

func checkImage(t *testing.T, a adapter) {
	req := request()
	req.Messages[0].Content = []llm.ContentBlock{{Type: "image", Source: &llm.ImageSource{Type: "base64", MediaType: imageMIME, Data: imageData}}}
	body := capture(t, a, req)
	requireField(t, body, a.wire.image, a.wire.imageValue)
	if a.wire.mime != "" {
		requireField(t, body, a.wire.mime, imageMIME)
	}
}

func checkEffort(t *testing.T, a adapter) {
	req := request()
	if a.wire.budgets != [3]int{} {
		for i, name := range [...]string{"low", "medium", "high"} {
			req.Effort = name
			requireField(t, capture(t, a, req), a.wire.effort, float64(a.wire.budgets[i]))
		}
	} else {
		// A backend-specific value must not be mapped to Neo's default.
		req.Effort = "provider-specific"
		requireField(t, capture(t, a, req), a.wire.effort, req.Effort)
	}
	req.Effort = ""
	requireField(t, capture(t, a, req), a.wire.effort, nil)
}

func request() llm.Request {
	return llm.Request{Model: "fixture", Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: "begin"}}}}}
}
func capture(t *testing.T, a adapter, req llm.Request) object {
	t.Helper()
	p, r := a.replay(t, wireCase{text: "ok"})
	if _, err := p.Complete(t.Context(), req); err != nil {
		t.Fatalf("adapter rejected request: %v", err)
	}
	r.requireCalls(t, 1)
	return r.requests[0]
}
func readField(value any, path string) any {
	for _, k := range strings.Split(path, ".") {
		switch v := value.(type) {
		case object:
			value = v[k]
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(v) {
				return nil
			}
			value = v[i]
		default:
			return nil
		}
	}
	return value
}
func requireField(t *testing.T, req object, path string, want any) {
	t.Helper()
	if got := readField(req, path); !reflect.DeepEqual(got, want) {
		t.Fatalf("wire field %s = %#v; expected %#v (request: %s)", path, got, want, jsonText(req))
	}
}
func knownFailure(t *testing.T, reason string) {
	t.Helper()
	if os.Getenv("NEO_CONFORMANCE_STRICT") == "1" {
		t.Fatalf("known contract failure: %s", reason)
	}
	t.Skipf("known contract failure (NEO_CONFORMANCE_STRICT=1 to fail): %s", reason)
}
