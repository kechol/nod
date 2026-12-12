package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/card"
)

// fakeEditor installs an EDITOR script that, on its n-th run, replaces the
// file with versions[n] (the last version repeats). It records each file it
// was given before writing, in order, under <dir>/seen-<n>.
func fakeEditor(t *testing.T, versions ...string) string {
	t.Helper()
	dir := t.TempDir()
	for i, v := range versions {
		if err := os.WriteFile(filepath.Join(dir, "v"+string(rune('0'+i))), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := `#!/bin/sh
d="` + dir + `"
n=$(cat "$d/count" 2>/dev/null || echo 0)
cp "$1" "$d/seen-$n"
v="$d/v$n"
[ -f "$v" ] || v="$d/v` + string(rune('0'+len(versions)-1)) + `"
cp "$v" "$1"
echo $((n + 1)) > "$d/count"
`
	path := filepath.Join(dir, "editor.sh")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", path)
	return dir
}

func editorRuns(t *testing.T, dir string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "count"))
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range strings.TrimSpace(string(b)) {
		n = n*10 + int(c-'0')
	}
	return n
}

const validGitPush = "key: git push\nallow:\n  - Push a work branch to origin\nask:\n  - Force pushes\n"

func TestCardEditCreatesFromTemplate(t *testing.T) {
	dataDir := isolateHome(t)
	ed := fakeEditor(t, validGitPush)
	out, errOut, code := runCLI(t, "", "card", "edit", "git push")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "Saved") {
		t.Fatalf("stdout = %q", out)
	}
	seen, _ := os.ReadFile(filepath.Join(ed, "seen-0"))
	if !strings.Contains(string(seen), "key: git push") || !strings.Contains(string(seen), "# allow:") {
		t.Fatalf("template = %q", seen)
	}
	c, err := (&card.Store{Root: dataDir}).Load("git push")
	if err != nil || c == nil || c.Allow[0] != "Push a work branch to origin" || c.UpdatedAt == "" {
		t.Fatalf("card = %+v, %v", c, err)
	}
	if fi, _ := os.Stat(card.Path(dataDir, "git push")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Join(dataDir, "cards"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".edit-") {
			t.Fatalf("temporary file left: %s", e.Name())
		}
	}
}

func TestCardEditInvalidThenReedit(t *testing.T) {
	dataDir := isolateHome(t)
	ed := fakeEditor(t, "key: git push\nallow: [\n", "key: git push\nexamples:\n  - { cmd: x, decision: maybe, by: user, at: 2026-11-30 }\n", validGitPush)
	out, errOut, code := runCLI(t, "y\n\n", "card", "edit", "git push")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if n := editorRuns(t, ed); n != 3 {
		t.Fatalf("editor ran %d times, want 3", n)
	}
	if strings.Count(errOut, "the card is not valid") != 2 || !strings.Contains(errOut, "Edit again?") {
		t.Fatalf("stderr = %q", errOut)
	}
	// The second edit starts from what the user saved, not from the template.
	if seen, _ := os.ReadFile(filepath.Join(ed, "seen-1")); string(seen) != "key: git push\nallow: [\n" {
		t.Fatalf("re-edit started from %q", seen)
	}
	if !strings.Contains(out, "Saved") {
		t.Fatalf("stdout = %q", out)
	}
	if c, _ := (&card.Store{Root: dataDir}).Load("git push"); c == nil || len(c.Ask) != 1 {
		t.Fatalf("card = %+v", c)
	}
}

func TestCardEditStopsAtEndOfInput(t *testing.T) {
	isolateHome(t)
	fakeEditor(t, "key: [broken\n")
	done := make(chan struct{})
	var errOut string
	var code int
	go func() {
		defer close(done)
		_, errOut, code = runCLI(t, "", "card", "edit", "git push")
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("nod card edit kept asking after the end of input")
	}
	if code != 1 || strings.Count(errOut, "the card is not valid") != 1 || !strings.Contains(errOut, "card not saved") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
}

func TestCardEditAbortKeepsCard(t *testing.T) {
	dataDir := isolateHome(t)
	fakeEditor(t, "key: [broken\n")
	_, errOut, code := runCLI(t, "n\n", "card", "edit", "git push")
	if code == 0 || !strings.Contains(errOut, "card not saved") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if _, err := os.Stat(card.Path(dataDir, "git push")); !os.IsNotExist(err) {
		t.Fatal("aborted edit created a card")
	}
}

func TestCardEditRejectsKeyChange(t *testing.T) {
	isolateHome(t)
	fakeEditor(t, "key: git pull\nallow: [x]\n")
	_, errOut, code := runCLI(t, "n\n", "card", "edit", "git push")
	if code == 0 || !strings.Contains(errOut, `key must stay "git push"`) {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
}

func TestCardEditExistingAndUnchanged(t *testing.T) {
	dataDir := isolateHome(t)
	s := &card.Store{Root: dataDir}
	c, _ := card.Parse([]byte(validGitPush))
	if err := s.Update(c.Key, func(*card.Card) (*card.Card, error) { return c, nil }); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(card.Path(dataDir, "git push"))
	ed := fakeEditor(t, string(before))
	out, _, code := runCLI(t, "", "card", "edit", "git push")
	if code != 0 || !strings.Contains(out, "No changes.") {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	if seen, _ := os.ReadFile(filepath.Join(ed, "seen-0")); string(seen) != string(before) {
		t.Fatalf("editor got %q", seen)
	}
}

func TestCardEditRepairsBrokenCard(t *testing.T) {
	dataDir := isolateHome(t)
	os.MkdirAll(filepath.Join(dataDir, "cards"), 0o700)
	os.WriteFile(card.Path(dataDir, "git push"), []byte("key: git push\nallow: [\n"), 0o600)
	fakeEditor(t, validGitPush)
	if _, errOut, code := runCLI(t, "", "card", "edit", "git push"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if c, err := (&card.Store{Root: dataDir}).Load("git push"); err != nil || c == nil {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestCardEditDetectsConcurrentChange(t *testing.T) {
	dataDir := isolateHome(t)
	path := card.Path(dataDir, "git push")
	// The editor itself writes a different card file, as another nod process
	// would while the user is editing.
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf 'key: git push\\nallow: [other]\\n' > '" + path + "'\nprintf 'key: git push\\nallow: [mine]\\n' > \"$1\"\n"
	os.WriteFile(filepath.Join(dir, "e.sh"), []byte(script), 0o700)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", filepath.Join(dir, "e.sh"))
	os.MkdirAll(filepath.Dir(path), 0o700)
	_, errOut, code := runCLI(t, "", "card", "edit", "git push")
	if code == 0 || !strings.Contains(errOut, "changed while you were editing") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "other") {
		t.Fatalf("concurrent change overwritten: %q", b)
	}
}

func TestCardUsage(t *testing.T) {
	isolateHome(t)
	for _, args := range [][]string{{"card"}, {"card", "edit"}, {"card", "show", "x"}, {"card", "edit", " "}} {
		if _, _, code := runCLI(t, "", args...); code == 0 {
			t.Errorf("%v exited 0", args)
		}
	}
}
