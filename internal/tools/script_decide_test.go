package tools

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/owainlewis/neo/internal/decision"
)

const scriptDecisionCall = `tools.decide({state: "fruit: pear", questions: [{name: "fruit",
  instructions: "Is it a pear?", choices: [{value: "yes", description: "It is"},
  {value: "no", description: "It is not"}]}]})`

func decisionScript(t *testing.T, handler http.HandlerFunc) Script {
	t.Helper()
	t.Setenv("TYPESAFE_API_KEY", "fake-decision-key")
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return Script{Decide: Decide{Client: decision.NewClient(decision.Config{Provider: "typesafe", Endpoint: server.URL})}}
}

func TestScriptDecideApprovalAndEvents(t *testing.T) {
	for _, test := range []struct {
		name    string
		approve bool
		status  int
		want    string
	}{
		{name: "approved", approve: true, status: http.StatusOK, want: "yes"},
		{name: "denied", want: "user denied"},
		{name: "upstream error", approve: true, status: http.StatusTooManyRequests, want: "HTTP 429"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var requests atomic.Int32
			script := decisionScript(t, func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				if !test.approve {
					t.Error("denied request reached the server")
					return
				}
				w.WriteHeader(test.status)
				if test.status == http.StatusOK {
					io.WriteString(w, `{"answers":{"fruit":{"type":"choice","choice":"yes","confidence":0.8}}}`)
				}
			})
			gate, approvals := gateFor(t, []string{"decide"}, test.approve)
			ctx := WithApprovalGate(t.Context(), gate)
			ctx = WithCallMetadata(ctx, CallMetadata{ToolUseID: "outer"})
			var events []SubCall
			ctx = WithSubCallSink(ctx, func(event SubCall) { events = append(events, event) })
			// A failed host call must be catchable; it is not a fabricated decision.
			source := `try { JSON.parse(` + scriptDecisionCall + `).answers.fruit.choice } catch (e) { String(e) }`
			got, err := script.Run(ctx, map[string]any{"source": source})
			if err != nil || !strings.Contains(got, test.want) {
				t.Fatalf("script result = %q, %v; want %q", got, err, test.want)
			}
			var wantRequests int32
			if test.approve {
				wantRequests = 1
			}
			if *approvals != 1 || requests.Load() != wantRequests {
				t.Fatalf("approvals = %d, requests = %d; want 1, %d", *approvals, requests.Load(), wantRequests)
			}
			if len(events) != 2 || events[0].Done || !events[1].Done || events[1].IsError != (test.status != http.StatusOK) {
				t.Fatalf("unexpected sub-call events: %+v", events)
			}
			for _, event := range events {
				if event.ID != "outer#1" || event.Name != "decide" || event.Args["state"] != "fruit: pear" {
					t.Fatalf("unexpected sub-call attribution: %+v", event)
				}
			}
		})
	}
}

func TestScriptDecideCancelsInFlightRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	requestCanceled := make(chan struct{})
	script := decisionScript(t, func(w http.ResponseWriter, r *http.Request) {
		r.Body.Close()
		cancel() // The request is in flight, not just about to start.
		select {
		case <-r.Context().Done():
			close(requestCanceled)
		case <-time.After(3 * time.Second):
			http.Error(w, "client did not cancel", http.StatusInternalServerError)
		}
	})
	_, err := script.Run(ctx, map[string]any{"source": scriptDecisionCall})
	if err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("script error = %v, want cancellation", err)
	}
	select {
	case <-requestCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation did not reach the decision endpoint")
	}
}

func TestScriptDecideUsesScriptDeadline(t *testing.T) {
	gate := &ApprovalGate{
		Requires: func(string, map[string]any) bool { return true },
		Approve: func(ctx context.Context, _ ApprovalRequest) (bool, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > time.Minute {
				t.Fatal("decision call did not inherit the script deadline")
			}
			return false, nil
		},
	}
	for _, script := range []Script{{}, {Session: &ScriptSession{}}, {CodeMode: true}} {
		script.Timeout = time.Minute
		script.Decide = Decide{Client: decision.NewClient(decision.Config{Provider: "typesafe"})}
		ctx := WithApprovalGate(context.Background(), gate)
		_, err := script.Run(ctx, map[string]any{"source": scriptDecisionCall})
		if err == nil || !strings.Contains(err.Error(), "user denied") {
			t.Fatalf("script error = %v, want denial", err)
		}
	}
}
