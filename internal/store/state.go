package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

const stateFile = "state.json"

// State is state.json: bookkeeping that nod keeps between runs. Each field
// belongs to one feature.
type State struct {
	// NoKeyNoticeOn is the local date (YYYY-MM-DD) on which a backend that
	// cannot run (no API key, no claude command) was last logged to errors.log.
	NoKeyNoticeOn string `json:"no_key_notice_on,omitempty"`
	// LearnPosition is the ID of the last outcome or flag event that learning
	// has turned into proposals. Event IDs sort by time.
	LearnPosition string `json:"learn_position,omitempty"`
	// ReviewPosition is the ID of the newest automatic allow that nod review
	// has listed for flagging.
	ReviewPosition string `json:"review_position,omitempty"`
	// RetentionOn is the local date (YYYY-MM-DD) on which the SessionEnd hook
	// last removed old event files.
	RetentionOn string `json:"retention_on,omitempty"`
	// Rejected maps a key to the event IDs of the evidence behind proposals
	// rejected in nod review; they are never proposed again for that key.
	Rejected map[string][]string `json:"rejected,omitempty"`
	// Hashes maps a file nod wrote (cards/<slug>.yaml, config.yaml),
	// relative to the data directory, to the sha256 of what it wrote.
	Hashes map[string]string `json:"hashes,omitempty"`
}

// LoadState reads state.json; a missing file is an empty state.
func (d *Dir) LoadState() (*State, error) {
	b, err := os.ReadFile(d.Path(stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return &State{}, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("decode state.json: %w", err)
	}
	return &s, nil
}

// UpdateState applies fn to state.json under the cards lock and writes it
// back through a temporary file and rename. A state.json that does not decode
// is replaced.
func (d *Dir) UpdateState(fn func(s *State) error) error {
	return WithLock(CardsLockPath(d.Root), func() error { return d.UpdateStateLocked(fn) })
}

// UpdateStateLocked is UpdateState for a caller that already holds the cards
// lock.
func (d *Dir) UpdateStateLocked(fn func(s *State) error) error {
	s, err := d.LoadState()
	if err != nil {
		s = &State{}
	}
	if err := fn(s); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(d.Path(stateFile), append(b, '\n'))
}
