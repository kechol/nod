package store

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kechol/nod/internal/shell"
)

const pendingDir = "pending"

// ErrUnreadablePending marks a pending file that does not decode.
var ErrUnreadablePending = errors.New("unreadable pending")

// Pending is kept for a request that fell through until its outcome is
// settled (spec §7.1).
type Pending struct {
	RequestID string       `json:"request_id"`
	TS        string       `json:"ts"`
	AgentID   *string      `json:"agent_id"`
	ToolName  string       `json:"tool_name"`
	Units     []shell.Unit `json:"units"`
	Reason    string       `json:"reason"`
	// Command is what the call runs, as a card example would show it.
	Command string `json:"command,omitempty"`
	// Keys are the keys an outcome of the request is attributed to.
	Keys []string `json:"keys,omitempty"`
	// Context is the latest user message at request time.
	Context string `json:"context,omitempty"`
	// ToolInput is the request's tool_input, for matching the call in the
	// transcript at Stop.
	ToolInput json.RawMessage `json:"tool_input,omitempty"`
}

// PendingEntry is one stored pending with where it lives. Pending is nil
// when the file does not decode; ModTime then dates it.
type PendingEntry struct {
	SessionID string
	Hash      string
	Pending   *Pending
	ModTime   time.Time
}

// ListPending returns the pending of one session, or of every session when
// sessionID is empty. A file that does not decode is listed with a nil
// Pending, so that it can still expire (D-075).
func (d *Dir) ListPending(sessionID string) ([]PendingEntry, error) {
	pattern := d.Path(pendingDir, "*", "*.json")
	if sessionID != "" {
		if err := validSessionID(sessionID); err != nil {
			return nil, err
		}
		pattern = d.Path(pendingDir, sessionID, "*.json")
	}
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var out []PendingEntry
	for _, f := range files {
		// A file that is gone was taken by another hook meanwhile.
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		e := PendingEntry{SessionID: filepath.Base(filepath.Dir(f)), Hash: strings.TrimSuffix(filepath.Base(f), ".json"), ModTime: info.ModTime()}
		var p Pending
		if json.Unmarshal(b, &p) == nil {
			e.Pending = &p
		}
		out = append(out, e)
	}
	return out, nil
}

// CanonicalJSON re-encodes raw with object keys sorted, no insignificant
// whitespace and numbers kept as written.
func CanonicalJSON(raw json.RawMessage) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data after JSON value")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// InputHash is sha256(tool_name + "\n" + canonical tool_input) in hex. A
// missing tool_input hashes as null.
func InputHash(toolName string, toolInput json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(toolInput)) == 0 {
		toolInput = json.RawMessage("null")
	}
	canon, err := CanonicalJSON(toolInput)
	if err != nil {
		return "", fmt.Errorf("normalize tool_input: %w", err)
	}
	h := sha256.New()
	h.Write([]byte(toolName))
	h.Write([]byte("\n"))
	h.Write(canon)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validSessionID(s string) error {
	if s == "" || s == "." || s == ".." || len(s) > 200 {
		return fmt.Errorf("unusable session_id %q", s)
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'
		if !ok {
			return fmt.Errorf("unusable session_id %q", s)
		}
	}
	return nil
}

func (d *Dir) pendingPath(sessionID, hash string) (string, error) {
	if err := validSessionID(sessionID); err != nil {
		return "", err
	}
	if len(hash) != sha256.Size*2 || strings.Trim(hash, "0123456789abcdef") != "" {
		return "", fmt.Errorf("invalid pending hash %q", hash)
	}
	return d.Path(pendingDir, sessionID, hash+".json"), nil
}

// PutPending stores p under the session and hash. A pending already stored
// there is taken out and returned so that the caller can close it. One that
// does not decode is discarded and p is still stored; the returned error
// then reports the discarded file (D-075).
func (d *Dir) PutPending(sessionID, hash string, p *Pending) (replaced *Pending, err error) {
	path, err := d.pendingPath(sessionID, hash)
	if err != nil {
		return nil, err
	}
	replaced, err = d.TakePending(sessionID, hash)
	var discarded error
	if errors.Is(err, ErrUnreadablePending) {
		discarded, err = err, nil
	}
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return replaced, errors.Join(discarded, err)
	}
	// TakePending in another hook may remove the session directory between
	// creating it and writing into it; one more try covers that.
	for range 2 {
		if err = os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
			break
		}
		if err = WriteFileAtomic(path, b); !errors.Is(err, fs.ErrNotExist) {
			break
		}
	}
	return replaced, errors.Join(discarded, err)
}

// TakePending removes and returns the pending under the session and hash, or
// nil if there is none. Claiming by rename means two concurrent callers never
// both receive the same pending.
func (d *Dir) TakePending(sessionID, hash string) (*Pending, error) {
	path, err := d.pendingPath(sessionID, hash)
	if err != nil {
		return nil, err
	}
	claimed := path + ".taken-" + randomSuffix()
	if err := os.Rename(path, claimed); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	b, err := os.ReadFile(claimed)
	os.Remove(claimed)
	// The session directory goes with its last pending; removing a directory
	// that still holds one fails.
	os.Remove(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	var p Pending
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%w %s/%s discarded: %v", ErrUnreadablePending, sessionID, filepath.Base(path), err)
	}
	return &p, nil
}

// RemoveEmptyPendingDirs removes the session directories under pending/ that
// hold no pending.
func (d *Dir) RemoveEmptyPendingDirs() error {
	entries, err := os.ReadDir(d.Path(pendingDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			// Fails, as it should, for a directory that is not empty.
			os.Remove(d.Path(pendingDir, e.Name()))
		}
	}
	return nil
}

// WriteFileAtomic writes data to a temporary file next to path with 0600 and
// renames it into place.
func WriteFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(filePerm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func randomSuffix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}
