// Package outputarchive stores tool output that is too large to keep inline.
//
// A truncated result is only safe to summarize when the omitted bytes still
// have an address. This package writes the complete output under a session's
// private directory and returns a marker that names that address. It is not a
// token-reduction layer: it runs at the tool's output boundary, after the work
// has happened, and never changes a request that was already sent.
package outputarchive

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/owainlewis/neo/internal/atomicfile"
)

const (
	dirName     = "tool-outputs"
	filePerm    = 0o600
	dirPerm     = 0o700
	maxIDLength = 128
)

// Store writes oversized tool output to a private directory. The zero value is
// disabled: a caller that has no session directory keeps the old behaviour of
// dropping the omitted bytes and telling the model to rerun the command.
type Store struct {
	dir string
}

// New returns a Store rooted at dir. An empty root disables archiving.
func New(dir string) Store { return Store{dir: strings.TrimSpace(dir)} }

// Enabled reports whether this Store can write an archive.
func (s Store) Enabled() bool { return s.dir != "" }

// Save writes content once, keyed by its SHA-256, and returns its path and the
// number of bytes written. Identical payloads share one file, so repeated
// copies of the same output do not each cost a write. The digest is verified
// before an existing file is reused: a corrupt or truncated file is replaced.
//
// The name is a digest of the content, not of the tool call, so the archive
// cannot be used to probe whether a particular command ran.
func (s Store) Save(content []byte) (string, int64, error) {
	if !s.Enabled() {
		return "", 0, fmt.Errorf("output archive: no session directory")
	}
	sum := sha256.Sum256(content)
	id := hex.EncodeToString(sum[:])
	path := filepath.Join(s.dir, dirName, id)
	if info, err := os.Stat(path); err == nil {
		if info.Size() == int64(len(content)) {
			stored, readErr := os.ReadFile(path)
			if readErr == nil && sha256.Sum256(stored) == sum {
				return path, info.Size(), nil
			}
		}
	} else if !os.IsNotExist(err) {
		return "", 0, fmt.Errorf("output archive: stat %s: %w", path, err)
	}
	if err := atomicfile.Write(path, content, filePerm, dirPerm); err != nil {
		return "", 0, fmt.Errorf("output archive: write %s: %w", path, err)
	}
	return path, int64(len(content)), nil
}

// Marker renders the recovery note appended to a truncated preview. The path
// is always the last field so a reader can copy it without trailing text.
func Marker(path string, originalBytes, originalLines, shownBytes, shownLines int, label string) string {
	return fmt.Sprintf("\n\n[tool output truncated: original %d bytes across %d lines; showing %s %d bytes across %d lines. "+
		"Full output saved to %s. Read that file with offset/limit only if the preview is insufficient.]\n\n",
		originalBytes, originalLines, label, shownBytes, shownLines, path)
}

// ShortID keeps an archive id safe as one path element. It is not used for
// naming today; the check documents the invariant Save relies on.
func ShortID(id string) bool {
	return id != "" && len(id) <= maxIDLength && strings.IndexFunc(id, func(r rune) bool {
		return (r < 'a' || r > 'f') && (r < '0' || r > '9')
	}) < 0
}
