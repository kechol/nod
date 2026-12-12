package card

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/kechol/nod/internal/store"
)

// Example decisions and authors.
const (
	DecisionAllow = "allow"
	DecisionAsk   = "ask"
	ByUser        = "user"
	ByFlag        = "flag"
)

// DateFormat is the format of example and card dates.
const DateFormat = "2006-01-02"

// maxCardSize bounds a card file, so that a huge card cannot reach the judge.
const maxCardSize = 64 << 10

// MaxExamples is how many examples a card keeps.
const MaxExamples = 8

// Example is a past command with its context and decision.
type Example struct {
	Cmd      string `yaml:"cmd"`
	Context  string `yaml:"context,omitempty"`
	Decision string `yaml:"decision"`
	Reason   string `yaml:"reason,omitempty"`
	By       string `yaml:"by"`
	At       string `yaml:"at"`
}

// Card holds the rules and examples of one key (spec §8.2).
type Card struct {
	Key       string    `yaml:"key"`
	Allow     []string  `yaml:"allow"`
	Ask       []string  `yaml:"ask"`
	Notes     string    `yaml:"notes,omitempty"`
	Examples  []Example `yaml:"examples"`
	UpdatedAt string    `yaml:"updated_at,omitempty"`
}

// AlwaysAsk reports a card with no allow rule: nod never calls the judge for
// it and falls through.
func (c *Card) AlwaysAsk() bool { return len(c.Allow) == 0 }

// Parse decodes and validates a card. Unknown fields are errors.
func Parse(b []byte) (*Card, error) {
	if len(b) > maxCardSize {
		return nil, fmt.Errorf("card is %d bytes, more than %d", len(b), maxCardSize)
	}
	var c Card
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("card is empty")
		}
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate checks the fields of c.
func (c *Card) Validate() error {
	if strings.TrimSpace(c.Key) == "" {
		return errors.New("card has no key")
	}
	for _, list := range []struct {
		name  string
		items []string
	}{{"allow", c.Allow}, {"ask", c.Ask}} {
		for i, s := range list.items {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("%s[%d] is empty", list.name, i)
			}
		}
	}
	for i, e := range c.Examples {
		if strings.TrimSpace(e.Cmd) == "" {
			return fmt.Errorf("examples[%d] has no cmd", i)
		}
		if e.Decision != DecisionAllow && e.Decision != DecisionAsk {
			return fmt.Errorf("examples[%d].decision is %q, want allow or ask", i, e.Decision)
		}
		if e.By != ByUser && e.By != ByFlag {
			return fmt.Errorf("examples[%d].by is %q, want user or flag", i, e.By)
		}
		if _, err := time.Parse(DateFormat, e.At); err != nil {
			return fmt.Errorf("examples[%d].at is %q, want YYYY-MM-DD", i, e.At)
		}
	}
	if c.UpdatedAt != "" {
		if _, err := time.Parse(DateFormat, c.UpdatedAt); err != nil {
			return fmt.Errorf("updated_at is %q, want YYYY-MM-DD", c.UpdatedAt)
		}
	}
	return nil
}

// Marshal encodes c as YAML.
func (c *Card) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// AddExample appends e and trims the examples to limit: the oldest allow
// examples go first, and ask examples are dropped only when no allow example
// is left.
func (c *Card) AddExample(e Example, limit int) {
	c.Examples = append(c.Examples, e)
	c.TrimExamples(limit)
}

// TrimExamples drops examples beyond limit as AddExample does.
func (c *Card) TrimExamples(limit int) {
	if limit < 1 {
		limit = 1
	}
	for len(c.Examples) > limit {
		drop := oldest(c.Examples, DecisionAllow)
		if drop < 0 {
			drop = oldest(c.Examples, DecisionAsk)
		}
		c.Examples = append(c.Examples[:drop], c.Examples[drop+1:]...)
	}
}

// oldest returns the index of the oldest example with the decision; among
// examples of the same date the earlier one in the list is older.
func oldest(examples []Example, decision string) int {
	best := -1
	for i, e := range examples {
		if e.Decision != decision {
			continue
		}
		if best < 0 || e.At < examples[best].At {
			best = i
		}
	}
	return best
}

