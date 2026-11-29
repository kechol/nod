package main

import (
	"bytes"
	"strings"
	"testing"
)

func runCLI(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, strings.NewReader(stdin), &out, &errOut)
	return out.String(), errOut.String(), code
}

func TestVersion(t *testing.T) {
	out, _, code := runCLI(t, "", "version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.HasPrefix(out, "nod ") || strings.TrimSpace(out) == "nod" {
		t.Fatalf("stdout = %q, want \"nod <version>\"", out)
	}
}

func TestVersionRejectsArguments(t *testing.T) {
	_, _, code := runCLI(t, "", "version", "extra")
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
}

func TestUnknownCommand(t *testing.T) {
	out, errOut, code := runCLI(t, "", "no-such-command")
	if code == 0 {
		t.Fatal("exit code = 0, want non-zero")
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
	if !strings.Contains(errOut, "Usage: nod") {
		t.Fatalf("stderr = %q, want usage", errOut)
	}
}

func TestNoArguments(t *testing.T) {
	_, errOut, code := runCLI(t, "")
	if code == 0 || !strings.Contains(errOut, "Usage: nod") {
		t.Fatalf("code = %d, stderr = %q; want non-zero and usage", code, errOut)
	}
}

func TestHelp(t *testing.T) {
	out, _, code := runCLI(t, "", "help")
	if code != 0 || !strings.Contains(out, "version") {
		t.Fatalf("code = %d, stdout = %q; want 0 and the command list", code, out)
	}
}
