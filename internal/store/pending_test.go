package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCanonicalJSON(t *testing.T) {
	cases := map[string]string{
		`{"b":1,"a":{"d":[3,{"z":1,"y":2}],"c":"x"}}`: `{"a":{"c":"x","d":[3,{"y":2,"z":1}]},"b":1}`,
		` { "command" : "a && b" }`:                   `{"command":"a && b"}`,
		`{"n":1.50,"big":12345678901234567890}`:       `{"big":12345678901234567890,"n":1.50}`,
		`{"html":"<a>&"}`:                             `{"html":"<a>&"}`,
		`null`:                                        `null`,
	}
	for in, want := range cases {
		got, err := CanonicalJSON(json.RawMessage(in))
		if err != nil || string(got) != want {
			t.Errorf("CanonicalJSON(%s) = %s, %v; want %s", in, got, err, want)
		}
	}
	for _, bad := range []string{`{`, `{"a":1} {"b":2}`, ``} {
		if _, err := CanonicalJSON(json.RawMessage(bad)); err == nil {
			t.Errorf("CanonicalJSON(%q) succeeded", bad)
		}
	}
}

func TestInputHash(t *testing.T) {
	h1, err := InputHash("Bash", json.RawMessage(`{"command":"ls","description":"List"}`))
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := InputHash("Bash", json.RawMessage(`{ "description":"List", "command":"ls" }`))
	if h1 != h2 {
		t.Fatal("key order changed the hash")
	}
	if len(h1) != 64 {
		t.Fatalf("hash %q is not hex sha256", h1)
	}
	h3, _ := InputHash("WebFetch", json.RawMessage(`{"command":"ls","description":"List"}`))
	h4, _ := InputHash("Bash", json.RawMessage(`{"command":"ls -l","description":"List"}`))
	if h3 == h1 || h4 == h1 {
		t.Fatal("different tool or input gave the same hash")
	}
	if _, err := InputHash("Bash", json.RawMessage(`{"command":`)); err == nil {
		t.Fatal("broken tool_input hashed")
	}
	if a, err := InputHash("X", nil); err != nil {
		t.Fatal(err)
	} else if b, _ := InputHash("X", json.RawMessage("null")); a != b {
		t.Fatal("missing tool_input does not hash as null")
	}
}

func TestPutTakePending(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := InputHash("Bash", json.RawMessage(`{"command":"ls"}`))
	agent := "a1"
	p := &Pending{RequestID: "R1", TS: "2026-11-30T00:00:00.000Z", AgentID: &agent, ToolName: "Bash", Reason: "record"}
	old, err := d.PutPending("sess-1", hash, p)
	if err != nil || old != nil {
		t.Fatalf("PutPending = %v, %v", old, err)
	}
	path := d.Path("pending", "sess-1", hash+".json")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("pending mode %o", fi.Mode().Perm())
	}
	for _, dir := range []string{d.Path("pending"), d.Path("pending", "sess-1")} {
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("%s: %v %v", dir, fi, err)
		}
	}

	if got, err := d.TakePending("sess-2", hash); err != nil || got != nil {
		t.Fatalf("another session took %v, %v", got, err)
	}

	old, err = d.PutPending("sess-1", hash, &Pending{RequestID: "R2", ToolName: "Bash"})
	if err != nil || old == nil || old.RequestID != "R1" || *old.AgentID != "a1" {
		t.Fatalf("replacing returned %+v, %v", old, err)
	}
	got, err := d.TakePending("sess-1", hash)
	if err != nil || got == nil || got.RequestID != "R2" {
		t.Fatalf("TakePending = %+v, %v", got, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("pending still exists: %v", err)
	}
	// The session directory goes with its last pending.
	if _, err := os.Stat(d.Path("pending", "sess-1")); !os.IsNotExist(err) {
		t.Fatalf("session directory left behind: %v", err)
	}
	if got, err := d.TakePending("sess-1", hash); err != nil || got != nil {
		t.Fatalf("second take = %v, %v", got, err)
	}
}

func TestPendingRejectsUnsafeNames(t *testing.T) {
	d := &Dir{Root: t.TempDir()}
	hash, _ := InputHash("Bash", json.RawMessage(`{}`))
	for _, sess := range []string{"", ".", "..", "../x", "a/b", "a b"} {
		if _, err := d.PutPending(sess, hash, &Pending{}); err == nil {
			t.Errorf("session %q accepted", sess)
		}
	}
	for _, h := range []string{"", "../../x", "ABCDEF", hash[:10]} {
		if _, err := d.TakePending("s", h); err == nil {
			t.Errorf("hash %q accepted", h)
		}
	}
}

func TestUnreadablePending(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := InputHash("Bash", json.RawMessage(`{"command":"ls"}`))
	path := d.Path("pending", "sess-1", hash+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}

	entries, err := d.ListPending("sess-1")
	if err != nil || len(entries) != 1 || entries[0].Pending != nil || entries[0].ModTime.IsZero() || entries[0].Hash != hash {
		t.Fatalf("ListPending = %+v, %v", entries, err)
	}

	old, err := d.PutPending("sess-1", hash, &Pending{RequestID: "R2", ToolName: "Bash"})
	if !errors.Is(err, ErrUnreadablePending) || old != nil {
		t.Fatalf("PutPending over an unreadable file = %+v, %v", old, err)
	}
	got, err := d.TakePending("sess-1", hash)
	if err != nil || got == nil || got.RequestID != "R2" {
		t.Fatalf("the new pending was not stored: %+v, %v", got, err)
	}
}

func TestTakePendingKeepsABusySessionDirectory(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	h1, _ := InputHash("Bash", json.RawMessage(`{"command":"ls"}`))
	h2, _ := InputHash("Bash", json.RawMessage(`{"command":"pwd"}`))
	for _, h := range []string{h1, h2} {
		if _, err := d.PutPending("s1", h, &Pending{RequestID: h, ToolName: "Bash"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := d.TakePending("s1", h1); err != nil || got == nil {
		t.Fatalf("TakePending = %v, %v", got, err)
	}
	if got, err := d.TakePending("s1", h2); err != nil || got == nil {
		t.Fatalf("the other pending was lost: %v, %v", got, err)
	}
}

func TestRemoveEmptyPendingDirs(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveEmptyPendingDirs(); err != nil {
		t.Fatalf("without pending/: %v", err)
	}
	h, _ := InputHash("Bash", json.RawMessage(`{"command":"ls"}`))
	if _, err := d.PutPending("busy", h, &Pending{RequestID: "R1", ToolName: "Bash"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(d.Path("pending", "old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveEmptyPendingDirs(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.Path("pending", "old")); !os.IsNotExist(err) {
		t.Fatalf("empty session directory kept: %v", err)
	}
	if got, err := d.TakePending("busy", h); err != nil || got == nil {
		t.Fatalf("busy session lost its pending: %v, %v", got, err)
	}
}