// Store reads and writes the cards under a data directory.
type Store struct {
	Root string
	Now  func() time.Time
}

func (s *Store) lockPath() string { return store.CardsLockPath(s.Root) }

// Load returns the card of key, or nil when there is none. A file whose own
// key differs (another key with the same slug) is not this key's card.
func (s *Store) Load(key string) (*Card, error) {
	b, err := os.ReadFile(Path(s.Root, key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("card %s: %w", Slug(key)+".yaml", err)
	}
	if c.Key != key {
		return nil, nil
	}
	return c, nil
}

// Save validates c, stamps updated_at and writes it under the cards lock.
func (s *Store) Save(c *Card) error {
	return store.WithLock(s.lockPath(), func() error { return s.save(c) })
}

func (s *Store) save(c *Card) error {
	c.UpdatedAt = s.now().Format(DateFormat)
	if err := c.Validate(); err != nil {
		return err
	}
	b, err := c.Marshal()
	if err != nil {
		return err
	}
	if len(b) > maxCardSize {
		return fmt.Errorf("card %s would be %d bytes, more than %d", c.Key, len(b), maxCardSize)
	}
	path := Path(s.Root, c.Key)
	// Another key with the same slug may hold the file (D-032); writing it
	// would replace that key's card.
	if old, err := os.ReadFile(path); err == nil {
		if oc, err := Parse(old); err == nil && oc.Key != c.Key {
			return fmt.Errorf("%s holds the card of %q, not %q", filepath.Base(path), oc.Key, c.Key)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := store.WriteFileAtomic(path, b); err != nil {
		return err
	}
	return (&store.Dir{Root: s.Root}).RecordHashLocked(filepath.Join("cards", Slug(c.Key)+".yaml"), b)
}

// Update loads the card of key, passes it to fn (nil when there is none) and
// saves what fn returns, all under the cards lock. fn returning nil saves
// nothing.
func (s *Store) Update(key string, fn func(c *Card) (*Card, error)) error {
	return store.WithLock(s.lockPath(), func() error {
		c, err := s.Load(key)
		if err != nil {
			return err
		}
		next, err := fn(c)
		if err != nil || next == nil {
			return err
		}
		if next.Key != key {
			return fmt.Errorf("card key changed from %q to %q", key, next.Key)
		}
		return s.save(next)
	})
}

func (s *Store) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// ReplaceIf saves c under the cards lock only if the card file still holds
// expected (nil meaning no file), so that an edit never overwrites a change
// made meanwhile. The old content is not parsed, which lets a broken card be
// repaired.
func (s *Store) ReplaceIf(c *Card, expected []byte) error {
	return store.WithLock(s.lockPath(), func() error {
		now, err := os.ReadFile(Path(s.Root, c.Key))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if !bytes.Equal(now, expected) || (now == nil) != (expected == nil) {
			return ErrChanged
		}
		return s.save(c)
	})
}

// ErrChanged reports that a card changed after it was read.
var ErrChanged = errors.New("the card changed after it was read")

// AddAskExample adds a decision: ask example of cmd to the card of every key
// that has one, under the lock, keeping at most MaxExamples. A user denial
// with a reason (spec §7.2) and a review flag (spec §9.3) both tighten cards
// this way, without review. It returns the keys whose card got the example
// and the keys without a card; a card that cannot be written does not stop
// the others, and its error is returned with theirs.
func (s *Store) AddAskExample(keys []string, cmd, context, reason, by string) (added, without []string, err error) {
	ex := Example{Cmd: cmd, Context: context, Decision: DecisionAsk, Reason: reason, By: by, At: s.now().Local().Format(DateFormat)}
	var errs []error
	for _, key := range keys {
		ok := false
		err := s.Update(key, func(c *Card) (*Card, error) {
			if c == nil {
				return nil, nil
			}
			c.AddExample(ex, MaxExamples)
			ok = true
			return c, nil
		})
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("card of %s: %w", key, err))
		case ok:
			added = append(added, key)
		default:
			without = append(without, key)
		}
	}
	return added, without, errors.Join(errs...)
}
