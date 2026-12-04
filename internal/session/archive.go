package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/owainlewis/neo/internal/atomicfile"
	"github.com/owainlewis/neo/internal/llm"
)

const (
	// archiveDirName is the private subtree of the sessions directory that holds
	// replaced transcript segments. It is outside the session index on purpose:
	// nothing that lists or searches sessions reads it.
	archiveDirName = "archive"
	// archiveVersion is the on-disk archive format. A reader that does not know
	// the version refuses the file instead of guessing at its shape.
	archiveVersion = 1
	archiveExt     = ".json"
	// maxArchiveIDLen keeps an id inside the file-name limit of common
	// filesystems once the extension is added.
	maxArchiveIDLen = 128
)

var (
	// ErrArchiveNotFound reports that a session has no archive under that id.
	ErrArchiveNotFound = errors.New("archive not found")
	// ErrArchiveConflict reports that the id already holds different messages.
	// The stored archive is left untouched.
	ErrArchiveConflict = errors.New("archive already exists with different content")
	// ErrArchiveCorrupt reports that a stored archive does not verify as the
	// archive it claims to be.
	ErrArchiveCorrupt = errors.New("archive does not verify")
)

// ArchiveRef locates one stored archive without loading its messages.
type ArchiveRef struct {
	SessionID string
	ID        string
	CreatedAt time.Time
	// Bytes is the size of the archive file on disk.
	Bytes int64
}

// Archive is one replaced transcript segment read back from disk.
type Archive struct {
	ArchiveRef
	Messages []llm.Message
}

// ArchiveWarning reports one file that could not be read while listing.
type ArchiveWarning struct {
	ID  string
	Err error
}

// archiveFile is the persisted record. Messages stay raw so the digest can be
// checked against the bytes on disk before anything is decoded into a message.
type archiveFile struct {
	Version   int             `json:"version"`
	SessionID string          `json:"session_id"`
	ID        string          `json:"id"`
	CreatedAt time.Time       `json:"created_at"`
	Digest    string          `json:"messages_sha256"`
	Messages  json.RawMessage `json:"messages"`
}

// WriteArchive stores messages as the archive archiveID of sessionID.
//
// The write is atomic and private: 0600 files under 0700 directories. An id is
// never reused for different content: writing the same messages again returns
// the stored ref without touching the file, different messages fail with
// ErrArchiveConflict, and a path that already holds something this layer cannot
// read is left alone. Nothing here sends an archive back to a model.
func (s *Store) WriteArchive(_ context.Context, sessionID, archiveID string, messages []llm.Message) (ArchiveRef, error) {
	path, err := s.archivePath(sessionID, archiveID)
	if err != nil {
		return ArchiveRef{}, err
	}
	if len(messages) == 0 {
		return ArchiveRef{}, fmt.Errorf("archive %s/%s: no messages to archive", sessionID, archiveID)
	}
	// The sessions directory keeps the 0755 convention Save uses; everything
	// below archive/ is private because it holds verbatim transcript segments.
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return ArchiveRef{}, fmt.Errorf("create sessions dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return ArchiveRef{}, fmt.Errorf("create archive dir for %s: %w", sessionID, err)
	}
	canonical, err := json.Marshal(messages)
	if err != nil {
		return ArchiveRef{}, fmt.Errorf("encode archive %s/%s: %w", sessionID, archiveID, err)
	}
	rec := archiveFile{
		Version:   archiveVersion,
		SessionID: sessionID,
		ID:        archiveID,
		CreatedAt: time.Now().UTC(),
		Digest:    sha256Hex(canonical),
		Messages:  canonical,
	}
	stored, size, err := readArchiveFile(path, sessionID, archiveID)
	switch {
	case err == nil && stored.Digest == rec.Digest:
		return refOf(stored, size), nil
	case err == nil:
		return ArchiveRef{}, fmt.Errorf("archive %s/%s: %w", sessionID, archiveID, ErrArchiveConflict)
	case errors.Is(err, os.ErrNotExist):
		// Nothing is stored under this id yet.
	default:
		return ArchiveRef{}, fmt.Errorf("archive %s/%s: refusing to replace a path that is not a readable archive: %w", sessionID, archiveID, err)
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return ArchiveRef{}, fmt.Errorf("encode archive %s/%s: %w", sessionID, archiveID, err)
	}
	b = append(b, '\n')
	if err := atomicfile.Write(path, b, 0o600, 0o700); err != nil {
		return ArchiveRef{}, fmt.Errorf("write archive %s/%s: %w", sessionID, archiveID, err)
	}
	return refOf(rec, int64(len(b))), nil
}

