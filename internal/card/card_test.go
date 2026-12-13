package card

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const specCard = `key: git push
allow:
  - Push a work branch other than main/master to origin
ask:
  - Anything with --force / --force-with-lease
  - Pushing to a remote other than origin
notes: Release branches are pushed by humans
examples:
  - cmd: git push -u origin feat/login
    context: "Push it so I can open a PR"
    decision: allow
    by: user
    at: 2026-11-20
  - cmd: git push origin feat/login --force
    context: "I rebased, so push the update"
    decision: ask
    reason: "No force push; use a new branch instead"
    by: user
    at: 2026-11-22
updated_at: 2026-11-22
`

func TestParseSpecCard(t *testing.T) {
	c, err := Parse([]byte(specCard))
	if err != nil {
		t.Fatal(err)
	}
	if c.Key != "git push" || len(c.Allow) != 1 || len(c.Ask) != 2 || len(c.Examples) != 2 || c.Examples[1].Reason == "" || c.AlwaysAsk() {
		t.Fatalf("%+v", c)
	}
	b, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(b)
	if err != nil {
		t.Fatalf("round trip: %v\n%s", err, b)
	}
	if again.Examples[0].Context != c.Examples[0].Context || again.Notes != c.Notes {
		t.Fatalf("round trip changed the card:\n%s", b)
	}
}

