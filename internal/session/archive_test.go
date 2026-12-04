package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/owainlewis/neo/internal/llm"
)

// segment returns a transcript segment that exercises what an archive has to
// preserve: roles and their order, exact text, tool call ids, tool results
// paired to those ids, images, opaque provider data, and visible prompt text.
func segment(marker string) []llm.Message {
	return []llm.Message{
		{
			Role:        llm.RoleUser,
			DisplayText: "/review " + marker,
			Content: []llm.ContentBlock{
				{Type: "text", Text: "  keep  the  spacing\nand <tags> & \"quotes\"\t中文 \u2028  "},
				{Type: "image", Source: &llm.ImageSource{Type: "base64", MediaType: "image/png", Data: "aGVsbG8="}},
			},
		},
		{
			Role: llm.RoleAssistant,
			Content: []llm.ContentBlock{
				{Type: "text", Text: "checking " + marker},
				{
					Type:  "tool_use",
					ID:    "call_" + marker,
					Name:  "read_file",
					Input: map[string]any{"path": "internal/session/session.go", "limit": float64(20)},
					Raw:   json.RawMessage(`{"thoughtSignature":"sig-` + marker + `"}`),
				},
				{Type: "tool_use", ID: "call_b_" + marker, Name: "bash", Input: map[string]any{}},
			},
		},
		{
			Role: llm.RoleUser,
			Content: []llm.ContentBlock{
				{Type: "tool_result", ToolUseID: "call_" + marker, Content: "package session\n"},
				{Type: "tool_result", ToolUseID: "call_b_" + marker, Content: "exit status 1", IsError: true},
			},
		},
		{
			Role:    llm.RoleAssistant,
			Content: []llm.ContentBlock{{Type: "text", Text: "done " + marker}},
		},
	}
}

// canonical returns a comparable form of messages. An archive round trip
// preserves roles, order, text, call ids, tool results, images and opaque
// provider data, but JSON encoding normalizes two things it cannot avoid:
// an opaque raw block comes back re-indented, and an empty tool input map
// comes back as nil because the field is omitted when empty. Everything else
// is compared as stored.
func canonical(messages []llm.Message) []llm.Message {
	out := make([]llm.Message, len(messages))
	for i, msg := range messages {
		out[i] = msg
		out[i].Content = make([]llm.ContentBlock, len(msg.Content))
		for j, block := range msg.Content {
			out[i].Content[j] = block
			if len(block.Input) == 0 {
				out[i].Content[j].Input = nil
			}
			if len(block.Raw) > 0 {
				var compact bytes.Buffer
				if err := json.Compact(&compact, block.Raw); err == nil {
					out[i].Content[j].Raw = compact.Bytes()
				}
			}
		}
	}
	return out
}

func roles(messages []llm.Message) []llm.Role {
	out := make([]llm.Role, 0, len(messages))
	for _, msg := range messages {
		out = append(out, msg.Role)
	}
	return out
}

func archiveIDs(refs []ArchiveRef) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		out = append(out, ref.ID)
	}
	return out
}

func warningIDs(warnings []ArchiveWarning) []string {
	out := make([]string, 0, len(warnings))
	for _, warning := range warnings {
		out = append(out, warning.ID)
	}
	sort.Strings(out)
	return out
}

// tree lists every path under root so a test can prove nothing else appeared.
func tree(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(paths)
	return paths
}

