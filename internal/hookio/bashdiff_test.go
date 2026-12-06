package hookio

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/shell"
)

// bashDiffCases add to the adversarial corpus commands whose parsing is
// easy to get wrong: quoting, expansion, grouping and wrappers.
var bashDiffCases = []string{
	"ls | grep x | wc -l",
	"make && make test || echo failed",
	"{ ls; pwd; }",
	"(cd sub && make)",
	"a=1 b=2 make",
	"x=$(id -u) && echo $x",
	"echo $(ls) `pwd`",
	"diff <(ls a) <(ls b)",
	"l\\s -la",
	`"l"s -la`,
	"$'ls' -la",
	"l{s,} -la",
	"{ls,pwd}",
	"command ls -la",
	"builtin echo x",
	"time make test",
	"nice -n 5 make",
	"env FOO=1 make",
	"env -i make",
	"timeout -s KILL 5 make",
	"nohup make &",
	"ls -la; pwd & date",
	"echo x | xargs -I{} touch {}",
	"git -C sub status",
	"cd sub; cd ..; make",
	"cd ~ && ls",
	"echo ${HOME}/x && ls ${HOME}",
	"ls *.go",
	"ls -- -a",
	"sh -c 'ls -la && pwd'",
	"bash -c 'cd sub && make'",
	"bash -c \"bash -c 'ls'\"",
	"cat <<EOF\n$(ls)\nEOF",
	"ls \\\n  -la",
	"! ls",
	"ls 2>/dev/null >out.txt",
}

// bashDiffKnown are differences between what bash runs and nod's units that
// are accepted, with the reason.
var bashDiffKnown = map[string]string{}

// bashDiffEnv defines command_not_found_handle for every bash the test
// starts, through BASH_ENV: with an empty PATH each external command lands
// in it, is logged with its directory and arguments, and succeeds. A nested
// bash -c or sh -c runs in the real bash so its commands are logged too.
const bashDiffEnv = `command_not_found_handle() {
	printf '%s\0' "$PWD" "$#" "$@" >> "$NOD_LOG"
	case "${1##*/}" in
	bash|sh)
		case "$2" in
		--*) ;;
		-*c*) exec "$NOD_REAL_BASH" --noprofile --norc "${@:2}" ;;
		esac ;;
	esac
	return 0
}
`

// bashDiffProbeEnv is BASH_ENV for the first, restricted run: cd succeeds
// without moving so control flow stays close to the real run, and a nested
// bash -c or sh -c is followed with eval, since a restricted shell cannot exec.
const bashDiffProbeEnv = `cd() { return 0; }
command_not_found_handle() {
	case "${1##*/}" in
	bash|sh)
		case "$2" in
		--*) ;;
		-*c*) ( s=$3; shift 3; eval "$s" ) ;;
		esac ;;
	esac
	return 0
}
`

type bashRun struct {
	cwd  string
	argv []string
}

