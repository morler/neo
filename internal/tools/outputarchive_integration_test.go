package tools

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/owainlewis/neo/internal/tools/outputarchive"
)

var archivePathPattern = regexp.MustCompile(`Full output saved to (/[^[:space:]]+/[a-f0-9]{64})`)

func archivedOutput(t *testing.T, marker string) string {
	t.Helper()
	m := archivePathPattern.FindStringSubmatch(marker)
	if len(m) != 2 {
		t.Fatalf("marker has no archive path: %q", marker)
	}
	b, err := os.ReadFile(m[1])
	if err != nil {
		t.Fatalf("read archived output: %v", err)
	}
	return string(b)
}

func TestBashTruncationArchivesFullOutput(t *testing.T) {
	dir := t.TempDir()
	archive := outputarchive.New(dir)
	tool := Bash{Timeout: 5 * time.Second, Archive: archive}
	// One long line puts the unique middle outside both head and tail windows.
	payload := strings.Repeat("A", MaxBashOutputBytes+8192)
	out, err := tool.Run(context.Background(), map[string]any{
		"command": "printf '%s\\nMIDDLE-MARKER\\n' '" + payload + "'",
	})
	if err != nil {
		t.Fatalf("Bash.Run: %v", err)
	}
	if len(out) > MaxBashOutputBytes {
		t.Fatalf("output %d bytes exceeds cap", len(out))
	}
	if !strings.Contains(out, "Full output saved to") {
		t.Fatalf("marker missing archive path: %q", out[len(out)-300:])
	}
	full := archivedOutput(t, out)
	if !strings.Contains(full, "MIDDLE-MARKER") {
		t.Fatal("archived output is missing the omitted middle")
	}
	if len(full) < len(payload) {
		t.Fatalf("archived output %d bytes, want at least %d", len(full), len(payload))
	}
}

func TestBashShortOutputUnchangedWithoutArchive(t *testing.T) {
	want := "hello"
	got, err := (Bash{}).Run(context.Background(), map[string]any{"command": "printf hello"})
	if err != nil {
		t.Fatalf("Bash.Run: %v", err)
	}
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestScriptLimitOutputArchivesFullResult(t *testing.T) {
	dir := t.TempDir()
	archive := outputarchive.New(dir)
	s := NewScript(nil)
	s.Archive = archive
	payload := strings.Repeat("B", MaxOutputBytes+4096) + "\nSCRIPT-MIDDLE\n"
	got, err := s.limitOutput(payload)
	if err != nil {
		t.Fatalf("limitOutput: %v", err)
	}
	if len(got) > MaxOutputBytes {
		t.Fatalf("output %d bytes exceeds cap", len(got))
	}
	if !strings.Contains(got, "Full output saved to") {
		t.Fatal("marker missing archive path")
	}
	full := archivedOutput(t, got)
	if !strings.Contains(full, "SCRIPT-MIDDLE") {
		t.Fatal("archived output is missing the omitted middle")
	}
	if len(full) != len(payload) {
		t.Fatalf("archived output %d bytes, want %d", len(full), len(payload))
	}
}

func TestScriptShortOutputUnchangedWithArchive(t *testing.T) {
	dir := t.TempDir()
	s := NewScript(nil)
	s.Archive = outputarchive.New(dir)
	want := "short result"
	got, err := s.limitOutput(want)
	if err != nil {
		t.Fatalf("limitOutput: %v", err)
	}
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("short output created %d archive entries", len(entries))
	}
}
