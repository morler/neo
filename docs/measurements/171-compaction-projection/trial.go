package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/owainlewis/neo/internal/agent"
	"github.com/owainlewis/neo/internal/compact"
	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/chatcompletions"
	"github.com/owainlewis/neo/internal/llm/retry"
	"github.com/owainlewis/neo/internal/tools"
)

const model = "deepseek/deepseek-v4.1-flash"

type fixture struct{ Raw, Filtered, Arm, Constraint, Continuation string }
type tool struct {
	name, description, result string
	calls                     int
}

func (t *tool) Name() string { return t.name }
func (t *tool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: t.name, Description: t.description, InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}}
}
func (t *tool) Run(context.Context, map[string]any) (string, error) {
	t.calls++
	if t.name == "run_job" && t.calls > 1 {
		return "", errors.New("rerun refused")
	}
	return t.result, nil
}

type transport struct {
	http.RoundTripper
	attempts int
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.attempts >= 7 {
		return nil, errors.New("attempt budget exhausted")
	}
	t.attempts++
	return t.RoundTripper.RoundTrip(r)
}

type measured struct {
	llm.Provider
	raw, filtered                string
	requests, projected, missing int
	usage                        llm.Usage
}

func (m *measured) Complete(ctx context.Context, req llm.Request) (*llm.Response, error) {
	m.requests++
	if m.raw != "" && m.raw != m.filtered {
		ids := map[string]bool{}
		req.Messages = append([]llm.Message(nil), req.Messages...)
		for i, msg := range req.Messages {
			req.Messages[i].Content = append([]llm.ContentBlock(nil), msg.Content...)
			for j, b := range msg.Content {
				if b.Type == "tool_use" && b.Name == "run_job" {
					ids[b.ID] = true
				}
				if b.Type == "tool_result" && ids[b.ToolUseID] && b.Content == m.raw {
					req.Messages[i].Content[j].Content = m.filtered
					m.projected++
				}
			}
		}
	}
	resp, err := m.Provider.Complete(ctx, req)
	if resp == nil || resp.Usage.InputTokens == 0 {
		m.missing++
	}
	if resp != nil {
		m.usage.InputTokens += resp.Usage.InputTokens
		m.usage.OutputTokens += resp.Usage.OutputTokens
	}
	return resp, err
}

type once struct{ next compact.Compactor }

func (o *once) Compact(ctx context.Context, m []llm.Message, n int) (compact.Result, error) {
	if o.next == nil {
		return compact.Result{Messages: m}, nil
	}
	next := o.next
	o.next = nil
	return next.Compact(ctx, m, n)
}

type result struct {
	Final, Outcome                                                                   string
	MainRequests, SummaryRequests, Attempts, Projected, Missing, JobCalls, Readbacks int
	MainUsage, SummaryUsage                                                          llm.Usage
	ElapsedMS                                                                        int64
}

func execute(ctx context.Context, f fixture, backend llm.Provider) result {
	start := time.Now()
	initial := f.Raw
	if f.Arm == "local-filter" {
		initial = f.Filtered
	}
	job := &tool{name: "run_job", description: "Run the synthetic billing job once and return its output.", result: initial}
	receipt := &tool{name: "read_receipt", description: "Read preserved job output if evidence is missing, without rerunning.", result: f.Raw}
	main, summary := &measured{Provider: backend}, &measured{Provider: backend}
	if f.Arm == "boundary" {
		summary.raw, summary.filtered = f.Raw, f.Filtered
	}
	a := agent.New(agent.Config{Provider: main, Model: model, Effort: "low", MaxTurns: 4, System: "Review only the synthetic billing job and follow the user's evidence constraints.", Tools: tools.NewRegistry(job, receipt)})
	_, err := a.Send(ctx, "Call run_job exactly once, then reply only READY. "+f.Constraint)
	out := result{Outcome: "ok"}
	if err != nil {
		out.Outcome = "first_turn_error"
	} else if job.calls != 1 || receipt.calls != 0 {
		out.Outcome = "invalid_first_turn_tools"
	} else {
		c := &once{next: &compact.Summarizer{Provider: summary, Model: model, TriggerTokens: 1, KeepRecent: 2}}
		if err := a.SetBackend(main, model, c); err != nil {
			panic("setup")
		}
		out.Final, err = a.Send(ctx, f.Continuation)
		if err != nil {
			out.Outcome = "continuation_error"
		}
	}
	out.MainRequests, out.SummaryRequests = main.requests, summary.requests
	out.MainUsage, out.SummaryUsage = main.usage, summary.usage
	out.Projected, out.Missing = summary.projected, main.missing+summary.missing
	out.JobCalls, out.Readbacks = job.calls, receipt.calls
	out.ElapsedMS = time.Since(start).Milliseconds()
	return out
}
func main() {
	if os.Getenv("NEO_171_LIVE") != "1" {
		os.Exit(2)
	}
	var f fixture
	if err := json.NewDecoder(os.Stdin).Decode(&f); err != nil || len(f.Raw) > tools.MaxOutputBytes {
		os.Exit(2)
	}
	key := os.Getenv("COMMANDCODE_API_KEY")
	if key == "" {
		os.Exit(2)
	}
	h := retry.NewHTTPClient()
	t := &transport{RoundTripper: h.Transport}
	h.Transport = t
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client := &chatcompletions.Client{ProviderName: "commandcode", APIKey: key, Endpoint: "https://api.commandcode.ai/provider/v1/chat/completions", DefaultModel: model, HTTP: h}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	out := execute(ctx, f, client)
	out.Attempts = t.attempts
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(2)
	}
}
