package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeEventFiles creates monthly event files, one for a month long past
// and one for the current month, and returns their paths.
func writeEventFiles(t *testing.T, dataDir string) (old, current string) {
	t.Helper()
	dir := filepath.Join(dataDir, "events")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old = filepath.Join(dir, "2020-01.jsonl")
	current = filepath.Join(dir, time.Now().UTC().Format("2006-01")+".jsonl")
	for _, p := range []string{old, current} {
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return old, current
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestGCRemovesOldEventFiles(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "retention_days: 30\n")
	old, current := writeEventFiles(t, dataDir)
	out, errOut, code := runCLI(t, "", "gc")
	if code != 0 || errOut != "" || out != "Removed events/2020-01.jsonl\n" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if exists(old) || !exists(current) {
		t.Fatalf("old kept %v, current kept %v", exists(old), exists(current))
	}
	if out, _, code := runCLI(t, "", "gc"); code != 0 || !strings.Contains(out, "No event file is older than retention_days (30)") {
		t.Fatalf("second run: code %d, stdout %q", code, out)
	}
}

func TestGCKeepsEventsWhenRetentionIsOffOrConfigIsInvalid(t *testing.T) {
	for name, cfg := range map[string]string{"retention 0": "retention_days: 0\n", "invalid config": "retention_days: oops\n"} {
		t.Run(name, func(t *testing.T) {
			dataDir := isolateHome(t)
			writeConfig(t, dataDir, cfg)
			old, _ := writeEventFiles(t, dataDir)
			runCLI(t, "", "gc")
			if !exists(old) {
				t.Fatal("an event file was removed")
			}
		})
	}
}

func TestSessionEndRemovesOldEventsOnceADay(t *testing.T) {
	dataDir := isolateHome(t)
	old, current := writeEventFiles(t, dataDir)
	runHookOK(t, hookEvent(t, "SessionEnd", "s1", "", "", ""))
	if exists(old) || !exists(current) {
		t.Fatalf("old kept %v, current kept %v", exists(old), exists(current))
	}
	// Later sessions on the same day leave event files alone.
	old, _ = writeEventFiles(t, dataDir)
	runHookOK(t, hookEvent(t, "SessionEnd", "s2", "", "", ""))
	if !exists(old) {
		t.Fatal("removed twice on one day")
	}
}

func TestSessionEndKeepsEventsWhenConfigIsInvalid(t *testing.T) {
	dataDir := isolateHome(t)
	writeConfig(t, dataDir, "retention_days: oops\n")
	old, _ := writeEventFiles(t, dataDir)
	runCLI(t, hookEvent(t, "SessionEnd", "s1", "", "", ""), "hook")
	if !exists(old) {
		t.Fatal("an event file was removed on default settings")
	}
}