func TestArchiveRoundTripPreservesMessages(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	want := segment("alpha")

	ref, err := store.WriteArchive(ctx, "sess_a", "arch_1", want)
	if err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	if ref.SessionID != "sess_a" || ref.ID != "arch_1" || ref.CreatedAt.IsZero() || ref.Bytes <= 0 {
		t.Fatalf("ref = %+v", ref)
	}

	got, err := store.LoadArchive(ctx, "sess_a", "arch_1")
	if err != nil {
		t.Fatalf("LoadArchive: %v", err)
	}
	if !reflect.DeepEqual(canonical(got.Messages), canonical(want)) {
		t.Fatalf("messages changed:\n got %#v\nwant %#v", got.Messages, want)
	}
	if got.ArchiveRef != ref {
		t.Fatalf("loaded ref = %+v, want %+v", got.ArchiveRef, ref)
	}

	if gotRoles := roles(got.Messages); !reflect.DeepEqual(gotRoles, []llm.Role{llm.RoleUser, llm.RoleAssistant, llm.RoleUser, llm.RoleAssistant}) {
		t.Fatalf("roles = %v", gotRoles)
	}
	user := got.Messages[0]
	if user.Content[0].Text != want[0].Content[0].Text {
		t.Fatalf("user text = %q, want %q", user.Content[0].Text, want[0].Content[0].Text)
	}
	if user.DisplayText != "/review alpha" {
		t.Fatalf("display text = %q", user.DisplayText)
	}
	if src := user.Content[1].Source; src == nil || src.MediaType != "image/png" || src.Data != "aGVsbG8=" {
		t.Fatalf("image source = %+v", src)
	}
	use := got.Messages[1].Content[1]
	if use.Type != "tool_use" || use.ID != "call_alpha" || use.Name != "read_file" {
		t.Fatalf("tool call = %+v", use)
	}
	if use.Input["path"] != "internal/session/session.go" || use.Input["limit"] != float64(20) {
		t.Fatalf("tool input = %#v", use.Input)
	}
	var raw bytes.Buffer
	if err := json.Compact(&raw, use.Raw); err != nil {
		t.Fatalf("compact opaque block: %v", err)
	}
	if raw.String() != `{"thoughtSignature":"sig-alpha"}` {
		t.Fatalf("opaque block = %s", use.Raw)
	}
	results := got.Messages[2].Content
	if results[0].ToolUseID != "call_alpha" || results[0].Content != "package session\n" || results[0].IsError {
		t.Fatalf("first tool result = %+v", results[0])
	}
	if results[1].ToolUseID != "call_b_alpha" || results[1].Content != "exit status 1" || !results[1].IsError {
		t.Fatalf("second tool result = %+v", results[1])
	}
}

func TestArchiveFilesAndDirectoriesArePrivate(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("perm")); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	path, err := store.archivePath("sess_a", "arch_1")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat archive: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("archive mode = %v, want 0600", got)
	}
	for _, dir := range []string{filepath.Join(store.Dir(), archiveDirName), filepath.Dir(path)} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if got := info.Mode().Perm(); got != 0o700 {
			t.Fatalf("%s mode = %v, want 0700", dir, got)
		}
	}
}

func TestWriteArchiveWithSameContentIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	first, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha"))
	if err != nil {
		t.Fatalf("first WriteArchive: %v", err)
	}
	path, err := store.archivePath("sess_a", "arch_1")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}

	second, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha"))
	if err != nil {
		t.Fatalf("second WriteArchive: %v", err)
	}
	if second != first {
		t.Fatalf("second ref = %+v, want %+v", second, first)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("re-read archive: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("rewriting the same content changed the stored file")
	}
}

func TestWriteArchiveWithDifferentContentDoesNotOverwrite(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	original := segment("alpha")
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", original); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	path, err := store.archivePath("sess_a", "arch_1")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}

	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("beta")); !errors.Is(err, ErrArchiveConflict) {
		t.Fatalf("conflicting write error = %v, want ErrArchiveConflict", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("re-read archive: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a conflicting write changed the stored file")
	}
	got, err := store.LoadArchive(ctx, "sess_a", "arch_1")
	if err != nil {
		t.Fatalf("LoadArchive: %v", err)
	}
	if !reflect.DeepEqual(canonical(got.Messages), canonical(original)) {
		t.Fatal("the stored archive no longer holds the first segment")
	}
}

