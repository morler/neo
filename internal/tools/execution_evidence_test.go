package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTurnEvidenceRecordsSuccessfulTools(t *testing.T) {
	for _, tc := range []struct {
		name         string
		tool         Tool
		input        map[string]any
		wantEvidence bool
		wantError    bool
	}{
		{name: "bash success", tool: Bash{}, input: map[string]any{"command": "exit 0"}, wantEvidence: true},
		{name: "bash nonzero", tool: Bash{}, input: map[string]any{"command": "exit 1"}, wantError: true},
		{name: "run success", input: map[string]any{"source": `run(["/bin/bash", "-c", "exit 0"])`}, wantEvidence: true},
		{name: "run nonzero", input: map[string]any{"source": `run(["/bin/bash", "-c", "exit 1"])`}},
		{name: "script result only", input: map[string]any{"source": `({code: 0})`}},
		{name: "run before script failure", input: map[string]any{"source": `run(["/bin/bash", "-c", "exit 0"]); throw new Error("later")`}, wantEvidence: true, wantError: true},
		{name: "scripted write", input: map[string]any{"source": `tools.write_file({path:"proof", content:"yes"})`}, wantEvidence: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := WithTurnEvidence(t.Context())
			tool := tc.tool
			if tool == nil {
				script := NewScript([]Tool{WriteFile{}})
				script.CodeMode = true
				script.CWD = t.TempDir()
				tool = script
			}
			out, err := tool.Run(ctx, tc.input)
			if (err != nil) != tc.wantError || HasTurnEvidence(ctx) != tc.wantEvidence {
				t.Fatalf("output %q, error %v, evidence %t; want error=%t, evidence=%t", out, err, HasTurnEvidence(ctx), tc.wantError, tc.wantEvidence)
			}
		})
	}
}

func TestTurnEvidenceIgnoresReadsAndFailedEdits(t *testing.T) {
	ctx := WithTurnEvidence(t.Context())
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (ReadFile{}).Run(ctx, map[string]any{"path": path}); err != nil || HasTurnEvidence(ctx) {
		t.Fatalf("read: error=%v, evidence=%t", err, HasTurnEvidence(ctx))
	}
	edit := EditFile{}
	input := map[string]any{"path": path, "old_string": "absent", "new_string": "new"}
	if _, err := edit.Run(ctx, input); err == nil || HasTurnEvidence(ctx) {
		t.Fatalf("failed edit: error=%v, evidence=%t", err, HasTurnEvidence(ctx))
	}
	input["old_string"] = "old"
	if _, err := edit.Run(ctx, input); err != nil || !HasTurnEvidence(ctx) {
		t.Fatalf("successful edit: error=%v, evidence=%t", err, HasTurnEvidence(ctx))
	}
}
