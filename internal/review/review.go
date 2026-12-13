// Package review lists the automatic allows since the last review for the
// user to flag (spec §9.3), then shows proposals one at a time and applies
// the user's choice to the cards (spec §9.2). It uses standard input and
// output only.
package review

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/store"
)

// Editor opens path for the user to edit.
type Editor func(path string) error

// Session reviews the proposals of one data directory.
type Session struct {
	Dir    *store.Dir
	In     *bufio.Reader
	Out    io.Writer
	Edit   Editor
	Now    func() time.Time
	Escape func(string) string // makes untrusted text safe to print
	// Width is the terminal width that evidence lines are cut to; 0 leaves
	// them whole.
	Width int
}

// Summary counts what a session did.
type Summary struct {
	Approved, Edited, Skipped, Rejected int
}

// Run goes through the proposals in key order. End of input skips the rest.
func (s *Session) Run(props []*learn.Proposal) (Summary, error) {
	var sum Summary
	for i, p := range props {
		s.show(i+1, len(props), p)
		for {
			fmt.Fprint(s.Out, "[a]pprove, [e]dit, [s]kip, [r]eject, [v]iew all evidence? ")
			line, err := s.In.ReadString('\n')
			choice := strings.ToLower(strings.TrimSpace(line))
			if err != nil && choice == "" {
				fmt.Fprintln(s.Out)
				sum.Skipped += len(props) - i
				return sum, nil
			}
			switch choice {
			case "a":
				if err := s.apply(p, p.Card); err != nil {
					return sum, err
				}
				sum.Approved++
				fmt.Fprintf(s.Out, "Applied to the card of %s.\n\n", s.esc(p.Key))
			case "e":
				c, ok, err := s.edit(p)
				if err != nil {
					return sum, err
				}
				if !ok {
					continue
				}
				if err := s.apply(p, *c); err != nil {
					return sum, err
				}
				sum.Edited++
				fmt.Fprintf(s.Out, "Applied the edited card of %s.\n\n", s.esc(p.Key))
			case "s":
				sum.Skipped++
				fmt.Fprintln(s.Out, "Kept for later.")
				fmt.Fprintln(s.Out)
			case "r":
				if err := learn.Reject(s.Dir, p); err != nil {
					return sum, err
				}
				sum.Rejected++
				fmt.Fprintln(s.Out, "Rejected; these examples will not be proposed again.")
				fmt.Fprintln(s.Out)
			case "v":
				s.showEvidence(p, true)
				fmt.Fprintln(s.Out)
				continue
			default:
				continue
			}
			break
		}
	}
	return sum, nil
}

func (s *Session) esc(t string) string {
	if s.Escape == nil {
		return t
	}
	return s.Escape(t)
}

// maxEvidenceShown bounds the evidence groups shown with a proposal, so that
// the card diff stays on screen next to the question; v shows every group.
const maxEvidenceShown = 5

func (s *Session) show(n, total int, p *learn.Proposal) {
	w := func(format string, a ...any) { fmt.Fprintln(s.Out, s.esc(fmt.Sprintf(format, a...))) }
	w("Proposal %d/%d: %s", n, total, p.Key)
	if p.Summary != "" {
		w("  %s", p.Summary)
	}
	w("")
	s.showEvidence(p, false)
	if len(p.Dropped) > 0 {
		w("")
		w("Allow rules removed by the hard-rule check:")
		for _, d := range p.Dropped {
			w("  %s (%s)", d.Rule, d.Why)
		}
	}
	w("")
	current, err := (&card.Store{Root: s.Dir.Root}).Load(p.Key)
	if err != nil {
		w("The current card cannot be read: %v", err)
	}
	if current == nil {
		w("New card:")
	} else {
		w("Changes to the card:")
	}
	for _, line := range Diff(ruleLines(current), ruleLines(&p.Card)) {
		w("  %s", line)
	}
	s.showExamples(current, merge(p.Card, current))
	w("")
}

// showEvidence prints the evidence grouped by command, decision, reason and
// flag, ask groups first and then those seen most often. Unless all is set it
// shows at most maxEvidenceShown groups and leaves out the user's messages.
func (s *Session) showEvidence(p *learn.Proposal, all bool) {
	examples := make([]learn.Example, 0, len(p.Evidence))
	for _, e := range p.Evidence {
		examples = append(examples, learn.Example(e))
	}
	groups := learn.GroupEvidence(examples)
	learn.SortByPriority(groups)
	shown := groups
	header := fmt.Sprintf("Evidence (%d allowed, %d denied):", p.Counts.Allowed, p.Counts.Denied)
	if !all && len(groups) > maxEvidenceShown {
		shown = groups[:maxEvidenceShown]
		header = fmt.Sprintf("Evidence (%d allowed, %d denied; %d of %d shown, v shows all):", p.Counts.Allowed, p.Counts.Denied, len(shown), len(groups))
	}
	fmt.Fprintln(s.Out, s.esc(header))
	for _, g := range shown {
		count := ""
		if len(g.Members) > 1 {
			count = fmt.Sprintf("×%d", len(g.Members))
		}
		s.line("  " + padRight(label(g.Example), 5) + "  " + padLeft(count, 3) + "  " + exampleText(g.Cmd, g.Reason))
		if all && g.Context != "" {
			s.line(strings.Repeat(" ", 14) + "context: " + g.Context)
		}
	}
}

