package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	helperRootEnv  = "NOD_STORE_TEST_APPEND_ROOT"
	helperIndexEnv = "NOD_STORE_TEST_APPEND_INDEX"
	linesPerHelper = 20
)

var fixedTime = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func TestMain(m *testing.M) {
	if root := os.Getenv(helperRootEnv); root != "" {
		os.Exit(appendHelper(root, os.Getenv(helperIndexEnv)))
	}
	os.Exit(m.Run())
}

// appendHelper runs in a child process started by TestConcurrentAppend.
func appendHelper(root, index string) int {
	d, err := Open(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pad := strings.Repeat("x", 2048)
	for i := 0; i < linesPerHelper; i++ {
		ev := map[string]any{"proc": index, "seq": i, "pad": pad}
		if err := d.AppendEvent(fixedTime, ev); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return 0
}

func TestConcurrentAppend(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nod")
	const procs = 100
	cmds := make([]*exec.Cmd, procs)
	for i := range cmds {
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), helperRootEnv+"="+root, helperIndexEnv+"="+strconv.Itoa(i))
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds[i] = cmd
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("helper %d: %v", i, err)
		}
	}

	d := &Dir{Root: root}
	seen := map[string]bool{}
	lines := 0
	err := d.EachEventLine(func(line []byte) error {
		lines++
		var ev struct {
			Proc string `json:"proc"`
			Seq  int    `json:"seq"`
			Pad  string `json:"pad"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			return fmt.Errorf("line %d is not JSON: %v", lines, err)
		}
		if len(ev.Pad) != 2048 {
			return fmt.Errorf("line %d has a truncated payload", lines)
		}
		seen[fmt.Sprintf("%s/%d", ev.Proc, ev.Seq)] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := procs * linesPerHelper; lines != want || len(seen) != want {
		t.Fatalf("lines = %d, distinct = %d, want %d", lines, len(seen), want)
	}
}

func TestPermissions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nod")
	d, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.AppendEvent(fixedTime, map[string]string{"type": "request"}); err != nil {
		t.Fatal(err)
	}
	if err := d.LogError(fixedTime, "boom"); err != nil {
		t.Fatal(err)
	}
	checks := map[string]os.FileMode{
		root:                   0o700,
		d.Path("events"):       0o700,
		d.EventFile(fixedTime): 0o600,
		d.Path("errors.log"):   0o600,
	}
	for p, want := range checks {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o, want %o", p, got, want)
		}
	}
}

func TestOpenRejectsRelative(t *testing.T) {
	if _, err := Open("relative/nod"); err == nil {
		t.Fatal("Open accepted a relative path")
	}
}

func TestDefaultRootUsesHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for agent, want := range map[string]string{
		AgentClaude: filepath.Join(home, ".claude", "nod"),
		AgentCodex:  filepath.Join(home, ".agents", "nod"),
	} {
		got, err := DefaultRoot(agent)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("DefaultRoot(%q) = %q, want %q", agent, got, want)
		}
	}
	if got, want := DataRoots(home), []string{filepath.Join(home, ".claude", "nod"), filepath.Join(home, ".agents", "nod")}; !slices.Equal(got, want) {
		t.Errorf("DataRoots = %q, want %q", got, want)
	}
}

func TestDefaultRootRejectsAnUnknownAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := DefaultRoot("gemini"); !errors.Is(err, ErrUnknownAgent) {
		t.Fatalf("DefaultRoot(gemini) error = %v, want ErrUnknownAgent", err)
	}
}

func TestEventFileIsMonthlyUTC(t *testing.T) {
	d := &Dir{Root: "/data"}
	jst := time.FixedZone("JST", 9*3600)
	got := d.EventFile(time.Date(2026, 12, 1, 5, 0, 0, 0, jst))
	if want := "/data/events/2026-11.jsonl"; got != want {
		t.Fatalf("EventFile = %q, want %q", got, want)
	}
}

func TestEachEventLineOrderAndBlankLines(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	dec := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	nov := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	for _, ev := range []struct {
		t time.Time
		n int
	}{{dec, 3}, {nov, 1}, {nov, 2}} {
		if err := d.AppendEvent(ev.t, map[string]int{"n": ev.n}); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.OpenFile(d.EventFile(nov), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\n   \n")
	f.Close()

	var got []int
	err = d.EachEventLine(func(line []byte) error {
		var v struct{ N int }
		if err := json.Unmarshal(line, &v); err != nil {
			return err
		}
		got = append(got, v.N)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[1 2 3]" {
		t.Fatalf("order = %v, want [1 2 3]", got)
	}
}

func TestEachEventLineWithoutEvents(t *testing.T) {
	d := &Dir{Root: t.TempDir()}
	calls := 0
	if err := d.EachEventLine(func([]byte) error { calls++; return nil }); err != nil || calls != 0 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
}

func TestLogErrorKeepsOneLine(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.LogError(fixedTime, "first\nsecond"); err != nil {
		t.Fatal(err)
	}
	if err := d.LogError(fixedTime, "third"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(d.Path("errors.log"))
	if err != nil {
		t.Fatal(err)
	}
	want := "2026-11-30T12:00:00Z first second\n2026-11-30T12:00:00Z third\n"
	if string(b) != want {
		t.Fatalf("errors.log = %q, want %q", b, want)
	}
}

func decodeULIDTime(t *testing.T, id string) time.Time {
	t.Helper()
	var ms uint64
	for _, c := range id[:10] {
		i := strings.IndexRune(crockford, c)
		if i < 0 {
			t.Fatalf("invalid character %q in %s", c, id)
		}
		ms = ms<<5 | uint64(i)
	}
	return time.UnixMilli(int64(ms)).UTC()
}

func TestNewIDFormatAndTime(t *testing.T) {
	ts := time.Date(2030, 1, 2, 3, 4, 5, 678e6, time.UTC)
	id := NewID(ts)
	if len(id) != 26 {
		t.Fatalf("len(%q) = %d, want 26", id, len(id))
	}
	for _, c := range id {
		if !strings.ContainsRune(crockford, c) {
			t.Fatalf("invalid character %q in %s", c, id)
		}
	}
	if got := decodeULIDTime(t, id); !got.Equal(ts) {
		t.Fatalf("decoded time %v, want %v", got, ts)
	}
}

func TestNewIDSortsByTime(t *testing.T) {
	base := time.Date(2031, 5, 1, 0, 0, 0, 0, time.UTC)
	var ids []string
	for i := 0; i < 50; i++ {
		ids = append(ids, NewID(base.Add(time.Duration(i)*time.Millisecond)))
	}
	if !sort.StringsAreSorted(ids) {
		t.Fatal("IDs for increasing times are not sorted")
	}
}

func TestNewIDMonotonicWithinMillisecond(t *testing.T) {
	ts := time.Date(2032, 5, 1, 0, 0, 0, 0, time.UTC)
	prev := NewID(ts)
	for i := 0; i < 1000; i++ {
		next := NewID(ts)
		if next <= prev {
			t.Fatalf("ID %s does not sort after %s", next, prev)
		}
		prev = next
	}
	if earlier := NewID(ts.Add(-time.Second)); earlier <= prev {
		t.Fatalf("ID for an earlier time %s sorts before %s", earlier, prev)
	}
}

func TestRemoveOldEvents(t *testing.T) {
	d := &Dir{Root: t.TempDir()}
	if _, err := d.EnsureDir(eventsDir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"2026-04.jsonl", "2026-05.jsonl", "2026-06.jsonl", "2026-11.jsonl", "notes.jsonl"} {
		if err := os.WriteFile(d.Path(eventsDir, name), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// 180 days before 2026-11-30 12:00 UTC is 2026-06-03 12:00: May ended
	// before it, June did not.
	removed, err := d.RemoveOldEvents(fixedTime, 180)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(removed, ",") != "events/2026-04.jsonl,events/2026-05.jsonl" {
		t.Fatalf("removed = %q", removed)
	}
	left, _ := filepath.Glob(d.Path(eventsDir, "*"))
	for i := range left {
		left[i] = filepath.Base(left[i])
	}
	sort.Strings(left)
	if strings.Join(left, ",") != "2026-06.jsonl,2026-11.jsonl,notes.jsonl" {
		t.Fatalf("left = %q", left)
	}
	if removed, err := d.RemoveOldEvents(fixedTime.AddDate(10, 0, 0), 0); err != nil || removed != nil {
		t.Fatalf("days 0: %q %v", removed, err)
	}
}

// TestRecentEvents checks that only the newest files within the budget are
// read, and that a newest file larger than the budget is read from a whole
// line within its tail.
func TestRecentEvents(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	req := func(id string) *Request {
		return &Request{Type: TypeRequest, ID: id, ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"` + strings.Repeat("x", 200) + `"}`)}
	}
	months := []time.Time{time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)}
	for i, m := range months {
		for j := range 4 {
			if err := d.AppendEvent(m, req(fmt.Sprintf("%d-%d", i, j))); err != nil {
				t.Fatal(err)
			}
		}
	}
	info, err := os.Stat(d.Path("events", "2026-12.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	ids := func(budget int64) string {
		evs, err := d.RecentEvents(budget)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range evs.Requests {
			out = append(out, r.ID)
		}
		return strings.Join(out, " ") + " skipped=" + strconv.Itoa(evs.Skipped)
	}
	size := info.Size()
	for _, c := range []struct {
		budget int64
		want   string
	}{
		{3 * size, "0-0 0-1 0-2 0-3 1-0 1-1 1-2 1-3 2-0 2-1 2-2 2-3 skipped=0"},
		{2 * size, "1-0 1-1 1-2 1-3 2-0 2-1 2-2 2-3 skipped=0"},
		{2*size - 1, "2-0 2-1 2-2 2-3 skipped=0"},
		{size / 2, "2-2 2-3 skipped=0"},
		{size/4 + 1, "2-3 skipped=0"},
	} {
		if got := ids(c.budget); got != c.want {
			t.Errorf("budget %d of %d: got %q, want %q", c.budget, size, got, c.want)
		}
	}
}
