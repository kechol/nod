package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChanges(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	if ch, err := d.Changes(); err != nil || len(ch) != 0 {
		t.Fatalf("empty dir: %v %v", ch, err)
	}
	os.MkdirAll(d.Path("cards"), 0o700)
	write := func(rel, content string) {
		if err := os.WriteFile(d.Path(rel), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("cards/a.yaml", "key: a\n")
	write("config.yaml", "mode: record\n")
	if err := d.RecordHash("cards/a.yaml", []byte("key: a\n")); err != nil {
		t.Fatal(err)
	}
	if err := d.RecordHash("config.yaml", []byte("mode: record\n")); err != nil {
		t.Fatal(err)
	}
	if ch, _ := d.Changes(); len(ch) != 0 {
		t.Fatalf("unchanged: %v", ch)
	}
	write("cards/a.yaml", "key: a\nallow: [x]\n")
	write("cards/b.yaml", "key: b\n")
	os.Remove(d.Path("config.yaml"))
	ch, err := d.Changes()
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{"cards/a.yaml", "changed"}, {"cards/b.yaml", "added"}, {"config.yaml", "removed"}}
	if len(ch) != len(want) {
		t.Fatalf("changes = %v", ch)
	}
	for i := range want {
		if ch[i] != want[i] {
			t.Errorf("change %d = %v, want %v", i, ch[i], want[i])
		}
	}
	// Proposals and other files are not watched.
	os.MkdirAll(d.Path("proposals"), 0o700)
	write("proposals/x.yaml", "key: x\n")
	if ch2, _ := d.Changes(); len(ch2) != 3 {
		t.Fatalf("proposal counted: %v", ch2)
	}
}
