// Package store owns nod's data directory: the event log, pending files,
// state.json and errors.log.
package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	dirPerm  = 0o700
	filePerm = 0o600

	eventsDir = "events"
	errorsLog = "errors.log"
)

// The agents whose calls nod judges, as --agent names them (D-099).
const (
	AgentClaude = "claude"
	AgentCodex  = "codex"
)

// Agents lists every agent, the default first.
var Agents = []string{AgentClaude, AgentCodex}

// ErrUnknownAgent means an agent name other than those in Agents.
var ErrUnknownAgent = errors.New("unknown agent")

// CheckAgent reports a name that is not one of Agents with ErrUnknownAgent.
func CheckAgent(agent string) error {
	if _, ok := agentRoots[agent]; ok {
		return nil
	}
	return fmt.Errorf("%w %q (want claude or codex)", ErrUnknownAgent, agent)
}

// agentRoots are the data directories under the home directory. Each agent
// has its own, and nothing is shared between them (spec §8.1, D-099).
var agentRoots = map[string][]string{
	AgentClaude: {".claude", "nod"},
	AgentCodex:  {".agents", "nod"},
}

// DefaultRoot returns the data directory of agent: ~/.claude/nod for Claude
// Code and ~/.agents/nod for Codex. The home directory comes from
// os.UserHomeDir, so tests isolate the directory through HOME.
func DefaultRoot(agent string) (string, error) {
	if err := CheckAgent(agent); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return agentRoot(home, agent), nil
}

func agentRoot(home, agent string) string {
	return filepath.Join(append([]string{home}, agentRoots[agent]...)...)
}

// DataRoots returns the data directories of every agent under home, which
// the hard rules keep every agent away from (spec §6.1, §10.2).
// It returns nothing when home is unknown.
func DataRoots(home string) []string {
	if home == "" {
		return nil
	}
	roots := make([]string, 0, len(Agents))
	for _, a := range Agents {
		roots = append(roots, agentRoot(home, a))
	}
	return roots
}

// HardDataDirs returns the data directories the hard rules keep every agent
// away from: d's own, which a test or an unknown home may place elsewhere,
// and every agent's under home (spec §6.1, §10.2).
func (d *Dir) HardDataDirs(home string) []string {
	return append([]string{d.Root}, DataRoots(home)...)
}

// Dir is an opened data directory.
type Dir struct {
	Root string
}

// Open creates root with 0700 if it does not exist and returns it.
func Open(root string) (*Dir, error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("data directory %q is not absolute", root)
	}
	if err := os.MkdirAll(root, dirPerm); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	return &Dir{Root: root}, nil
}

// Path joins elem under the data directory.
func (d *Dir) Path(elem ...string) string {
	return filepath.Join(append([]string{d.Root}, elem...)...)
}

// EnsureDir creates the directory rel under the data directory with 0700.
func (d *Dir) EnsureDir(rel ...string) (string, error) {
	p := d.Path(rel...)
	if err := os.MkdirAll(p, dirPerm); err != nil {
		return "", err
	}
	return p, nil
}

// EventFile returns the monthly event file for t, named by its UTC month.
func (d *Dir) EventFile(t time.Time) string {
	return d.Path(eventsDir, t.UTC().Format("2006-01")+".jsonl")
}

// AppendEvent writes ev as one JSON line to the event file of the month of t.
func (d *Dir) AppendEvent(t time.Time, ev any) error {
	line, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if bytes.ContainsAny(line, "\n") {
		return errors.New("encoded event contains a newline")
	}
	if _, err := d.EnsureDir(eventsDir); err != nil {
		return fmt.Errorf("create events directory: %w", err)
	}
	return appendLine(d.EventFile(t), append(line, '\n'))
}

// appendLine appends one complete line with a single write. The exclusive
// flock keeps lines from interleaving even where O_APPEND alone would not.
func appendLine(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, filePerm)
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return fmt.Errorf("lock %s: %w", filepath.Base(path), err)
	}
	_, werr := f.Write(line)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

// RemoveOldEvents removes every monthly event file whose UTC month ended
// more than days days before now, and returns their paths relative to the
// data directory, oldest first. days 0 or less removes nothing. Appends go
// to the current month's file, so a removed file has no writer.
func (d *Dir) RemoveOldEvents(now time.Time, days int) ([]string, error) {
	if days <= 0 {
		return nil, nil
	}
	files, err := filepath.Glob(d.Path(eventsDir, "*.jsonl"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	var removed []string
	for _, name := range files {
		month, err := time.Parse("2006-01", strings.TrimSuffix(filepath.Base(name), ".jsonl"))
		if err != nil || month.AddDate(0, 1, 0).After(cutoff) {
			continue
		}
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
		removed = append(removed, filepath.Join(eventsDir, filepath.Base(name)))
	}
	return removed, nil
}

// EachEventLine calls fn with every line of every monthly event file, oldest
// file first. Blank lines are skipped. Lines are not validated here.
func (d *Dir) EachEventLine(fn func(line []byte) error) error {
	files, err := filepath.Glob(d.Path(eventsDir, "*.jsonl"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, name := range files {
		if err := eachLine(name, fn); err != nil {
			return err
		}
	}
	return nil
}

func eachLine(name string, fn func([]byte) error) error {
	return eachLineFrom(name, 0, fn)
}

// eachLineFrom is eachLine starting at byte offset; above zero, the line
// the offset falls in is skipped.
func eachLineFrom(name string, offset int64, fn func([]byte) error) error {
	f, err := os.Open(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset-1, io.SeekStart); err != nil {
			return err
		}
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	if offset > 0 && !sc.Scan() {
		return sc.Err()
	}
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if err := fn(line); err != nil {
			return err
		}
	}
	return sc.Err()
}

// LogError appends one line to errors.log. Newlines in msg are replaced so that
// each error stays on one line.
func (d *Dir) LogError(t time.Time, msg string) error {
	msg = strings.NewReplacer("\r", " ", "\n", " ").Replace(msg)
	line := t.UTC().Format(time.RFC3339) + " " + msg + "\n"
	return appendLine(d.Path(errorsLog), []byte(line))
}
