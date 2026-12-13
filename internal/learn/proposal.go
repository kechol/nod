package learn

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/store"
)

// Evidence is one example a proposal is based on.
type Evidence struct {
	EventID     string `yaml:"event_id"`
	RequestID   string `yaml:"request_id"`
	Tool        string `yaml:"tool"`
	Cwd         string `yaml:"cwd,omitempty"`
	ProjectRoot string `yaml:"project_root,omitempty"`
	Cmd         string `yaml:"cmd"`
	Context     string `yaml:"context,omitempty"`
	Decision    string `yaml:"decision"`
	Reason      string `yaml:"reason,omitempty"`
	By          string `yaml:"by"`
	At          string `yaml:"at"`
}

// DroppedRule is an allow rule the post-check removed from a proposal.
type DroppedRule struct {
	Rule string `yaml:"rule"`
	Why  string `yaml:"why"`
}

// Counts are the numbers behind a proposal.
type Counts struct {
	Allowed int `yaml:"allowed"`
	Denied  int `yaml:"denied"`
}

// Proposal is proposals/<slug>.yaml: a card change waiting for nod review.
type Proposal struct {
	Key      string     `yaml:"key"`
	Summary  string     `yaml:"summary"`
	Card     card.Card  `yaml:"card"`
	Evidence []Evidence `yaml:"evidence"`
	Counts   Counts     `yaml:"counts"`
	// Dropped lists the allow rules the model proposed that the post-check
	// removed (spec §9.1: never allow what hard rules stop).
	Dropped   []DroppedRule `yaml:"dropped,omitempty"`
	CreatedAt string        `yaml:"created_at"`
}

// ProposalPath is the proposal file of key.
func ProposalPath(root, key string) string {
	return filepath.Join(root, "proposals", card.Slug(key)+".yaml")
}

// LoadProposal returns the proposal of key, or nil when there is none (or the
// file belongs to another key with the same slug).
func LoadProposal(root, key string) (*Proposal, error) {
	b, err := os.ReadFile(ProposalPath(root, key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := ParseProposal(b)
	if err != nil {
		return nil, fmt.Errorf("proposal %s: %w", card.Slug(key)+".yaml", err)
	}
	if p.Key != key {
		return nil, nil
	}
	return p, nil
}

// ParseProposal decodes a proposal strictly and validates its card.
func ParseProposal(b []byte) (*Proposal, error) {
	var p Proposal
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, err
	}
	if p.Key == "" || p.Card.Key != p.Key {
		return nil, errors.New("proposal key and card key differ")
	}
	if err := p.Card.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// SaveProposal writes p under the cards lock.
func SaveProposal(root string, p *Proposal) error {
	if err := p.Card.Validate(); err != nil {
		return err
	}
	b, err := yaml.Marshal(p)
	if err != nil {
		return err
	}
	path := ProposalPath(root, p.Key)
	return store.WithLock(store.CardsLockPath(root), func() error {
		// Another key with the same slug may hold the file, as with cards.
		if old, err := os.ReadFile(path); err == nil {
			if op, err := ParseProposal(old); err == nil && op.Key != p.Key {
				return fmt.Errorf("%s holds the proposal of %q, not %q", filepath.Base(path), op.Key, p.Key)
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return store.WriteFileAtomic(path, b)
	})
}

// RemoveProposal deletes p's file under the cards lock. A learning run may
// have regenerated the proposal of p.Key after p was read, merging new
// evidence into it; that file differs from p in its evidence and is kept, so
// the new evidence is still reviewed. A file of another key is kept too.
func RemoveProposal(root string, p *Proposal) error {
	path := ProposalPath(root, p.Key)
	return store.WithLock(store.CardsLockPath(root), func() error {
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if cur, err := ParseProposal(b); err == nil && (cur.Key != p.Key || !sameEvidence(cur.Evidence, p.Evidence)) {
			return nil
		}
		err = os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

// sameEvidence reports whether a and b hold the same event IDs.
func sameEvidence(a, b []Evidence) bool {
	if len(a) != len(b) {
		return false
	}
	ids := make(map[string]bool, len(a))
	for _, e := range a {
		ids[e.EventID] = true
	}
	for _, e := range b {
		if !ids[e.EventID] {
			return false
		}
	}
	return true
}

// ListProposals returns every proposal in key order. Files that do not decode
// are reported in errs and skipped.
func ListProposals(root string) (props []*Proposal, errs []error) {
	files, _ := filepath.Glob(filepath.Join(root, "proposals", "*.yaml"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		p, err := ParseProposal(b)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(f), err))
			continue
		}
		props = append(props, p)
	}
	return props, errs
}
