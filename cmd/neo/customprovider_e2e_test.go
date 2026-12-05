package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/owainlewis/neo/internal/config"
	"github.com/owainlewis/neo/internal/llm"
)

// customBackend is a fake OpenAI-compatible endpoint. It records every request
// so a test can distinguish a request-shape problem from an auth or parsing
// problem, instead of only observing a generic failure.
type customBackend struct {
	mu       sync.Mutex
	requests []recordedRequest
	// cataloguePaths records GET catalogue fetches, with the Authorization
	// header each carried. They are kept out of requests because respond(n) is
	// indexed by chat request only.
	cataloguePaths  []string
	catalogueAuthBy map[string]string
	// respond produces the response body for the nth request (0-based).
	respond func(n int) (status int, body string)
	// respondTo, when set, supersedes respond and also receives the recorded
	// request, so a test can vary the answer by request shape. Compaction is the
	// clearest case: its summary call is the only one without tool definitions.
	respondTo func(n int, req recordedRequest) (status int, body string)
}

type recordedRequest struct {
	Path          string
	Authorization string
	// Headers holds the full request header set, so a test can assert the
	// configured extra headers reached the wire.
	Headers  http.Header
	Model    string
	Messages []struct {
		Role       string            `json:"role"`
		Content    any               `json:"content"`
		ToolCallID string            `json:"tool_call_id"`
		ToolCalls  []json.RawMessage `json:"tool_calls"`
	} `json:"messages"`
	HasTools bool `json:"-"`
	Raw      map[string]any
}

// customProviderHeaders is empty by default; a test that needs extra request
// headers sets it before calling customProviderWorkspace.
var customProviderHeaders string

func (b *customBackend) start(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var recorded recordedRequest
		recorded.Path = r.URL.Path
		recorded.Authorization = r.Header.Get("Authorization")
		recorded.Headers = r.Header.Clone()
		// A catalogue fetch is a GET with no body; chat calls always send one.
		if err := json.NewDecoder(r.Body).Decode(&recorded.Raw); err != nil && r.Method != http.MethodGet {
			t.Errorf("decode request body: %v", err)
		}
		if model, ok := recorded.Raw["model"].(string); ok {
			recorded.Model = model
		}
		if _, ok := recorded.Raw["tools"]; ok {
			recorded.HasTools = true
		}
		if raw, ok := recorded.Raw["messages"].([]any); ok {
			for _, m := range raw {
				if msg, ok := m.(map[string]any); ok {
					entry := struct {
						Role       string            `json:"role"`
						Content    any               `json:"content"`
						ToolCallID string            `json:"tool_call_id"`
						ToolCalls  []json.RawMessage `json:"tool_calls"`
					}{}
					entry.Role, _ = msg["role"].(string)
					entry.Content = msg["content"]
					entry.ToolCallID, _ = msg["tool_call_id"].(string)
					recorded.Messages = append(recorded.Messages, entry)
				}
			}
		}

		// A catalogue fetch is not a chat request: it has no body and the agent
		// never sees it. Recording it in the same slice would shift every
		// respond(n) index, so #109's discovery GET is kept apart and answered by
		// the same stub with the index it would have had as the first request.
		if r.Method == http.MethodGet {
			b.mu.Lock()
			b.cataloguePaths = append(b.cataloguePaths, recorded.Path)
			if b.catalogueAuthBy == nil {
				b.catalogueAuthBy = make(map[string]string, 1)
			}
			b.catalogueAuthBy[recorded.Path] = recorded.Authorization
			b.mu.Unlock()
			status, body := http.StatusOK, `{"data":[]}`
			if b.respondTo != nil {
				status, body = b.respondTo(0, recorded)
			} else if b.respond != nil {
				status, body = b.respond(0)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}

		b.mu.Lock()
		n := len(b.requests)
		b.requests = append(b.requests, recorded)
		b.mu.Unlock()

		var status int
		var body string
		if b.respondTo != nil {
			status, body = b.respondTo(n, recorded)
		} else {
			status, body = b.respond(n)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func (b *customBackend) recorded(t *testing.T) []recordedRequest {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]recordedRequest(nil), b.requests...)
}

// chatRequestCount is the number of chat requests seen so far. Catalogue
// fetches are excluded, so a test asserting "the refusal precedes any request"
// does not trip over background discovery.
func (b *customBackend) chatRequestCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.requests)
}

// catalogueAuthorization returns the Authorization header the fetch for path
// carried.
func (b *customBackend) catalogueAuthorization(t *testing.T, path string) string {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.catalogueAuthBy[path]
}

// catalogues returns the catalogue paths fetched so far.
func (b *customBackend) catalogues() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.cataloguePaths...)
}

func textResponse(text string) (int, string) {
	return usageTextResponse(text, 11, 7)
}

