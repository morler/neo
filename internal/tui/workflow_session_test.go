package tui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/owainlewis/neo/internal/goal"
	"github.com/owainlewis/neo/internal/workflow"
)

func TestNewModelRestoresWorkflowIndependentlyOfGoal(t *testing.T) {
	saved := &workflow.State{Title: "Release checklist", Items: []workflow.Item{
		{ID: "a", Text: "Inspect changes", Status: workflow.Done, Detail: "Diff reviewed"},
		{ID: "b", Text: "Run checks", Status: workflow.Running, Detail: "Unit suite"},
		{ID: "c", Text: "Verify result", Status: workflow.Pending},
		{ID: "d", Text: "Try fallback", Status: workflow.Failed, Detail: "Timed out"},
		{ID: "e", Text: "Run optional check", Status: workflow.Skipped, Detail: "Not needed"},
	}}
	mgr, err := goal.NewManager(nil, goal.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Start("ship the change"); err != nil {
		t.Fatal(err)
	}
	ag := makeTestModel().ag
	for _, tc := range []struct {
		name  string
		state *workflow.State
		goal  *goal.Manager
	}{
		{name: "old session"},
		{name: "goal only", goal: mgr},
		{name: "workflow only", state: saved},
		{name: "both", state: saved, goal: mgr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opts Options
			WithGoalManager(tc.goal)(&opts)
			var snapshot *workflow.State
			WithWorkflowState(tc.state, func(s *workflow.State) { snapshot = s })(&opts)
			m := newModel(t.Context(), ag, "test", "dev", "", nil, opts)
			if m.goal != tc.goal {
				t.Fatalf("goal manager = %p, want %p", m.goal, tc.goal)
			}
			if tc.state == nil {
				if m.workflow != nil || len(m.blocks) != 1 {
					t.Fatal("session without saved workflow gained a checklist")
				}
				return
			}
			if m.workflow == nil || m.blocks[len(m.blocks)-1] != m.workflow {
				t.Fatal("saved checklist not rendered after the restored transcript")
			}
			if got := (workflow.State{Title: m.workflow.title, Items: m.workflow.items}); !reflect.DeepEqual(got, *tc.state) {
				t.Fatalf("restored workflow = %#v, want %#v", got, *tc.state)
			}
			for _, text := range []string{saved.Title, "Inspect changes", "Unit suite", "Timed out"} {
				if !strings.Contains(renderBlocks(m), text) {
					t.Fatalf("restored checklist did not render %q", text)
				}
			}
			m.handleWorkflowEvent(workflow.Event{Action: "complete", ID: "b", Detail: "Passed"})
			if saved.Items[1].Status != workflow.Running || snapshot == nil || snapshot.Items[1].Detail != "Passed" {
				t.Fatalf("restored state or snapshot drifted: saved %#v, snapshot %#v", saved.Items[1], snapshot)
			}
			prior := snapshot
			m.handleWorkflowEvent(workflow.Event{Action: "start", ID: "c"})
			m.noteWorkflowActivity("Reading result")
			if prior.Items[2].Status != workflow.Pending || snapshot.Items[2].Detail != "Reading result" {
				t.Fatalf("snapshots share mutable state: prior %#v, current %#v", prior, snapshot)
			}
			m.handleWorkflowEvent(workflow.Event{Action: "clear"})
			if snapshot != nil || m.workflow != nil {
				t.Fatal("workflow clear did not publish an absent checklist")
			}
		})
	}
}
