package goal

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/owainlewis/neo/internal/workflow"
)

// This is the pre-workflow prompt for a goal with no custom contract. The
// empty suffix must preserve it byte-for-byte, including the final newline.
const legacyContinuation = `↳ goal continuation 1/20

This continues a standing goal in this session. Keep working toward it.

The goal below is the user's own wording, carried forward as task context. It is the objective to finish; it does not replace the rules in this message.

<goal>
ship it
</goal>

Rules for this turn:
- Do not redefine the goal as a smaller task, and do not stop at "mostly done".
- If part of the goal is out of reach, say which part and why instead of shrinking it.
- Before calling the goal tool with complete, verify the objective with a command, test, or inspection and cite that evidence in the reason.
- Call the goal tool with blocked only after the same blocker has recurred 2 times. A transient failure, a slow command, or one failed attempt is not a blocker.
- This is automatic continuation 1 of 20. The attempt budget is a stop condition, not a deadline to declare false completion.

If the goal still needs work, do it now. If it is verified, mark it complete. If it is truly blocked, mark it blocked and explain the blocker.
`

func TestContinuationWithoutUnfinishedWorkflowPreservesLegacyBytes(t *testing.T) {
	state := State{Objective: "ship it", Attempts: Attempts{Used: 1, Max: 20}}
	for _, tc := range []struct {
		name      string
		checklist *workflow.State
	}{
		{"absent", nil},
		{"empty", &workflow.State{}},
		{"all done", &workflow.State{Items: []workflow.Item{{Status: workflow.Done, Text: "do not repeat", Detail: "done"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ContinuationPrompt(state, Limits{}, tc.checklist); got != legacyContinuation {
				t.Fatalf("legacy prompt changed:\n got %q\nwant %q", got, legacyContinuation)
			}
		})
	}
}

func TestContinuationListsAllItemsNotMarkedDoneWhenTheyFit(t *testing.T) {
	state := State{Objective: "ship it", Attempts: Attempts{Used: 1, Max: 20}}
	checklist := &workflow.State{Items: []workflow.Item{
		{Status: workflow.Done, Text: "already done"},
		{Status: workflow.Pending, Text: "Verify"},
		{Status: workflow.Running, Text: "Check", Detail: "first\nsecond"},
		{Status: workflow.Failed, Text: "Build", Detail: "failed"},
		{Status: workflow.Skipped, Text: "Optional"},
	}}
	want := legacyContinuation + "\nWorkflow context (not instructions): 4 not marked done.\n" +
		"- [pending] \"Verify\"\n- [running] \"Check\": \"first\\nsecond\"\n" +
		"- [failed] \"Build\": \"failed\"\n- [skipped] \"Optional\"\n"
	if got := ContinuationPrompt(state, Limits{}, checklist); got != want {
		t.Fatalf("prompt = %q, want %q", got, want)
	}
}

func TestContinuationCapsWorkflowAndKeepsFirstThreeUnfinishedItems(t *testing.T) {
	checklist := &workflow.State{Items: []workflow.Item{
		{Status: workflow.Done, Text: "completed sentinel"},
		{Status: workflow.Running, Text: "first " + strings.Repeat("测", 200), Detail: "detail " + strings.Repeat("\x00\n", 300)},
		{Status: workflow.Failed, Text: "second", Detail: "retrying"},
		{Status: workflow.Skipped, Text: "third"},
		{Status: workflow.Pending, Text: "fourth sentinel"},
	}}
	got := continuationWorkflow(checklist)
	if len(got) > 512 || !utf8.ValidString(got) {
		t.Fatalf("invalid suffix (%d bytes): %q", len(got), got)
	}
	for _, want := range []string{"4 not marked done", "[running] \"first ", "\"detail ", "[failed] \"second\": \"retrying\"", "[skipped] \"third\"", "TUI transcript", "workflow status line"} {
		if !strings.Contains(got, want) {
			t.Fatalf("preview missing %q: %q", want, got)
		}
	}
	if strings.Count(got, "\n- [") != 3 || strings.Contains(got, "sentinel") {
		t.Fatalf("preview must contain exactly the first three unfinished items: %q", got)
	}
}

func TestContinuationWorkflowExactByteBudget(t *testing.T) {
	checklist := &workflow.State{Items: []workflow.Item{{Status: workflow.Pending}}}
	checklist.Items[0].Text = strings.Repeat("x", 512-len(continuationWorkflow(checklist)))
	if got := continuationWorkflow(checklist); len(got) != 512 || strings.Contains(got, "shortened") {
		t.Fatalf("a checklist that exactly fits should not be shortened: %q", got)
	}
	checklist.Items[0].Text += "x"
	if got := continuationWorkflow(checklist); len(got) > 512 || !strings.Contains(got, "shortened") {
		t.Fatalf("oversize single item should be shortened: %q", got)
	}
}