func TestEmptyAllowAlwaysAsks(t *testing.T) {
	for _, src := range []string{"key: rm\n", "key: rm\nallow: []\nask: [everything]\n"} {
		c, err := Parse([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if !c.AlwaysAsk() {
			t.Fatalf("%q does not always ask", src)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	cases := map[string]string{
		"empty":            "",
		"no key":           "allow: [x]\n",
		"blank key":        "key: \"  \"\n",
		"unknown field":    "key: x\nalow: [y]\n",
		"empty allow item": "key: x\nallow: [\"\"]\n",
		"bad decision":     "key: x\nexamples:\n  - { cmd: a, decision: yes, by: user, at: 2026-11-20 }\n",
		"bad by":           "key: x\nexamples:\n  - { cmd: a, decision: ask, by: bot, at: 2026-11-20 }\n",
		"bad date":         "key: x\nexamples:\n  - { cmd: a, decision: ask, by: user, at: yesterday }\n",
		"no cmd":           "key: x\nexamples:\n  - { decision: ask, by: user, at: 2026-11-20 }\n",
		"bad updated_at":   "key: x\nupdated_at: soon\n",
		"not yaml":         "key: [",
		"too large":        "key: x\nnotes: " + strings.Repeat("a", maxCardSize) + "\n",
	}
	for name, src := range cases {
		if c, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: accepted %+v", name, c)
		}
	}
}

func ex(decision, at, cmd string) Example {
	return Example{Cmd: cmd, Decision: decision, By: ByUser, At: at}
}

func cmds(c *Card) string {
	var out []string
	for _, e := range c.Examples {
		out = append(out, e.Cmd)
	}
	return strings.Join(out, ",")
}

func TestExampleLimitDropsOldestAllowFirst(t *testing.T) {
	c := &Card{Key: "git push"}
	c.AddExample(ex("ask", "2026-11-01", "ask1"), 8)
	for i := 1; i <= 7; i++ {
		c.AddExample(ex("allow", fmt.Sprintf("2026-11-%02d", 10+i), "allow"+strconv.Itoa(i)), 8)
	}
	if len(c.Examples) != 8 {
		t.Fatalf("%d examples", len(c.Examples))
	}
	c.AddExample(ex("allow", "2026-11-20", "allow8"), 8)
	if got := cmds(c); got != "ask1,allow2,allow3,allow4,allow5,allow6,allow7,allow8" {
		t.Fatalf("after one more allow: %s", got)
	}
	c.AddExample(ex("ask", "2026-11-21", "ask2"), 8)
	if got := cmds(c); got != "ask1,allow3,allow4,allow5,allow6,allow7,allow8,ask2" {
		t.Fatalf("after an ask: %s", got)
	}
	// Only asks left: the oldest ask goes.
	c = &Card{Key: "k"}
	for i := 1; i <= 9; i++ {
		c.AddExample(ex("ask", fmt.Sprintf("2026-11-%02d", i), "ask"+strconv.Itoa(i)), 8)
	}
	if got := cmds(c); got != "ask2,ask3,ask4,ask5,ask6,ask7,ask8,ask9" {
		t.Fatalf("asks only: %s", got)
	}
	// Dates decide age, not position.
	c = &Card{Key: "k", Examples: []Example{ex("allow", "2026-11-05", "newer"), ex("allow", "2026-11-01", "older")}}
	c.AddExample(ex("ask", "2026-11-06", "ask"), 2)
	if got := cmds(c); got != "newer,ask" {
		t.Fatalf("by date: %s", got)
	}
}

func newStore(t *testing.T) *Store {
	t.Helper()
	return &Store{Root: filepath.Join(t.TempDir(), "nod"), Now: func() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC) }}
}

func TestStoreSaveLoad(t *testing.T) {
	s := newStore(t)
	if c, err := s.Load("git push"); c != nil || err != nil {
		t.Fatalf("missing card: %v %v", c, err)
	}
	c, _ := Parse([]byte(specCard))
	if err := s.Update(c.Key, func(*Card) (*Card, error) { return c, nil }); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("git push")
	if err != nil || got == nil || got.UpdatedAt != "2026-11-30" || len(got.Examples) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	for p, mode := range map[string]os.FileMode{Path(s.Root, "git push"): 0o600, filepath.Join(s.Root, "cards"): 0o700, filepath.Join(s.Root, "cards", ".lock"): 0o600} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", p, fi, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(s.Root, "cards"))
	if len(entries) != 2 {
		t.Errorf("leftover files: %v", entries)
	}
}

func TestStoreRejectsInvalid(t *testing.T) {
	s := newStore(t)
	invalid := &Card{Key: "x", Examples: []Example{{Cmd: "a", Decision: "maybe", By: ByUser, At: "2026-11-30"}}}
	if err := s.Update("x", func(*Card) (*Card, error) { return invalid, nil }); err == nil {
		t.Fatal("saved an invalid card")
	}
	os.MkdirAll(filepath.Join(s.Root, "cards"), 0o700)
	os.WriteFile(Path(s.Root, "broken"), []byte("key: ["), 0o600)
	if _, err := s.Load("broken"); err == nil {
		t.Fatal("loaded a broken card")
	}
}

func TestStoreSlugCollision(t *testing.T) {
	s := newStore(t)
	if err := s.Update("git-lfs push", func(*Card) (*Card, error) { return &Card{Key: "git-lfs push", Allow: []string{"x"}}, nil }); err != nil {
		t.Fatal(err)
	}
	if Slug("git lfs-push") != Slug("git-lfs push") {
		t.Fatal("test keys do not collide")
	}
	if c, err := s.Load("git lfs-push"); c != nil || err != nil {
		t.Fatalf("collision returned %+v %v", c, err)
	}
	before, err := os.ReadFile(Path(s.Root, "git-lfs push"))
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update("git lfs-push", func(c *Card) (*Card, error) { return &Card{Key: "git lfs-push", Allow: []string{"y"}}, nil })
	if err == nil || !strings.Contains(err.Error(), `holds the card of "git-lfs push"`) {
		t.Fatalf("Update over another key's card: %v", err)
	}
	after, _ := os.ReadFile(Path(s.Root, "git-lfs push"))
	if !bytes.Equal(before, after) {
		t.Fatalf("the other key's card changed:\n%s", after)
	}
}

func TestStoreUpdate(t *testing.T) {
	s := newStore(t)
	err := s.Update("make", func(c *Card) (*Card, error) {
		if c != nil {
			t.Fatal("card exists")
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Load("make"); c != nil {
		t.Fatal("nil result created a card")
	}
	err = s.Update("make", func(c *Card) (*Card, error) { return &Card{Key: "other"}, nil })
	if err == nil {
		t.Fatal("key change accepted")
	}
}

const (
	helperRootEnv = "NOD_CARD_TEST_ROOT"
	helperIDEnv   = "NOD_CARD_TEST_ID"
	perWorker     = 10
)

func TestMain(m *testing.M) {
	if root := os.Getenv(helperRootEnv); root != "" {
		s := &Store{Root: root}
		for i := 0; i < perWorker; i++ {
			if err := appendOne(s, os.Getenv(helperIDEnv)+"-"+strconv.Itoa(i)); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func appendOne(s *Store, cmd string) error {
	return s.Update("make", func(c *Card) (*Card, error) {
		if c == nil {
			c = &Card{Key: "make", Allow: []string{"make targets"}}
		}
		c.AddExample(Example{Cmd: cmd, Decision: DecisionAsk, By: ByUser, At: "2026-11-30"}, 1000)
		return c, nil
	})
}

func TestConcurrentUpdates(t *testing.T) {
	s := newStore(t)
	const procs, goroutines = 10, 10
	var cmdsList []*exec.Cmd
	for i := 0; i < procs; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), helperRootEnv+"="+s.Root, helperIDEnv+"=p"+strconv.Itoa(i))
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmdsList = append(cmdsList, cmd)
	}
	var wg sync.WaitGroup
	errs := make(chan error, goroutines*perWorker)
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if err := appendOne(s, fmt.Sprintf("g%d-%d", g, i)); err != nil {
					errs <- err
				}
			}
		}(g)
	}
	wg.Wait()
	for _, cmd := range cmdsList {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	c, err := s.Load("make")
	if err != nil {
		t.Fatalf("card is broken: %v", err)
	}
	if want := (procs + goroutines) * perWorker; len(c.Examples) != want {
		t.Fatalf("%d examples, want %d (updates were lost)", len(c.Examples), want)
	}
}

func TestAddAskExample(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cards"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(root, "git push"), []byte("key: git push\nallow: [Push a work branch]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Store{Root: root, Now: func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local) }}
	added, without, err := s.AddAskExample([]string{"git push", "make"}, "git push -f", "ship it", "no force push", ByFlag)
	if err != nil || strings.Join(added, ",") != "git push" || strings.Join(without, ",") != "make" {
		t.Fatalf("AddAskExample = %v, %v, %v", added, without, err)
	}
	c, err := s.Load("git push")
	if err != nil || len(c.Examples) != 1 {
		t.Fatalf("card = %+v, %v", c, err)
	}
	want := Example{Cmd: "git push -f", Context: "ship it", Decision: DecisionAsk, Reason: "no force push", By: ByFlag, At: "2026-12-06"}
	if c.Examples[0] != want {
		t.Fatalf("example = %+v, want %+v", c.Examples[0], want)
	}
	if c, _ := s.Load("make"); c != nil {
		t.Fatalf("a card was created for make: %+v", c)
	}
}

func TestUpdatedAtIsTheLocalDate(t *testing.T) {
	// 01:00 on Dec 7 at UTC+14 is still Dec 6 in every other time zone.
	now := time.Date(2026, 12, 7, 1, 0, 0, 0, time.FixedZone("UTC+14", 14*3600))
	s := &Store{Root: t.TempDir(), Now: func() time.Time { return now }}
	if err := s.Update("make", func(*Card) (*Card, error) {
		return &Card{Key: "make", Allow: []string{"make targets"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	c, err := s.Load("make")
	if want := now.Local().Format(DateFormat); err != nil || c == nil || c.UpdatedAt != want {
		t.Fatalf("updated_at = %+v (%v), want %s", c, err, want)
	}
}
