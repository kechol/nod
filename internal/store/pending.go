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

	"github.com/kechol/nod/internal/shell"
)

const pendingDir = "pending"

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
// there is taken out and returned so that the caller can close it.
func (d *Dir) PutPending(sessionID, hash string, p *Pending) (replaced *Pending, err error) {
	path, err := d.pendingPath(sessionID, hash)
	if err != nil {
		return nil, err
	}
	replaced, err = d.TakePending(sessionID, hash)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return replaced, err
	}
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return replaced, err
	}
	return replaced, WriteFileAtomic(path, b)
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
	if err != nil {
		return nil, err
	}
	var p Pending
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("decode pending %s: %w", filepath.Base(path), err)
	}
	return &p, nil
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
