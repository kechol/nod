package review

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/store"
)

// maxAllowsShown bounds the automatic allows listed in one review; older ones
// are counted and passed over.
const maxAllowsShown = 50

// autoAllows returns the automatic allows recorded after the request ID
// after that are not flagged yet, oldest first: at most maxAllowsShown of the
// newest, and how many older ones were passed over. after is "" before the
// first review.
func autoAllows(evs *store.Events, after string) (allows []*store.Request, older int) {
	flagged := map[string]bool{}
	for _, f := range evs.Flags {
		flagged[f.RequestID] = true
	}
	for _, r := range evs.Requests {
		if r.Decision == store.DecisionAllow && r.ID > after && !flagged[r.ID] {
			allows = append(allows, r)
		}
	}
	if n := len(allows) - maxAllowsShown; n > 0 {
		return allows[n:], n
	}
	return allows, 0
}

// flagResult tells which attributed keys got an ask example and which had no
// card; learning still reads the flag event for those.
type flagResult struct {
	Added, Without []string
}

// flagAllow records that the automatic allow r was wrong (spec §9.3): a flag event
// with note, and an ask example on the existing card of every attributed key.
// A card that cannot be written does not stop the others; its error is
// returned with theirs.
func flagAllow(dir *store.Dir, r *store.Request, note string, now time.Time) (flagResult, error) {
	var res flagResult
	if err := dir.AppendEvent(now, &store.Flag{Type: store.TypeFlag, ID: store.NewID(now), RequestID: r.ID, TS: store.FormatTime(now), Note: note}); err != nil {
		return res, err
	}
	ex := card.Example{Cmd: learn.CommandText(r), Context: lastOf(r.UserContext), Decision: card.DecisionAsk, Reason: note, By: card.ByFlag, At: now.Local().Format(card.DateFormat)}
	cards := &card.Store{Root: dir.Root, Now: func() time.Time { return now }}
	var errs []error
	for _, k := range r.AttributedKeys() {
		added, err := cards.AppendExample(k, ex, card.MaxExamples)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("card of %s: %w", k, err))
		case added:
			res.Added = append(res.Added, k)
		default:
			res.Without = append(res.Without, k)
		}
	}
	return res, errors.Join(errs...)
}

func lastOf(msgs []string) string {
	if len(msgs) == 0 {
		return ""
	}
	return msgs[len(msgs)-1]
}

// ReviewAllows lists the automatic allows recorded since the last review and
// flags the ones the user names. An answer, even an empty one, moves the
// review position past the listed allows; end of input leaves it, so they
// are listed again next time.
func (s *Session) ReviewAllows(evs *store.Events) error {
	st, err := s.Dir.LoadState()
	if err != nil {
		return err
	}
	allows, older := autoAllows(evs, st.ReviewPosition)
	if len(allows) == 0 {
		return nil
	}
	fmt.Fprintln(s.Out, "Automatic allows since the last review:")
	for i, r := range allows {
		at := r.TS
		if t, err := time.Parse(time.RFC3339Nano, r.TS); err == nil {
			at = t.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(s.Out, "  %d. %s  %s\n", i+1, s.esc(at), s.esc(learn.CommandText(r)))
	}
	if older > 0 {
		fmt.Fprintf(s.Out, "  (%d older automatic allows not shown)\n", older)
	}
	var picked []int
	for {
		fmt.Fprint(s.Out, "Numbers of allows that were wrong (e.g. 2 5), or Enter for none: ")
		line, err := s.In.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			fmt.Fprintln(s.Out)
			return nil
		}
		if picked = parseNumbers(line, len(allows)); picked != nil {
			break
		}
	}
	for _, n := range picked {
		r := allows[n-1]
		fmt.Fprintf(s.Out, "Why was %d wrong? ", n)
		note, _ := s.In.ReadString('\n')
		res, err := flagAllow(s.Dir, r, strings.TrimSpace(note), s.Now())
		if err != nil {
			return err
		}
		fmt.Fprintf(s.Out, "Flagged %s.\n", r.ID)
		for _, k := range res.Added {
			fmt.Fprintf(s.Out, "Added an ask example to the card of %s.\n", s.esc(k))
		}
		if len(res.Without) > 0 {
			fmt.Fprintf(s.Out, "No card for %s; learning gets the flag.\n", s.esc(strings.Join(res.Without, ", ")))
		}
	}
	fmt.Fprintln(s.Out)
	newest := allows[len(allows)-1].ID
	return s.Dir.UpdateState(func(st *store.State) error {
		if newest > st.ReviewPosition {
			st.ReviewPosition = newest
		}
		return nil
	})
}

// parseNumbers reads the numbers 1 to max separated by spaces or commas,
// each once in the order given. An empty line gives an empty, non-nil slice;
// anything else that does not parse gives nil.
func parseNumbers(line string, max int) []int {
	picked := []int{}
	seen := map[int]bool{}
	for _, f := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' }) {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > max {
			return nil
		}
		if !seen[n] {
			seen[n] = true
			picked = append(picked, n)
		}
	}
	return picked
}
