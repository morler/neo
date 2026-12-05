package main

import (
	"os"
	"testing"
)

// TestResultsMatchesReplay keeps the committed CSV tied to the current program
// and fixtures. A change to either must be reflected in the recorded results.
func TestResultsMatchesReplay(t *testing.T) {
	out := runReplay()
	want, err := os.ReadFile("results.csv")
	if err != nil {
		t.Fatalf("read results.csv: %v", err)
	}
	if string(out) != string(want) {
		t.Fatalf("results.csv is stale; regenerate with: go run . > results.csv\ngot:\n%s\nwant:\n%s", out, want)
	}
}

func TestNegativeControlsAreUnchanged(t *testing.T) {
	for _, f := range fixtures() {
		if f.name != "current-read" && f.name != "unknown-script-output" {
			continue
		}
		if eligibleBytes(f) != 0 {
			t.Fatalf("%s has eligible bytes", f.name)
		}
		raw, candidate := replay(f, "raw"), replay(f, "boundary")
		check(f, raw, candidate)
		for i := range raw {
			if !same(raw[i], candidate[i]) {
				t.Fatalf("%s: arm %d changed", f.name, i)
			}
		}
	}
}

func TestArchiveSeesOriginalBytes(t *testing.T) {
	for _, f := range fixtures() {
		raw, candidate := replay(f, "raw"), replay(f, "boundary")
		check(f, raw, candidate)
		if !same(raw[2], candidate[2]) && f.name != "edited-read" && f.name != "superseded-by-reread" && f.name != "long-chain-current" {
			t.Fatalf("%s: unexpected summary change", f.name)
		}
	}
}