func TestArchiveIDsCannotEscapeTheArchiveDirectory(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	store := NewStore(filepath.Join(base, "sessions"))
	if _, err := store.WriteArchive(ctx, "sess_ok", "arch_ok", segment("ok")); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	want := tree(t, base)

	hostile := []string{
		"..", ".", "../evil", "a/b", `a\b`, "/abs", "", " ", "a b", "a.b", "arch_ok.json",
		"a\x00b", "会话", strings.Repeat("a", maxArchiveIDLen+1),
	}
	calls := []struct {
		name string
		call func(id string) error
	}{
		{"write with session id", func(id string) error {
			_, err := store.WriteArchive(ctx, id, "arch_x", segment("x"))
			return err
		}},
		{"write with archive id", func(id string) error {
			_, err := store.WriteArchive(ctx, "sess_ok", id, segment("x"))
			return err
		}},
		{"load with session id", func(id string) error {
			_, err := store.LoadArchive(ctx, id, "arch_x")
			return err
		}},
		{"load with archive id", func(id string) error {
			_, err := store.LoadArchive(ctx, "sess_ok", id)
			return err
		}},
		{"list", func(id string) error {
			_, _, err := store.ListArchives(ctx, id)
			return err
		}},
	}
	for _, id := range hostile {
		for _, call := range calls {
			if err := call.call(id); err == nil {
				t.Fatalf("%s(%q) succeeded, want an error", call.name, id)
			}
		}
	}

	if got := tree(t, base); !reflect.DeepEqual(got, want) {
		t.Fatalf("the archive tree changed:\n got %v\nwant %v", got, want)
	}
}

func TestLoadArchiveRejectsATamperedFile(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	want := segment("alpha")
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", want); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	path, err := store.archivePath("sess_a", "arch_1")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}

	mutations := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"edited text", func(b []byte) []byte {
			return bytes.Replace(b, []byte("done alpha"), []byte("done ALPHA"), 1)
		}},
		{"edited digest", func(b []byte) []byte {
			return bytes.Replace(b, []byte(`"messages_sha256": "`), []byte(`"messages_sha256": "0`), 1)
		}},
		{"truncated", func(b []byte) []byte {
			return b[:len(b)/2]
		}},
		{"not json", func(_ []byte) []byte {
			return []byte("{not json")
		}},
	}
	for _, mutation := range mutations {
		if err := os.WriteFile(path, mutation.mutate(good), 0o600); err != nil {
			t.Fatalf("%s: write tampered file: %v", mutation.name, err)
		}
		if _, err := store.LoadArchive(ctx, "sess_a", "arch_1"); !errors.Is(err, ErrArchiveCorrupt) {
			t.Fatalf("%s: LoadArchive error = %v, want ErrArchiveCorrupt", mutation.name, err)
		}
	}

	// A file that verifies but sits under another id is not the archive the
	// caller asked for.
	moved, err := store.archivePath("sess_a", "arch_2")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatalf("restore archive: %v", err)
	}
	if err := os.Rename(path, moved); err != nil {
		t.Fatalf("move archive: %v", err)
	}
	if _, err := store.LoadArchive(ctx, "sess_a", "arch_2"); !errors.Is(err, ErrArchiveCorrupt) {
		t.Fatalf("moved archive error = %v, want ErrArchiveCorrupt", err)
	}
	if _, err := store.LoadArchive(ctx, "sess_a", "arch_1"); !errors.Is(err, ErrArchiveNotFound) {
		t.Fatalf("missing archive error = %v, want ErrArchiveNotFound", err)
	}
}

func TestLoadArchiveRejectsAnUnknownFormatVersion(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha")); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	path, err := store.archivePath("sess_a", "arch_1")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	future := bytes.Replace(good, []byte(`"version": 1`), []byte(`"version": 2`), 1)
	if bytes.Equal(future, good) {
		t.Fatal("the stored archive does not record its version")
	}
	if err := os.WriteFile(path, future, 0o600); err != nil {
		t.Fatalf("write future archive: %v", err)
	}

	if _, err := store.LoadArchive(ctx, "sess_a", "arch_1"); err == nil || !strings.Contains(err.Error(), "version") {
		t.Fatalf("LoadArchive error = %v, want an unsupported version error", err)
	}
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha")); err == nil {
		t.Fatal("WriteArchive replaced an archive it cannot read")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("re-read archive: %v", err)
	}
	if !bytes.Equal(future, after) {
		t.Fatal("the unreadable archive was replaced")
	}
}

