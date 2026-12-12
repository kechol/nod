package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// HashFile returns the sha256 of data in hex.
func HashFile(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RecordHashLocked notes in state.json that nod wrote data to rel. The
// caller holds the cards lock.
func (d *Dir) RecordHashLocked(rel string, data []byte) error {
	return d.UpdateStateLocked(func(s *State) error {
		if s.Hashes == nil {
			s.Hashes = map[string]string{}
		}
		s.Hashes[filepath.ToSlash(rel)] = HashFile(data)
		return nil
	})
}

// RecordHash is RecordHashLocked for a caller without the lock.
func (d *Dir) RecordHash(rel string, data []byte) error {
	return WithLock(CardsLockPath(d.Root), func() error { return d.RecordHashLocked(rel, data) })
}

// ForgetRemoved drops the recorded hashes of rels that are still missing, so
// that a removed card or config.yaml is reported once.
func (d *Dir) ForgetRemoved(rels []string) error {
	if len(rels) == 0 {
		return nil
	}
	return WithLock(CardsLockPath(d.Root), func() error {
		return d.UpdateStateLocked(func(s *State) error {
			for _, rel := range rels {
				if _, err := os.Stat(d.Path(filepath.FromSlash(rel))); errors.Is(err, fs.ErrNotExist) {
					delete(s.Hashes, rel)
				}
			}
			return nil
		})
	})
}

// Change is a card or config.yaml that differs from what nod last wrote.
type Change struct {
	Path string // relative to the data directory
	Kind string // "changed", "added" or "removed"
}

// Changes compares the cards and config.yaml with the hashes nod saved when
// it wrote them (spec §10.2, layer 3). It only helps notice changes: a rewrite
// that also replaces state.json goes unseen.
func (d *Dir) Changes() ([]Change, error) {
	s, err := d.LoadState()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(d.Path("cards", "*.yaml"))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(d.Path("config.yaml")); err == nil {
		files = append(files, d.Path("config.yaml"))
	}
	seen := map[string]bool{}
	var out []Change
	for _, f := range files {
		rel, _ := filepath.Rel(d.Root, f)
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		want, ok := s.Hashes[rel]
		switch {
		case !ok:
			out = append(out, Change{Path: rel, Kind: "added"})
		case want != HashFile(b):
			out = append(out, Change{Path: rel, Kind: "changed"})
		}
	}
	for rel := range s.Hashes {
		if seen[rel] {
			continue
		}
		if _, err := os.Stat(d.Path(filepath.FromSlash(rel))); errors.Is(err, fs.ErrNotExist) {
			out = append(out, Change{Path: rel, Kind: "removed"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
