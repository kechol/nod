package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kechol/nod/internal/card"
)

func runCard(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("card")
	agent := addAgentFlag(fs)
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	args = fs.Args()
	if len(args) == 0 || args[0] != "edit" {
		return usageError(stderr, "card", "")
	}
	// Options may also follow edit, as in nod card edit --agent codex
	// 'git push' or nod card edit --help. No key starts with "-".
	if code, ok := parseArgs(fs, args[1:], stdout, stderr); !ok {
		return code
	}
	args = fs.Args()
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return usageError(stderr, "card", "")
	}
	if code, ok := checkAgent(stderr, "card", *agent); !ok {
		return code
	}
	return cardEdit(*agent, args[0], stdin, stdout, stderr)
}

func cardTemplate(key string) []byte {
	c := &card.Card{Key: key}
	b, _ := c.Marshal()
	return append([]byte(`# Card for one key. Lines starting with # are ignored.
# allow: what nod may allow automatically. Leave it empty to always ask.
# ask: what must always ask. examples: past decisions (decision: allow or ask,
# by: user or flag, at: YYYY-MM-DD).
`), b...)
}

func cardEdit(agent, key string, stdin io.Reader, stdout, stderr io.Writer) int {
	dir, err := openDataDir(agent)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	store := &card.Store{Root: dir.Root, Now: time.Now}
	path := card.Path(dir.Root, key)
	original, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	if original != nil {
		if c, err := card.Parse(original); err == nil && c.Key != key {
			fmt.Fprintf(stderr, "nod: %s holds the card of %q, not %q\n", filepath.Base(path), c.Key, key)
			return 1
		}
	}
	content := original
	if content == nil {
		content = cardTemplate(key)
	}
	initial := content

	if _, err := dir.EnsureDir("cards"); err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	tmp, err := os.CreateTemp(dir.Path("cards"), ".edit-"+card.Slug(key)+"-*.yaml")
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	in := bufio.NewReader(stdin)
	for {
		if err := os.WriteFile(tmpPath, content, 0o600); err != nil {
			fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
			return 1
		}
		if err := runEditor(tmpPath, stderr); err != nil {
			fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
			return 1
		}
		edited, err := os.ReadFile(tmpPath)
		if err != nil {
			fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
			return 1
		}
		if bytes.Equal(edited, initial) {
			fmt.Fprintln(stdout, "No changes.")
			return 0
		}
		c, perr := card.Parse(edited)
		if perr == nil && c.Key != key {
			perr = fmt.Errorf("key must stay %q", key)
		}
		if perr == nil {
			c.TrimExamples(card.MaxExamples)
			if err := store.ReplaceIf(c, original); err != nil {
				if errors.Is(err, card.ErrChanged) {
					err = errors.New("the card changed while you were editing it; run nod card edit again")
				}
				fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
				return 1
			}
			fmt.Fprintf(stdout, "Saved %s\n", path)
			return 0
		}
		fmt.Fprintf(stderr, "nod: the card is not valid: %s\n", printableLines(perr.Error()))
		fmt.Fprint(stderr, "Edit again? [Y/n] ")
		answer, rerr := in.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a == "n" || a == "no" || rerr != nil && a == "" {
			fmt.Fprintln(stderr, "nod: card not saved")
			return 1
		}
		content = edited
	}
}

// runEditor opens path in $VISUAL or $EDITOR (vi if neither is set). The
// variable may hold arguments, so it runs through sh.
func runEditor(path string, stderr io.Writer) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("editor %q failed: %w", editor, err)
	}
	return nil
}
