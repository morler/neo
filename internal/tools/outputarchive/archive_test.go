package outputarchive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveDeduplicatesAndVerifies(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	if !s.Enabled() {
		t.Fatal("store with a directory must be enabled")
	}
	payload := []byte(strings.Repeat("x", 4096))
	first, size, err := s.Save(payload)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	second, _, err := s.Save(payload)
	if err != nil {
		t.Fatalf("second Save: %v", err)
	}
	if first != second {
		t.Fatalf("paths differ: %q vs %q", first, second)
	}
	entries, err := os.ReadDir(filepath.Join(dir, dirName))
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	info, err := os.Stat(first)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != filePerm {
		t.Fatalf("perm = %o, want %o", info.Mode().Perm(), filePerm)
	}
	stored, err := os.ReadFile(first)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(stored) != string(payload) {
		t.Fatal("stored bytes differ from the payload")
	}
}

func TestSaveReplacesCorruptFile(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	payload := []byte(strings.Repeat("abc", 100))
	archivePath, _, err := s.Save(payload)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := os.WriteFile(archivePath, []byte("short"), filePerm); err != nil {
		t.Fatalf("corrupt: %v", err)
	}
	again, _, err := s.Save(payload)
	if err != nil {
		t.Fatalf("Save after corruption: %v", err)
	}
	if again != archivePath {
		t.Fatalf("path = %q, want %q", again, archivePath)
	}
	stored, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(stored) != string(payload) {
		t.Fatal("corrupt file was not replaced")
	}
}

func TestDisabledStore(t *testing.T) {
	s := New("   ")
	if s.Enabled() {
		t.Fatal("blank directory must disable the store")
	}
	if _, _, err := s.Save([]byte("x")); err == nil {
		t.Fatal("Save on a disabled store must fail")
	}
}

func TestShortID(t *testing.T) {
	if !ShortID("0123456789abcdef") {
		t.Fatal("a full digest must be a short id")
	}
	for _, id := range []string{"", "../x", "zz", strings.Repeat("a", maxIDLength+1)} {
		if ShortID(id) {
			t.Fatalf("ShortID(%q) must be false", id)
		}
	}
}

func TestMarkerNamesPath(t *testing.T) {
	got := Marker("/tmp/output", 4096, 100, 1024, 25, "first")
	for _, want := range []string{"4096 bytes across 100 lines", "/tmp/output", "offset/limit"} {
		if !strings.Contains(got, want) {
			t.Fatalf("marker %q does not contain %q", got, want)
		}
	}
}
