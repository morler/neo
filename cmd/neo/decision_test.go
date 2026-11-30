package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/owainlewis/neo/internal/config"
	"github.com/owainlewis/neo/internal/decision"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
	"github.com/owainlewis/neo/internal/profile"
	"github.com/owainlewis/neo/internal/session"
	"github.com/owainlewis/neo/internal/subagent"
)

const decisionArguments = `{"state":"fruit: pear","questions":[{"name":"fruit","instructions":"Is it a pear?","choices":[{"value":"yes","description":"It is"},{"value":"no","description":"It is not"}]}]}`
const decisionResult = `{"answers":{"fruit":{"choice":"yes","confidence":0.8}}}`

func localDecisionServer(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	t.Setenv("TYPESAFE_API_KEY", "fake-decision-key")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var got map[string]any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if len(got) != 3 || got["state"] != "fruit: pear" || got["model"] != "jev-latest" || got["questions"] == nil {
			t.Errorf("unexpected request: %v", got)
		}
		if r.URL.Path != "/custom-decision" || r.Header.Get("Authorization") != "Bearer fake-decision-key" {
			t.Error("unexpected endpoint or credentials")
		}
		fmt.Fprint(w, `{"answers":{"fruit":{"type":"choice","choice":"yes","confidence":0.8}}}`)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/custom-decision", &calls
}

func TestDecisionToolInChatAndCodeModeSwitch(t *testing.T) {
	endpoint, calls := localDecisionServer(t)
	tempHome(t)
	var input map[string]any
	if err := json.Unmarshal([]byte(decisionArguments), &input); err != nil {
		t.Fatal(err)
	}
	for _, surface := range []string{config.CodeModeCodemode, config.CodeModeClassic} {
		t.Run(surface, func(t *testing.T) {
			cfg := keylessConfig()
			cfg.Features.CodeMode = surface
			cwd := t.TempDir()
			sess := &session.Session{}
			streams, _, _ := bufferedStdio()
			prov := &llmtest.FakeProvider{}
			before := calls.Load()
			disabled, _ := buildChatRuntime(t.Context(), cfg, prov, cfg.Provider, cfg.Model, sess, profile.Profile{}, cwd, cwd, streams)
			if got, failed := disabled.runtime.ag.RunTool(t.Context(), "decide", input); !failed || !strings.Contains(got, "unknown tool") || calls.Load() != before {
				t.Fatalf("decide must be disabled despite the API key: %q, %t", got, failed)
			}
			cfg.DecisionModel = decision.Config{Provider: "typesafe", Endpoint: endpoint}
			enabled, _ := buildChatRuntime(t.Context(), cfg, prov, cfg.Provider, cfg.Model, sess, profile.Profile{}, cwd, cwd, streams)
			ag := enabled.runtime.ag
			for _, script := range []bool{true, false} {
				if err := enabled.runtime.switchCodeMode(script); err != nil {
					t.Fatal(err)
				}
				if got, failed := ag.RunTool(t.Context(), "decide", input); failed || got != decisionResult {
					t.Fatalf("decide with script=%t: %q, %t", script, got, failed)
				}
			}
			if got := calls.Load() - before; got != 2 {
				t.Fatalf("decision requests = %d, want 2", got)
			}
		})
	}
}

func TestDecisionToolDoesNotReachSubagents(t *testing.T) {
	cfg := keylessConfig()
	cfg.DecisionModel = decision.Config{Provider: "typesafe"}
	dir := t.TempDir()
	fake := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.Text("done"), llmtest.Text("done")}}
	worker, _, _ := chatAgentTool(fake, cfg.Model, dir, dir, cfg)
	for _, mode := range []subagent.AgentMode{subagent.AgentModeInspect, subagent.AgentModeWork} {
		result, err := worker.Run(t.Context(), map[string]any{"prompt": "synthetic task", "mode": string(mode)})
		if err != nil || !strings.Contains(result, `"ok":true`) {
			t.Fatalf("%s: %s, %v", mode, result, err)
		}
	}
	if len(fake.Calls) != 2 {
		t.Fatalf("requests = %d", len(fake.Calls))
	}
	for i, want := range [][]string{{"glob", "grep", "read_file"}, {"script"}} {
		var got []string
		for _, tool := range fake.Calls[i].Tools {
			got = append(got, tool.Name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("request %d tools = %v, want %v", i, got, want)
		}
	}
}

func TestDecisionToolInHeadlessRun(t *testing.T) {
	endpoint, decisionCalls := localDecisionServer(t)
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			backend := &customBackend{respondTo: func(n int, req recordedRequest) (int, string) {
				if req.Path == "/v1/models" {
					return http.StatusOK, `{"data":[]}`
				}
				if n == 0 {
					// Inspect the actual tool schema advertised by the chat adapter.
					found := false
					for _, tool := range req.Raw["tools"].([]any) {
						if tool.(map[string]any)["function"].(map[string]any)["name"] == "decide" {
							found = true
						}
					}
					if found != enabled {
						t.Errorf("decide advertised = %t, want %t", found, enabled)
					}
					if enabled {
						return toolCallResponse("call_decide", "decide", decisionArguments)
					}
					return textResponse("done")
				}
				for _, message := range req.Messages {
					if message.Role == "tool" && message.ToolCallID == "call_decide" && message.Content == decisionResult {
						return textResponse("done")
					}
				}
				t.Error("no decision result in chat continuation")
				return textResponse("done")
			}}
			server := backend.start(t)
			dir, _ := customProviderWorkspace(t, server.URL+"/v1/chat/completions", "")
			if enabled {
				path := filepath.Join(dir, "neo.yaml")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(data, []byte("\ndecision_model:\n  provider: typesafe\n  endpoint: "+endpoint+"\n")...), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before := decisionCalls.Load()
			streams, out, errOut := bufferedStdio()
			if code := run([]string{"run", "--timeout", "5s", "synthetic task"}, streams); code != 0 || !strings.Contains(out.String(), "done") {
				t.Fatalf("neo run: code=%d out=%q err=%q", code, out.String(), errOut.String())
			}
			want := int32(0)
			if enabled {
				want = 1
			}
			if got := decisionCalls.Load() - before; got != want {
				t.Fatalf("decision calls = %d, want %d", got, want)
			}
		})
	}
}
