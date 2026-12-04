package main

import (
	"context"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/llm"
	"github.com/owainlewis/neo/internal/llm/llmtest"
)

func TestTrial(t *testing.T) {
	for _, arm := range []string{"raw", "local-filter", "boundary"} {
		t.Run(arm, func(t *testing.T) {
			f := fixture{Raw: strings.Repeat("progress\n", 900) + "ERROR", Filtered: "ERROR", Arm: arm, Constraint: "No reruns.", Continuation: "Report."}
			stub := &llmtest.FakeProvider{Responses: []llm.Response{llmtest.ToolUse("job", "run_job", nil), llmtest.Text("READY"), llmtest.Text("Summary"), llmtest.Text("EXIT 1")}}
			for i := range stub.Responses {
				stub.Responses[i].Usage.InputTokens = 9
			}
			got := execute(context.Background(), f, stub)
			if got.Outcome != "ok" || got.MainRequests != 3 || got.SummaryRequests != 1 || got.MainUsage.InputTokens != 27 || got.SummaryUsage.InputTokens != 9 || got.JobCalls != 1 {
				t.Fatalf("unexpected trial: %+v", got)
			}
			for i := 1; i <= 2; i++ {
				want := f.Raw
				if arm == "local-filter" || (arm == "boundary" && i == 2) {
					want = f.Filtered
				}
				msg := stub.Calls[i].Messages[2]
				if len(msg.Content) != 1 || msg.Content[0].Content != want {
					t.Fatalf("wrong tool result in request %d", i)
				}
			}
		})
	}
}