// showExamples summarizes how the card's examples change when the proposal
// is applied, and lists every example it removes.
func (s *Session) showExamples(current *card.Card, next card.Card) {
	var before []card.Example
	if current != nil {
		before = current.Examples
	}
	kept := 0
	for _, e := range next.Examples {
		if slices.Contains(before, e) {
			kept++
		}
	}
	var removed []card.Example
	for _, e := range before {
		if !next.HasExample(e) {
			removed = append(removed, e)
		}
	}
	var parts []string
	for _, c := range []struct {
		n    int
		what string
	}{{kept, "kept"}, {len(next.Examples) - kept, "added"}, {len(removed), "removed"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.what))
		}
	}
	if len(parts) == 0 {
		return
	}
	fmt.Fprintln(s.Out, s.esc("  examples: "+strings.Join(parts, ", ")))
	for _, e := range removed {
		s.line("  - " + padRight(label(learn.Example{Decision: e.Decision, By: e.By}), 5) + "  " + exampleText(e.Cmd, e.Reason))
	}
}

// line prints recorded text escaped and cut to the terminal width.
func (s *Session) line(t string) {
	fmt.Fprintln(s.Out, cut(s.esc(t), s.Width))
}

// label names an example's decision; a flag is an ask the user reported.
func label(e learn.Example) string {
	if e.By == card.ByFlag {
		return card.ByFlag
	}
	return e.Decision
}

func exampleText(cmd, reason string) string {
	if reason == "" {
		return cmd
	}
	return cmd + " — " + reason
}

// ruleLines renders the parts of a card a proposal changes line by line:
// examples are summarized instead (showExamples).
func ruleLines(c *card.Card) []string {
	if c == nil {
		return nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	err := enc.Encode(struct {
		Key   string   `yaml:"key"`
		Allow []string `yaml:"allow"`
		Ask   []string `yaml:"ask"`
		Notes string   `yaml:"notes,omitempty"`
	}{c.Key, c.Allow, c.Ask, c.Notes})
	if err != nil || enc.Close() != nil {
		return nil
	}
	return lines(buf.Bytes())
}

// merge is the card that applying c writes over current: examples added to
// the card after the proposal was made (denials and flags) are kept.
func merge(c card.Card, current *card.Card) card.Card {
	next := c
	next.Examples = append([]card.Example(nil), c.Examples...)
	if current != nil {
		for _, e := range current.Examples {
			if !next.HasExample(e) {
				next.Examples = append(next.Examples, e)
			}
		}
	}
	next.TrimExamples(card.MaxExamples)
	return next
}

// apply writes c as the card of p.Key under the lock, as merge combines it
// with the card on disk, and removes the proposal.
func (s *Session) apply(p *learn.Proposal, c card.Card) error {
	store := &card.Store{Root: s.Dir.Root, Now: s.Now}
	err := store.Update(p.Key, func(current *card.Card) (*card.Card, error) {
		next := merge(c, current)
		next.Key = p.Key
		return &next, nil
	})
	if err != nil {
		return err
	}
	return learn.RemoveProposal(s.Dir.Root, p.Key)
}

// edit lets the user change the proposed card. ok is false when the user
// gave up on an invalid card and should choose again.
func (s *Session) edit(p *learn.Proposal) (*card.Card, bool, error) {
	content, err := p.Card.Marshal()
	if err != nil {
		return nil, false, err
	}
	if _, err := s.Dir.EnsureDir("proposals"); err != nil {
		return nil, false, err
	}
	tmp, err := os.CreateTemp(s.Dir.Path("proposals"), ".edit-"+card.Slug(p.Key)+"-*.yaml")
	if err != nil {
		return nil, false, err
	}
	path := tmp.Name()
	tmp.Close()
	defer os.Remove(path)
	for {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return nil, false, err
		}
		if err := s.Edit(path); err != nil {
			return nil, false, err
		}
		edited, err := os.ReadFile(path)
		if err != nil {
			return nil, false, err
		}
		c, perr := card.Parse(edited)
		if perr == nil && c.Key != p.Key {
			perr = fmt.Errorf("key must stay %q", p.Key)
		}
		if perr == nil {
			return c, true, nil
		}
		fmt.Fprintf(s.Out, "The card is not valid: %s\n", s.esc(perr.Error()))
		fmt.Fprint(s.Out, "Edit again? [Y/n] ")
		answer, rerr := s.In.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a == "n" || a == "no" || rerr != nil && a == "" {
			return nil, false, nil
		}
		content = edited
	}
}

func lines(b []byte) []string {
	t := strings.TrimRight(string(b), "\n")
	if t == "" {
		return nil
	}
	return strings.Split(t, "\n")
}

// Diff returns a line diff of a and b with "- ", "+ " and "  " prefixes.
func Diff(a, b []string) []string {
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out = append(out, "  "+a[i])
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, "- "+a[i])
			i++
		default:
			out = append(out, "+ "+b[j])
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, "- "+a[i])
	}
	for ; j < m; j++ {
		out = append(out, "+ "+b[j])
	}
	return out
}