// usageTextResponse is textResponse with explicit token counts, for tests that
// drive compaction: the agent compacts on the prompt size the provider reports,
// so a stub that always reports a tiny prompt never triggers it.
func usageTextResponse(text string, promptTokens, completionTokens int) (int, string) {
	body, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"message":       map[string]any{"role": "assistant", "content": text},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{"prompt_tokens": promptTokens, "completion_tokens": completionTokens},
	})
	if err != nil {
		panic(err)
	}
	return http.StatusOK, string(body)
}

func toolCallResponse(id, name, arguments string) (int, string) {
	return usageToolCallResponse(id, name, arguments, 5, 3)
}

// usageToolCallResponse is toolCallResponse with explicit token counts.
func usageToolCallResponse(id, name, arguments string, promptTokens, completionTokens int) (int, string) {
	body, err := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"message": map[string]any{
				"role":    "assistant",
				"content": "",
				"tool_calls": []any{map[string]any{
					"id":       id,
					"type":     "function",
					"function": map[string]any{"name": name, "arguments": arguments},
				}},
			},
			"finish_reason": "tool_calls",
		}},
		"usage": map[string]any{"prompt_tokens": promptTokens, "completion_tokens": completionTokens},
	})
	if err != nil {
		panic(err)
	}
	return http.StatusOK, string(body)
}

// customProviderWorkspace writes a neo.yaml pointing at endpoint and returns
// the working directory plus the loaded config, mirroring what a chat or
// headless run sees.
func customProviderWorkspace(t *testing.T, endpoint, apiKeyEnv string) (string, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Chdir(dir)

	var b strings.Builder
	b.WriteString("provider: local\nmodel: qwen3-coder\nproviders:\n  local:\n")
	b.WriteString("    endpoint: " + endpoint + "\n")
	if apiKeyEnv != "" {
		b.WriteString("    api_key_env: " + apiKeyEnv + "\n")
	}
	b.WriteString("    default_model: qwen3-coder\n")
	b.WriteString("    models:\n      - id: qwen3-coder\n        name: Qwen3 Coder\n")
	b.WriteString(customProviderHeaders)
	// These tests drive the classic surface, whose read_file and bash the stubs
	// call by name; the default surface is code mode.
	b.WriteString("features:\n  codemode: classic\n")
	if err := os.WriteFile(filepath.Join(dir, "neo.yaml"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	return dir, cfg
}

func TestCustomProviderEndToEnd_ConfiguredHeadersReachRequests(t *testing.T) {
	customProviderHeaders = "    headers:\n      x-opencode-session: \"{session_id}\"\n      X-Tenant: team-a\n"
	t.Cleanup(func() { customProviderHeaders = "" })

	backend := &customBackend{respond: func(int) (int, string) { return textResponse("ok") }}
	server := backend.start(t)
	_, cfg := customProviderWorkspace(t, server.URL+"/v1", "LOCAL_LLM_API_KEY")
	t.Setenv("LOCAL_LLM_API_KEY", "secret-key")

	prov, err := checkedProvider(t.Context(), cfg, cfg.Provider)
	if err != nil {
		t.Fatalf("checkedProvider: %v", err)
	}
	if _, err := prov.Complete(t.Context(), llm.Request{
		Model:    cfg.Model,
		Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: "hi"}}}},
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	requests := backend.recorded(t)
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	headers := requests[0].Headers
	if got := headers.Get("x-opencode-session"); got == "" || strings.Contains(got, "{session_id}") {
		t.Fatalf("x-opencode-session = %q, want an expanded session id", got)
	}
	if got := headers.Get("X-Tenant"); got != "team-a" {
		t.Fatalf("X-Tenant = %q, want team-a", got)
	}
	if got := headers.Get("Authorization"); got != "Bearer secret-key" {
		t.Fatalf("authorization = %q, want the configured key", got)
	}
}