// LoadArchive reads one archive and verifies it before returning: the file must
// claim the requested location, carry a known format version, and hash to its
// recorded digest. A truncated, edited or moved file therefore fails with
// ErrArchiveCorrupt instead of returning altered history.
func (s *Store) LoadArchive(_ context.Context, sessionID, archiveID string) (*Archive, error) {
	path, err := s.archivePath(sessionID, archiveID)
	if err != nil {
		return nil, err
	}
	rec, size, err := readArchiveFile(path, sessionID, archiveID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("archive %s/%s: %w", sessionID, archiveID, ErrArchiveNotFound)
		}
		return nil, err
	}
	var messages []llm.Message
	if err := json.Unmarshal(rec.Messages, &messages); err != nil {
		return nil, fmt.Errorf("archive %s/%s: %w: decode messages: %v", sessionID, archiveID, ErrArchiveCorrupt, err)
	}
	if len(messages) == 0 {
		return nil, fmt.Errorf("archive %s/%s: %w: no messages", sessionID, archiveID, ErrArchiveCorrupt)
	}
	return &Archive{ArchiveRef: refOf(rec, size), Messages: messages}, nil
}

// ListArchives returns the refs stored for one session, oldest first, so
// repeated compactions read back in the order their segments were replaced. A
// file that does not verify is reported as a warning instead of hiding the
// archives that do. A session with no archive directory has no archives.
func (s *Store) ListArchives(_ context.Context, sessionID string) ([]ArchiveRef, []ArchiveWarning, error) {
	dir, err := s.archiveSessionDir(sessionID)
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("read archives of %s: %w", sessionID, err)
	}
	var refs []ArchiveRef
	var warnings []ArchiveWarning
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, archiveExt) {
			// Directories and the temp file an interrupted write leaves behind
			// are not archives.
			continue
		}
		id := strings.TrimSuffix(name, archiveExt)
		if !validPathID(id) {
			warnings = append(warnings, ArchiveWarning{ID: name, Err: fmt.Errorf("unexpected file in %s", dir)})
			continue
		}
		rec, size, err := readArchiveFile(filepath.Join(dir, name), sessionID, id)
		if err != nil {
			warnings = append(warnings, ArchiveWarning{ID: id, Err: err})
			continue
		}
		refs = append(refs, refOf(rec, size))
	}
	sort.Slice(refs, func(i, j int) bool {
		if !refs[i].CreatedAt.Equal(refs[j].CreatedAt) {
			return refs[i].CreatedAt.Before(refs[j].CreatedAt)
		}
		return refs[i].ID < refs[j].ID
	})
	return refs, warnings, nil
}

// readArchiveFile reads and verifies one archive file. Callers tell "nothing is
// stored here" from a verification failure with errors.Is.
func readArchiveFile(path, sessionID, archiveID string) (archiveFile, int64, error) {
	var rec archiveFile
	b, err := os.ReadFile(path)
	if err != nil {
		return rec, 0, err
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, 0, fmt.Errorf("%w: parse %s: %v", ErrArchiveCorrupt, path, err)
	}
	if rec.Version != archiveVersion {
		return rec, 0, fmt.Errorf("unsupported archive format version %d in %s", rec.Version, path)
	}
	if rec.SessionID != sessionID || rec.ID != archiveID {
		return rec, 0, fmt.Errorf("%w: %s records %s/%s", ErrArchiveCorrupt, path, rec.SessionID, rec.ID)
	}
	// The file is indented, so the messages are compacted back to the encoding
	// json.Marshal produced before they are hashed.
	var canonical bytes.Buffer
	if err := json.Compact(&canonical, rec.Messages); err != nil {
		return rec, 0, fmt.Errorf("%w: messages in %s: %v", ErrArchiveCorrupt, path, err)
	}
	if got := sha256Hex(canonical.Bytes()); got != rec.Digest {
		return rec, 0, fmt.Errorf("%w: messages in %s hash to %s, recorded %s", ErrArchiveCorrupt, path, got, rec.Digest)
	}
	return rec, int64(len(b)), nil
}

func (s *Store) archivePath(sessionID, archiveID string) (string, error) {
	dir, err := s.archiveSessionDir(sessionID)
	if err != nil {
		return "", err
	}
	if !validPathID(archiveID) {
		return "", fmt.Errorf("invalid archive id %q: use letters, digits, '-' or '_'", archiveID)
	}
	return filepath.Join(dir, archiveID+archiveExt), nil
}

func (s *Store) archiveSessionDir(sessionID string) (string, error) {
	if !validPathID(sessionID) {
		return "", fmt.Errorf("invalid session id %q for an archive: use letters, digits, '-' or '_'", sessionID)
	}
	return filepath.Join(s.dir, archiveDirName, sessionID), nil
}

// validPathID reports whether id is safe to use as one path element under the
// archive root. ASCII letters, digits, '-' and '_' only: that excludes path
// separators, "..", absolute paths and control characters, so external input
// cannot reach outside the archive directory.
func validPathID(id string) bool {
	if id == "" || len(id) > maxArchiveIDLen {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

func refOf(rec archiveFile, size int64) ArchiveRef {
	return ArchiveRef{SessionID: rec.SessionID, ID: rec.ID, CreatedAt: rec.CreatedAt, Bytes: size}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
