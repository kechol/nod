package main

import (
	"strings"
	"testing"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/store"
)

func TestFlagAddsAskExample(t *testing.T) {
	dataDir := isolateHome(t)
	writeCard(t, dataDir, "git-push", cardGitPush)
	writeCard(t, dataDir, "make-test", cardMakeTest)
	r := bashRequest("R1", "2026-11-29T10:00:00.000Z", "git push origin main && make test", "judge_allow", "git push", "make test")
	r.Decision = "allow"
	r.UserContext = []string{"run the tests", "ship it"}
	r.Judge = &store.JudgeRecord{Allowed: true, Units: []store.JudgeUnit{{Key: "git push", Decision: "allow"}, {Key: "make test", Decision: "allow"}}}
	appendEvents(t, dataDir, r)

	out, errOut, code := runCLI(t, "", "flag", "-m", "main is pushed by humans", "R1")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "Flagged R1.") || !strings.Contains(out, "card of git push") || !strings.Contains(out, "card of make test") {
		t.Fatalf("stdout = %q", out)
	}
	for _, key := range []string{"git push", "make test"} {
		c, err := (&card.Store{Root: dataDir}).Load(key)
		if err != nil || c == nil || len(c.Examples) != 1 {
			t.Fatalf("%s: %+v %v", key, c, err)
		}
		e := c.Examples[0]
		if e.By != "flag" || e.Decision != "ask" || e.Cmd != "git push origin main && make test" || e.Context != "ship it" || e.Reason != "main is pushed by humans" {
			t.Fatalf("%s example = %+v", key, e)
		}
	}
	evs := readEvents(t, dataDir)
	flag := evs[len(evs)-1]
	if flag["type"] != "flag" || flag["request_id"] != "R1" || flag["note"] != "main is pushed by humans" {
		t.Fatalf("flag event = %#v", flag)
	}
	// nod log reads flag lines without counting them as unreadable.
	if _, errOut, _ := runCLI(t, "", "log"); strings.Contains(errOut, "skipped") {
		t.Fatalf("log stderr = %q", errOut)
	}
}

func TestFlagJudgeAskAttributesToAskedKeys(t *testing.T) {
	dataDir := isolateHome(t)
	writeCard(t, dataDir, "git-push", cardGitPush)
	writeCard(t, dataDir, "make-test", cardMakeTest)
	r := bashRequest("R1", "2026-11-29T10:00:00.000Z", "git push && make test", "judge_ask", "git push", "make test")
	r.Judge = &store.JudgeRecord{Units: []store.JudgeUnit{{Key: "git push", Decision: "ask"}, {Key: "make test", Decision: "allow"}}}
	appendEvents(t, dataDir, r)
	if _, _, code := runCLI(t, "", "flag", "R1"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	gp, _ := (&card.Store{Root: dataDir}).Load("git push")
	mt, _ := (&card.Store{Root: dataDir}).Load("make test")
	if len(gp.Examples) != 1 || len(mt.Examples) != 0 {
		t.Fatalf("git push %+v, make test %+v", gp.Examples, mt.Examples)
	}
}

func TestFlagWithoutCard(t *testing.T) {
	dataDir := isolateHome(t)
	r := bashRequest("R1", "2026-11-29T10:00:00.000Z", "make deploy", "record", "make deploy")
	appendEvents(t, dataDir, r)
	out, _, code := runCLI(t, "", "flag", "R1")
	if code != 0 || !strings.Contains(out, "No card for make deploy") {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	if c, _ := (&card.Store{Root: dataDir}).Load("make deploy"); c != nil {
		t.Fatal("flag created a card")
	}
	if evs := readEvents(t, dataDir); evs[len(evs)-1]["type"] != "flag" {
		t.Fatal("flag not recorded")
	}
}

func TestFlagHardRuleRequestChangesNoCard(t *testing.T) {
	dataDir := isolateHome(t)
	writeCard(t, dataDir, "sudo", "key: sudo\nallow: [x]\n")
	appendEvents(t, dataDir, bashRequest("R1", "2026-11-29T10:00:00.000Z", "sudo ls", "hard:privilege", "sudo"))
	out, _, code := runCLI(t, "", "flag", "R1")
	if code != 0 || !strings.Contains(out, "no card was changed") {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	if c, _ := (&card.Store{Root: dataDir}).Load("sudo"); len(c.Examples) != 0 {
		t.Fatalf("examples = %+v", c.Examples)
	}
}

func TestFlagUnknownRequest(t *testing.T) {
	dataDir := isolateHome(t)
	appendEvents(t, dataDir, bashRequest("R1", "2026-11-29T10:00:00.000Z", "ls", "record", "ls"))
	_, errOut, code := runCLI(t, "", "flag", "NOPE")
	if code == 0 || !strings.Contains(errOut, "no request NOPE") {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if evs := readEvents(t, dataDir); len(evs) != 1 {
		t.Fatalf("events = %#v", evs)
	}
	for _, args := range [][]string{{"flag"}, {"flag", "a", "b"}} {
		if _, _, code := runCLI(t, "", args...); code == 0 {
			t.Errorf("%v exited 0", args)
		}
	}
}
