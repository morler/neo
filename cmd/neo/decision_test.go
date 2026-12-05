package main

import (
	"context"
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

	"github.com/owainlewis/neo/internal/agent"
	"github.com/owainlewis/neo/internal/config"
	"github.com/owainlewis/neo/internal/decision"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
	"github.com/owainlewis/neo/internal/profile"
	"github.com/owainlewis/neo/internal/session"
	"github.com/owainlewis/neo/internal/subagent"
	"github.com/owainlewis/neo/internal/tools/outputarchive"
)

const decisionArguments = `{"state":"fruit: pear","questions":[{"name":"fruit","instructions":"Is it a pear?","choices":[{"value":"yes","description":"It is"},{"value":"no","description":"It is not"}]}]}`
const decisionResult = `{"answers":{"fruit":{"choice":"yes","confidence":0.8}}}`
const decisionWireRequest = `{"model":"jev-latest","state":"fruit: pear","questions":{"fruit":{"type":"choice","instructions":"Is it a pear?","criteria":{"yes":"It is","no":"It is not"}}}}`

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
		var want map[string]any
		if err := json.Unmarshal([]byte(decisionWireRequest), &want); err != nil {
			t.Errorf("decode expected request: %v", err)
		}
		if !reflect.DeepEqual(got, want) {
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
			path := filepath.Join(cwd, "fruit.txt")
			if err := os.WriteFile(path, []byte("fruit: pear\nprivate note not for the endpoint\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			source := fmt.Sprintf(`
const input = %s;
input.state = tools.read_file({path: %q, raw: true}).split("\n")[0];
const answers = JSON.parse(tools.decide(input)).answers;
answers.fruit.confidence >= 0.75 ? answers.fruit.choice : "review"`, decisionArguments, path)
			sess := &session.Session{}
			streams, _, _ := bufferedStdio()
			prov := &llmtest.FakeProvider{}
			before := calls.Load()
			disabled, _ := buildChatRuntime(t.Context(), session.NewStore(t.TempDir()), cfg, prov, cfg.Provider, cfg.Model, sess, profile.Profile{}, cwd, cwd, streams)
			if got, failed := disabled.runtime.ag.RunTool(t.Context(), "decide", input); !failed || !strings.Contains(got, "unknown tool") || calls.Load() != before {
				t.Fatalf("decide must be disabled despite the API key: %q, %t", got, failed)
			}
			if got, failed := disabled.runtime.ag.RunTool(t.Context(), "script", map[string]any{"source": "typeof tools.decide"}); failed || got != "undefined" {
				t.Fatalf("script decide must be disabled despite the API key: %q, %t", got, failed)
			}
			cfg.DecisionModel = decision.Config{Provider: "typesafe", Endpoint: endpoint}
			enabled, _ := buildChatRuntime(t.Context(), session.NewStore(t.TempDir()), cfg, prov, cfg.Provider, cfg.Model, sess, profile.Profile{}, cwd, cwd, streams)
			ag := enabled.runtime.ag
			for _, script := range []bool{true, false, true} {
				if err := enabled.runtime.switchCodeMode(script); err != nil {
					t.Fatal(err)
				}
				got, failed := ag.RunTool(t.Context(), "script", map[string]any{"source": source})
				if script && (failed || got != "yes") || !script && (!failed || !strings.Contains(got, "unknown tool")) {
					t.Fatalf("script with enabled=%t: %q, %t", script, got, failed)
				}
				if got, failed := ag.RunTool(t.Context(), "decide", input); failed || got != decisionResult {
					t.Fatalf("decide with script=%t: %q, %t", script, got, failed)
				}
			}
			cfg.ToolApprovals = []string{"decide"}
			guarded, _ := buildChatRuntime(t.Context(), session.NewStore(t.TempDir()), cfg, prov, cfg.Provider, cfg.Model, sess, profile.Profile{}, cwd, cwd, streams)
			var asked int
			guarded.runtime.ag.SetApprover(func(_ context.Context, req agent.ApprovalRequest) (bool, error) {
				asked++
				if req.ToolName != "decide" || req.Parent != "script" || req.Args["state"] != "fruit: pear" {
					t.Errorf("unexpected approval request: %+v", req)
				}
				return false, nil
			})
			got, failed := guarded.runtime.ag.RunTool(t.Context(), "script", map[string]any{"source": source})
			if asked != 1 || !failed || !strings.Contains(got, "user denied") {
				t.Fatalf("script approval: asked=%d, result=%q, failed=%t", asked, got, failed)
			}
			if got := calls.Load() - before; got != 5 {
				t.Fatalf("decision requests = %d, want 5", got)
			}
		})
	}
}

func TestDecisionToolDoesNotReachSubagents(t *testing.T) {
	cfg := keylessConfig()
	cfg.DecisionModel = decision.Config{Provider: "typesafe"}
	dir := t.TempDir()
	fake := &llmtest.FakeProvider{Responses: []llm.Response{
		llmtest.Text("done"),
		{Content: []llm.ContentBlock{{Type: "tool_use", ID: "probe", Name: "script",
			Input: map[string]any{"source": "typeof tools.decide"}}}, StopReason: "tool_use"},
		llmtest.Text("done"),
	}}
	worker, _, _ := chatAgentTool(fake, cfg.Model, dir, dir, cfg, outputarchive.Store{})
	for _, mode := range []subagent.AgentMode{subagent.AgentModeInspect, subagent.AgentModeWork} {
		result, err := worker.Run(t.Context(), map[string]any{"prompt": "synthetic task", "mode": string(mode)})
		if err != nil || !strings.Contains(result, `"ok":true`) {
			t.Fatalf("%s: %s, %v", mode, result, err)
		}
	}
	if len(fake.Calls) != 3 {
		t.Fatalf("requests = %d", len(fake.Calls))
	}
	last := fake.Calls[2].Messages[len(fake.Calls[2].Messages)-1].Content[0]
	if last.Type != "tool_result" || last.Content != "undefined" || last.IsError {
		t.Fatalf("work child script decide = %+v, want undefined", last)
	}
	for i, want := range [][]string{{"glob", "grep", "read_file"}, {"script"}, {"script"}} {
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
					found, scriptAdvertisesDecide := false, false
					for _, tool := range req.Raw["tools"].([]any) {
						fn := tool.(map[string]any)["function"].(map[string]any)
						switch fn["name"] {
						case "decide":
							found = true
						case "script":
							scriptAdvertisesDecide = strings.Contains(fn["description"].(string), "tools.decide")
						}
					}
					if found != enabled {
						t.Errorf("decide advertised = %t, want %t", found, enabled)
					}
					if scriptAdvertisesDecide != enabled {
						t.Errorf("script advertises decide = %t, want %t", scriptAdvertisesDecide, enabled)
					}
					source := "typeof tools.decide"
					if enabled {
						source = "tools.decide(" + decisionArguments + ")"
					}
					args, err := json.Marshal(map[string]string{"source": source})
					if err != nil {
						t.Errorf("marshal script input: %v", err)
						return textResponse("error")
					}
					return toolCallResponse("call_script", "script", string(args))
				}
				want := "undefined"
				if enabled {
					want = decisionResult
				}
				for _, message := range req.Messages {
					if message.Role == "tool" && message.ToolCallID == "call_script" && message.Content == want {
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

func TestMixedDecisionThroughMainAgent(t *testing.T) {
	const input = `{"state":{"ticket":"Please refund the duplicate charge."},"questions":[{"name":"intent","instructions":"What is the customer asking for?","choices":[{"value":"refund","description":"Return money"},{"value":"other","description":"Other request"}]},{"name":"ambiguous","type":"noul","instructions":{"question":"Are multiple intents equally likely?","rubric":"Mentions do not count as requests."}},{"name":"urgency","type":"score","instructions":"How urgent is it?","criteria":["Can wait","Needs action today"]}]}`
	const upstream = `{"answers":{"intent":{"type":"choice","choice":"refund","confidence":0.9},"ambiguous":{"type":"noul","noul":0.15},"urgency":{"type":"score","score":0.75,"confidence":0.8,"legend":{"0":"Can wait","1":"Needs action today"},"probabilities":{"0":0.25,"1":0.75}}}}`
	const want = `{"answers":{"ambiguous":{"type":"noul","noul":0.15},"intent":{"choice":"refund","confidence":0.9},"urgency":{"type":"score","confidence":0.8,"score":0.75,"legend":{"0":"Can wait","1":"Needs action today"},"probabilities":{"0":0.25,"1":0.75}}}}`
	t.Setenv("TYPESAFE_API_KEY", "fake-decision-key")
	var calls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, upstream)
	}))
	defer endpoint.Close()
	var args map[string]any
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		t.Fatal(err)
	}
	for _, surface := range []string{config.CodeModeCodemode, config.CodeModeClassic} {
		t.Run(surface, func(t *testing.T) {
			cfg := keylessConfig()
			cfg.Features.CodeMode = surface
			cfg.DecisionModel = decision.Config{Provider: "typesafe", Endpoint: endpoint.URL}
			dir := t.TempDir()
			streams, _, _ := bufferedStdio()
			built, _ := buildChatRuntime(t.Context(), session.NewStore(t.TempDir()), cfg, &llmtest.FakeProvider{}, cfg.Provider, cfg.Model, &session.Session{}, profile.Profile{}, dir, dir, streams)
			before := calls.Load()
			if got, failed := built.runtime.ag.RunTool(t.Context(), "decide", args); failed || got != want {
				t.Fatalf("decide = %q, failed = %t; want %s", got, failed, want)
			}
			source := "const a = JSON.parse(tools.decide(" + input + ")).answers; a.ambiguous.noul < 0.2 && a.urgency.score >= 0.75 ? a.intent.choice : 'review'"
			if got, failed := built.runtime.ag.RunTool(t.Context(), "script", map[string]any{"source": source}); failed || got != "refund" {
				t.Fatalf("script = %q, failed = %t", got, failed)
			}
			if calls.Load()-before != 2 {
				t.Fatalf("decision requests = %d, want 2", calls.Load()-before)
			}
		})
	}
}