func TestListArchivesFindsEveryWriteOfASession(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	for _, id := range []string{"arch_3", "arch_1", "arch_2"} {
		if _, err := store.WriteArchive(ctx, "sess_a", id, segment(id)); err != nil {
			t.Fatalf("WriteArchive %s: %v", id, err)
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := store.WriteArchive(ctx, "sess_b", "arch_1", segment("other")); err != nil {
		t.Fatalf("WriteArchive for the second session: %v", err)
	}

	refs, warnings, err := store.ListArchives(ctx, "sess_a")
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %#v", warnings)
	}
	if got := archiveIDs(refs); !reflect.DeepEqual(got, []string{"arch_3", "arch_1", "arch_2"}) {
		t.Fatalf("refs = %v, want creation order", got)
	}
	for _, ref := range refs {
		if ref.SessionID != "sess_a" || ref.Bytes <= 0 {
			t.Fatalf("ref = %+v", ref)
		}
		got, err := store.LoadArchive(ctx, ref.SessionID, ref.ID)
		if err != nil {
			t.Fatalf("LoadArchive %s: %v", ref.ID, err)
		}
		if !reflect.DeepEqual(canonical(got.Messages), canonical(segment(ref.ID))) {
			t.Fatalf("archive %s holds the wrong segment", ref.ID)
		}
	}

	otherRefs, warnings, err := store.ListArchives(ctx, "sess_b")
	if err != nil {
		t.Fatalf("ListArchives for the second session: %v", err)
	}
	if len(warnings) != 0 || len(otherRefs) != 1 || otherRefs[0].ID != "arch_1" {
		t.Fatalf("second session refs = %#v, warnings = %#v", otherRefs, warnings)
	}
	got, err := store.LoadArchive(ctx, "sess_b", "arch_1")
	if err != nil {
		t.Fatalf("LoadArchive for the second session: %v", err)
	}
	if !reflect.DeepEqual(canonical(got.Messages), canonical(segment("other"))) {
		t.Fatal("the same archive id in another session was overwritten")
	}
}

func TestArchivesStayOutOfTheSessionIndex(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	sess, err := store.Create(ctx, Metadata{CWD: "/repo", Model: "test"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	sess.Messages = []llm.Message{{
		Role:    llm.RoleUser,
		Content: []llm.ContentBlock{{Type: "text", Text: "needle in the session"}},
	}}
	if err := store.Save(ctx, sess); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := store.WriteArchive(ctx, sess.Metadata.ID, "arch_1", segment("needle")); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}

	items, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != 1 || items[0].ID != sess.Metadata.ID {
		t.Fatalf("List = %#v", items)
	}
	results, warnings, err := store.Search(ctx, "needle")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %#v", warnings)
	}
	if len(results) != 1 || results[0].Metadata.ID != sess.Metadata.ID {
		t.Fatalf("Search matched something other than the session: %#v", results)
	}

	path, err := store.archivePath(sess.Metadata.ID, "arch_1")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	if err := store.Save(ctx, sess); err != nil {
		t.Fatalf("Save again: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("re-read archive: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("saving the session changed its archive")
	}
}

func TestArchivesAbsentForOlderSessions(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	if err := os.MkdirAll(store.Dir(), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	const body = `{
  "metadata": {
    "id": "sess_old",
    "cwd": "/repo",
    "model": "test",
    "created_at": "2026-01-01T00:00:00Z",
    "updated_at": "2026-01-01T00:00:00Z"
  },
  "messages": [
    {"role": "user", "content": [{"type": "text", "text": "hello"}]}
  ]
}`
	if err := os.WriteFile(store.sessionPath("sess_old"), []byte(body), 0o600); err != nil {
		t.Fatalf("write old session: %v", err)
	}

	loaded, err := store.Load(ctx, "sess_old")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded.Messages) != 1 || loaded.Messages[0].Content[0].Text != "hello" {
		t.Fatalf("messages = %#v", loaded.Messages)
	}
	refs, warnings, err := store.ListArchives(ctx, "sess_old")
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if len(refs) != 0 || len(warnings) != 0 {
		t.Fatalf("refs = %#v, warnings = %#v", refs, warnings)
	}
	if _, err := store.LoadArchive(ctx, "sess_old", "arch_1"); !errors.Is(err, ErrArchiveNotFound) {
		t.Fatalf("LoadArchive error = %v, want ErrArchiveNotFound", err)
	}
	if _, err := os.Stat(filepath.Join(store.Dir(), archiveDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading an old session created %s", archiveDirName)
	}
}

func TestWriteArchiveFailsWhenTheDirectoryIsBlocked(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	blocked := filepath.Join(store.Dir(), archiveDirName, "sess_a")
	if err := os.MkdirAll(filepath.Dir(blocked), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}

	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha")); err == nil {
		t.Fatal("WriteArchive succeeded with a file where the archive directory belongs")
	}
	want := []string{".", archiveDirName, filepath.Join(archiveDirName, "sess_a")}
	if got := tree(t, store.Dir()); !reflect.DeepEqual(got, want) {
		t.Fatalf("tree = %v, want %v", got, want)
	}
	b, err := os.ReadFile(blocked)
	if err != nil {
		t.Fatalf("read blocker: %v", err)
	}
	if string(b) != "not a directory" {
		t.Fatalf("the blocking file changed to %q", b)
	}
}

func TestWriteArchiveFailsOnAnUnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	ctx := context.Background()
	store := NewStore(t.TempDir())
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha")); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	dir := filepath.Join(store.Dir(), archiveDirName, "sess_a")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if _, err := store.WriteArchive(ctx, "sess_a", "arch_2", segment("beta")); err == nil {
		t.Fatal("WriteArchive succeeded in a read-only archive directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read archive dir: %v", err)
	}
	if got := len(entries); got != 1 {
		t.Fatalf("archive dir holds %d entries, want only the first archive", got)
	}
}