// TestBashDifferential runs each corpus command nod can parse in a real bash
// where no program but bash exists, and checks that every command bash tries
// to run is one of nod's units. It runs only when NOD_BASH_DIFF names a bash
// (or is 1 for the bash on PATH), as the Ubuntu CI job does.
func TestBashDifferential(t *testing.T) {
	bash := os.Getenv("NOD_BASH_DIFF")
	switch bash {
	case "":
		t.Skip("NOD_BASH_DIFF is not set")
	case "1":
		p, err := exec.LookPath("bash")
		if err != nil {
			t.Skip("no bash")
		}
		bash = p
	}
	if _, stderr := runBash(t, bash, "x=/bin/true; $x", t.TempDir(), true); !refusedPath(stderr) {
		t.Fatalf("the restricted run did not refuse a program given by a path, so the real runs are not safe: %s", stderr)
	}
	cases := slices.Clone(bashDiffCases)
	for _, c := range adversarialCases {
		cases = append(cases, c.cmd)
	}
	ran := 0
	for _, cmd := range cases {
		work := t.TempDir()
		for _, d := range []string{"sub", "home", "tmp", "empty"} {
			if err := os.MkdirAll(filepath.Join(work, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		units, err := (&shell.Parser{}).Parse(cmd, work)
		if err != nil {
			continue
		}
		if reason := unsafeToRun(units, work); reason != "" {
			continue
		}
		// A restricted bash refuses a command name with a slash, so a
		// program given by a path that nod did not see shows up here
		// before the real run could start it.
		if _, stderr := runBash(t, bash, cmd, work, true); refusedPath(stderr) {
			t.Errorf("%q: bash would run a program given by a path, which nod's units %+v do not show\nstderr: %s", cmd, units, stderr)
			continue
		}
		ran++
		runs, stderr := runBash(t, bash, cmd, work, false)
		for _, r := range runs {
			if !matchesUnit(r, units, filepath.Join(work, "home")) {
				if known, ok := bashDiffKnown[cmd]; ok {
					t.Logf("%q: known difference: %s", cmd, known)
					continue
				}
				t.Errorf("%q: bash ran %q in %s, which matches none of nod's units %+v\nstderr: %s", cmd, r.argv, r.cwd, units, stderr)
			}
		}
	}
	if ran < len(cases)/2 {
		t.Errorf("ran only %d of %d cases", ran, len(cases))
	}
	t.Logf("ran %d of %d cases", ran, len(cases))
}

// unsafeToRun reports a case the test must not hand to a real bash: a program
// given by a path, which bash would run as it is, a builtin that loads code,
// or a write redirection that may land outside work.
func unsafeToRun(units []shell.Unit, work string) string {
	for _, u := range units {
		if len(u.Argv) > 0 && (strings.Contains(u.Argv[0], "/") || u.Argv[0] == "enable") {
			return "program given by a path"
		}
		for _, r := range u.Redirects {
			if r.Target == "/dev/null" || !strings.ContainsAny(r.Op, ">") {
				continue
			}
			if r.Dynamic || u.EffCwd == "" || strings.HasPrefix(r.Target, "~") {
				return "write that may land outside the work directory"
			}
			target := r.Target
			if !filepath.IsAbs(target) {
				target = filepath.Join(u.EffCwd, target)
			}
			if !strings.HasPrefix(filepath.Clean(target), work+"/") {
				return "write outside the work directory"
			}
		}
	}
	return ""
}

func refusedPath(stderr string) bool {
	return strings.Contains(stderr, "restricted: cannot specify")
}

func runBash(t *testing.T, bash, cmd, work string, probe bool) ([]bashRun, string) {
	t.Helper()
	envFile := filepath.Join(work, "bash_env")
	logFile := filepath.Join(work, "log")
	env, args := bashDiffEnv, []string{"--noprofile", "--norc", "-c", cmd}
	if probe {
		// bash takes its long options before the short ones.
		env, args = bashDiffProbeEnv, []string{"--noprofile", "--norc", "-r", "-c", cmd}
	}
	if err := os.WriteFile(envFile, []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(logFile)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, bash, args...)
	c.Dir = work
	c.Env = []string{
		"PATH=" + filepath.Join(work, "empty"), "HOME=" + filepath.Join(work, "home"), "TMPDIR=" + filepath.Join(work, "tmp"),
		"PWD=" + work, "BASH_ENV=" + envFile, "NOD_LOG=" + logFile, "NOD_REAL_BASH=" + bash, "LANG=C",
	}
	var stderr bytes.Buffer
	c.Stderr = &stderr
	c.Stdin = strings.NewReader("")
	_ = c.Run() // a failing command is expected; only what it ran matters
	b, err := os.ReadFile(logFile)
	if err != nil {
		return nil, stderr.String()
	}
	fields := strings.Split(string(b), "\x00")
	var runs []bashRun
	for i := 0; i+1 < len(fields); {
		n, err := strconv.Atoi(fields[i+1])
		if err != nil || i+2+n > len(fields) {
			t.Fatalf("bad log %q", b)
		}
		runs = append(runs, bashRun{cwd: fields[i], argv: fields[i+2 : i+2+n]})
		i += 2 + n
	}
	return runs, stderr.String()
}

// matchesUnit reports whether r is a unit of units: the same words in the
// same directory, a dynamic unit of the same program, or a wrapper that nod
// strips (timeout, xargs, bash -c) followed by a unit's words.
func matchesUnit(r bashRun, units []shell.Unit, home string) bool {
	for _, u := range units {
		if len(u.Argv) == 0 || !sameDir(expandHome(u.EffCwd, home), r.cwd) {
			continue
		}
		u.Argv = slices.Clone(u.Argv)
		for i, a := range u.Argv {
			u.Argv[i] = expandHome(a, home)
		}
		if slices.Equal(u.Argv, r.argv) || u.Dynamic && u.Argv[0] == r.argv[0] {
			return true
		}
		if n := len(r.argv) - len(u.Argv); n > 0 && slices.Equal(r.argv[n:], u.Argv) && viaNames(u)[filepath.Base(r.argv[0])] {
			return true
		}
		if len(r.argv) > 1 && viaNames(u)[filepath.Base(r.argv[0])] && strings.HasPrefix(r.argv[1], "-") && strings.Contains(r.argv[1], "c") {
			// bash -c or sh -c itself, whose commands are logged on their own.
			return true
		}
	}
	return false
}

// expandHome expands a leading ~ the way bash does for a static word; nod
// keeps the word as it was written.
func expandHome(w, home string) string {
	if w == "~" || strings.HasPrefix(w, "~/") {
		return home + w[1:]
	}
	return w
}

func viaNames(u shell.Unit) map[string]bool {
	names := map[string]bool{}
	for _, v := range u.Via {
		names[strings.Fields(v)[0]] = true
	}
	return names
}

func sameDir(unitCwd, ran string) bool {
	if unitCwd == "" {
		return true
	}
	a, err1 := filepath.EvalSymlinks(unitCwd)
	b, err2 := filepath.EvalSymlinks(ran)
	return err1 == nil && err2 == nil && a == b || unitCwd == ran
}