func TestCustomProviderEndToEnd_TextTurn(t *testing.T) {
	backend := &customBackend{respond: func(int) (int, string) { return textResponse("hello from local") }}
	server := backend.start(t)
	dir, cfg := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "LOCAL_LLM_API_KEY")
	t.Setenv("LOCAL_LLM_API_KEY", "secret-key")

	prov, err := checkedProvider(t.Context(), cfg, cfg.Provider)
	if err != nil {
		t.Fatalf("checkedProvider: %v", err)
	}
	if prov.Name() != "local" {
		t.Fatalf("provider name = %q, want local", prov.Name())
	}

	resp, err := prov.Complete(t.Context(), llm.Request{
		Model:    cfg.Model,
		System:   "system instructions",
		Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: "hi"}}}},
		Tools:    []llm.ToolSpec{{Name: "read_file", Description: "read a file", InputSchema: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	// Response parsing: text made it back through the neutral types.
	if len(resp.Content) != 1 || resp.Content[0].Text != "hello from local" {
		t.Fatalf("response content = %#v, want the assistant text", resp.Content)
	}
	if resp.StopReason != "end_turn" {
		t.Fatalf("stop reason = %q, want end_turn", resp.StopReason)
	}
	// Usage is recorded, not dropped by the chat-completions translation.
	if resp.Usage.InputTokens != 11 || resp.Usage.OutputTokens != 7 {
		t.Fatalf("usage = %#v, want 11 prompt / 7 completion tokens", resp.Usage)
	}

	// Request shape: path, bearer auth, model, and the system message.
	requests := backend.recorded(t)
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	got := requests[0]
	if got.Path != "/v1/chat/completions" {
		t.Fatalf("path = %q, want /v1/chat/completions", got.Path)
	}
	if got.Authorization != "Bearer secret-key" {
		t.Fatalf("authorization = %q, want the configured key", got.Authorization)
	}
	if got.Model != "qwen3-coder" {
		t.Fatalf("model = %q, want qwen3-coder", got.Model)
	}
	if len(got.Messages) == 0 || got.Messages[0].Role != "system" {
		t.Fatalf("messages = %#v, want a leading system message", got.Messages)
	}
	if !got.HasTools {
		t.Fatal("expected the tool definitions to be sent to a custom backend")
	}
	_ = dir
}

func TestCustomProviderEndToEnd_PromptCacheKey(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		wantKey      bool
	}{
		{"enabled", "    prompt_cache_key: true\n", true},
		{"not configured", "", false},
		{"prompt caching off", "    prompt_cache_key: true\nfeatures:\n  prompt_caching: false\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &customBackend{respond: func(int) (int, string) { return textResponse("ok") }}
			server := backend.start(t)
			t.Chdir(t.TempDir())
			t.Setenv("HOME", t.TempDir())
			body := "provider: local\nmodel: test\nproviders:\n  local:\n    endpoint: " + server.URL + "\n" + tc.config
			if err := os.WriteFile("neo.yaml", []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			prov, err := newProvider(cfg, cfg.Provider)
			if err != nil {
				t.Fatal(err)
			}
			ag, _, ok := headlessAgent(t.Context(), cfg, prov, cfg.Model, "", stdio{err: os.Stderr})
			if !ok {
				t.Fatal("could not build the agent")
			}
			for _, prompt := range []string{"first turn", "second turn"} {
				if _, err := ag.Send(t.Context(), prompt); err != nil {
					t.Fatal(err)
				}
			}
			// Compaction and other plain-system requests do not have a cache marker.
			if _, err := prov.Complete(t.Context(), llm.Request{System: "plain instructions", Messages: []llm.Message{
				{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: "summary"}}},
			}}); err != nil {
				t.Fatal(err)
			}
			requests := backend.recorded(t)
			if len(requests) != 3 {
				t.Fatalf("got %d requests, want 3", len(requests))
			}
			var firstKey string
			for i, req := range requests {
				if req.Path != "/chat/completions" {
					t.Fatalf("request %d used path %q", i, req.Path)
				}
				value, present := req.Raw["prompt_cache_key"]
				if !tc.wantKey || i == 2 {
					if present {
						t.Fatalf("request %d unexpectedly sent prompt_cache_key: %v", i, value)
					}
					continue
				}
				key, ok := value.(string)
				if !ok || !strings.HasPrefix(key, "neo-") || len(key) != 36 {
					t.Fatalf("request %d sent an invalid prompt_cache_key: %v", i, value)
				}
				if i == 0 {
					firstKey = key
				} else if key != firstKey {
					t.Fatalf("appending messages changed the cache key: %q -> %q", firstKey, key)
				}
			}
		})
	}
}