func TestWriteArchiveRefusesToReplaceAnUnreadableFile(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha")); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	path, err := store.archivePath("sess_a", "arch_1")
	if err != nil {
		t.Fatalf("archivePath: %v", err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write unreadable file: %v", err)
	}

	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha")); err == nil {
		t.Fatal("WriteArchive replaced a file it cannot read")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("re-read file: %v", err)
	}
	if string(b) != "{not json" {
		t.Fatalf("the unreadable file was replaced with %q", b)
	}
}

func TestWriteArchiveRejectsAnEmptySegment(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	for name, messages := range map[string][]llm.Message{"nil": nil, "empty": {}} {
		if _, err := store.WriteArchive(ctx, "sess_a", "arch_"+name, messages); err == nil {
			t.Fatalf("the %s segment was archived", name)
		}
	}
	if _, err := os.Stat(filepath.Join(store.Dir(), archiveDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an empty segment created %s", archiveDirName)
	}
}

func TestListArchivesReportsUnreadableFiles(t *testing.T) {
	ctx := context.Background()
	store := NewStore(t.TempDir())
	if _, err := store.WriteArchive(ctx, "sess_a", "arch_1", segment("alpha")); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}
	dir := filepath.Join(store.Dir(), archiveDirName, "sess_a")
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte(`{"version": 1`), 0o600); err != nil {
		t.Fatalf("write broken archive: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "not an id.json"), []byte("{}"), 0o600); err != nil {
		t.Fatalf("write stray file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".tmp-leftover"), []byte("partial"), 0o600); err != nil {
		t.Fatalf("write temp leftover: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "nested.json"), 0o700); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	refs, warnings, err := store.ListArchives(ctx, "sess_a")
	if err != nil {
		t.Fatalf("ListArchives: %v", err)
	}
	if got := archiveIDs(refs); !reflect.DeepEqual(got, []string{"arch_1"}) {
		t.Fatalf("refs = %v, want only the archive that verifies", got)
	}
	if got := warningIDs(warnings); !reflect.DeepEqual(got, []string{"broken", "not an id.json"}) {
		t.Fatalf("warnings = %v", got)
	}
	if _, err := store.LoadArchive(ctx, "sess_a", "broken"); !errors.Is(err, ErrArchiveCorrupt) {
		t.Fatalf("LoadArchive error = %v, want ErrArchiveCorrupt", err)
	}
}