func TestCustomProviderEndToEnd_ToolCallRoundTrip(t *testing.T) {
	target := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(target, []byte("file contents"), 0o644); err != nil {
		t.Fatal(err)
	}

	backend := &customBackend{respond: func(n int) (int, string) {
		if n == 0 {
			return toolCallResponse("call_1", "read_file", `{"path":"`+target+`"}`)
		}
		return textResponse("read it: file contents")
	}}
	server := backend.start(t)
	_, cfg := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "")
	t.Setenv("LOCAL_LLM_API_KEY", "")

	if !cfg.HasProvider("local") {
		t.Fatal("custom provider should load without an api_key_env")
	}
	if _, err := checkedProvider(t.Context(), cfg, cfg.Provider); err != nil {
		t.Fatalf("checkedProvider: %v", err)
	}

	// Run through the real CLI entry point so the composition in runHeadless
	// (registry, system prompt, compactor, agent loop) is exercised end to end.
	streams, out, errOut := bufferedStdio()
	if code := run([]string{"run", "--timeout", "30s", "read the note"}, streams); code != 0 {
		t.Fatalf("run exited %d; stderr = %q", code, errOut.String())
	}
	output := out.String()
	if !strings.Contains(output, "file contents") {
		t.Fatalf("final output = %q, want the tool result folded into the answer", output)
	}

	// Two provider calls: the tool request, then the continuation.
	requests := backend.recorded(t)
	if len(requests) != 2 {
		t.Fatalf("requests = %d, want 2 (tool call then final answer)", len(requests))
	}
	if requests[0].Authorization != "" {
		t.Fatalf("authorization = %q, want none when api_key_env is unset", requests[0].Authorization)
	}
	if !requests[0].HasTools {
		t.Fatal("first request should advertise tools")
	}
	// The second request must carry the tool result back to the model.
	var sawToolResult bool
	for _, msg := range requests[1].Messages {
		if msg.Role == "tool" && msg.ToolCallID == "call_1" {
			sawToolResult = true
		}
	}
	if !sawToolResult {
		t.Fatalf("second request is missing the tool result: %#v", requests[1].Messages)
	}
}

func TestCustomProviderEndToEnd_ModelPickerFetchesCatalogue(t *testing.T) {
	backend := &customBackend{respond: func(int) (int, string) {
		return http.StatusOK, `{"data":[{"id":"qwen3-coder"},{"id":"llama-4"}]}`
	}}
	server := backend.start(t)
	_, cfg := customProviderWorkspace(t, server.URL+"/v1", "LOCAL_LLM_API_KEY")
	t.Setenv("LOCAL_LLM_API_KEY", "secret-key")

	// The loader is what /model invokes when its picker opens.
	loader := modelChoicesLoader(cfg, cfg.Provider)
	if loader == nil {
		t.Fatal("a custom provider must load its model catalogue for /model")
	}
	choices, err := loader(t.Context())
	if err != nil {
		t.Fatalf("loader: %v", err)
	}

	fetches := backend.catalogues()
	if len(fetches) != 1 {
		t.Fatalf("catalogue fetches = %d, want one (chat requests = %d)", len(fetches), backend.chatRequestCount())
	}
	if fetches[0] != "/v1/models" {
		t.Fatalf("path = %q, want /v1/models derived from the chat endpoint", fetches[0])
	}
	if got := backend.catalogueAuthorization(t, "/v1/models"); got != "Bearer secret-key" {
		t.Fatalf("authorization = %q, want the configured key", got)
	}
	if len(choices) != 2 || choices[0].ID != "llama-4" || choices[1].ID != "qwen3-coder" {
		t.Fatalf("choices = %#v, want the sorted live catalogue", choices)
	}
	// The configured static example keeps its display name for a listed id.
	if choices[1].Name != "Qwen3 Coder" {
		t.Fatalf("name = %q, want the configured name", choices[1].Name)
	}
}

func TestCustomProviderEndToEnd_AuthFailureNamesProviderAndVariable(t *testing.T) {
	backend := &customBackend{respond: func(int) (int, string) {
		return http.StatusUnauthorized, `{"error":{"message":"invalid api key"}}`
	}}
	server := backend.start(t)
	_, cfg := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "LOCAL_LLM_API_KEY")
	t.Setenv("LOCAL_LLM_API_KEY", "wrong-key")

	prov, err := checkedProvider(t.Context(), cfg, cfg.Provider)
	if err != nil {
		t.Fatalf("checkedProvider: %v", err)
	}
	_, err = prov.Complete(t.Context(), llm.Request{
		Model:    cfg.Model,
		Messages: []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: "text", Text: "hi"}}}},
	})
	if err == nil {
		t.Fatal("expected a 401 to surface as an error")
	}
	for _, want := range []string{"local 401", "invalid api key", "check LOCAL_LLM_API_KEY"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q missing %q", err.Error(), want)
		}
	}
	if strings.Contains(err.Error(), "wrong-key") {
		t.Fatalf("error leaked the API key: %q", err.Error())
	}
}

func TestCustomProviderEndToEnd_MissingKeyFailsBeforeFirstCall(t *testing.T) {
	backend := &customBackend{respond: func(int) (int, string) { return textResponse("unused") }}
	server := backend.start(t)
	_, cfg := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "LOCAL_LLM_API_KEY")
	t.Setenv("LOCAL_LLM_API_KEY", "")

	_, err := checkedProvider(t.Context(), cfg, cfg.Provider)
	if err == nil {
		t.Fatal("expected a missing key to fail at construction")
	}
	if !strings.Contains(err.Error(), "LOCAL_LLM_API_KEY") {
		t.Fatalf("error %q should name the missing variable", err.Error())
	}
	if got := backend.recorded(t); len(got) != 0 {
		t.Fatalf("no request should reach the backend, got %d", len(got))
	}
}
