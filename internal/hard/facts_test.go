package hard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

func factsFor(t *testing.T, cmd, cwd string, e Env) []store.Fact {
	t.Helper()
	units, err := shell.Parse(cmd, cwd)
	if err != nil {
		t.Fatalf("Parse(%q): %v", cmd, err)
	}
	return Facts(units, e)
}

// facts formats fs as unit:kind:value=detail for comparison.
func facts(fs []store.Fact) string {
	var out []string
	for _, f := range fs {
		s := string(rune('0'+f.Unit)) + ":" + f.Kind + ":" + f.Value
		if f.Detail != "" {
			s += "=" + f.Detail
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// TestZoneOfARootAboveHome covers a session started in the home directory
// outside a repository: its cwd stands in for the project root.
func TestZoneOfARootAboveHome(t *testing.T) {
	home := t.TempDir()
	e := Env{Home: home, ProjectRoot: home}
	if got := facts(factsFor(t, "cat ./notes.txt", home, e)); got != "0:zone:./notes.txt=home" {
		t.Errorf("got %s", got)
	}
}

func TestFacts(t *testing.T) {
	base := t.TempDir()
	users := filepath.Join(base, "users")
	home := filepath.Join(users, "u")
	proj := filepath.Join(home, "proj")
	bin := filepath.Join(base, "bin")
	tmp := filepath.Join(base, "tmp")
	for _, d := range []string{filepath.Join(proj, ".git"), filepath.Join(users, "other"), bin, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlink(t, home, filepath.Join(proj, "up"))
	e := Env{Home: home, ProjectRoot: proj, DataDirs: []string{filepath.Join(home, ".claude", "nod")}, TmpDir: tmp, Path: bin}
	other := filepath.Join(users, "other", "notes")
	gitBin := filepath.Join(bin, "git")

	for _, c := range []struct{ cmd, want string }{
		{"cat ./a.txt " + tmp + "/b ~/notes ~/.ssh/config /etc/hosts " + other, "0:zone:./a.txt=project 0:zone:" + tmp + "/b=scratch 0:zone:~/notes=home 0:zone:~/.ssh/config=sensitive 0:zone:/etc/hosts=system 0:zone:" + other + "=sensitive"},
		{"cat /usr/share/dict/words", "0:zone:/usr/share/dict/words=system"},
		{"cat .git/config ~/.zshrc", "0:zone:.git/config=sensitive 0:zone:~/.zshrc=sensitive"},
		{"cat up/notes", "0:zone:up/notes=home"},
		{"echo x > ./out.txt 2>&1", "0:zone:./out.txt=project"},
		{"kubectl --kubeconfig=/opt/kube/config get pods", "0:zone:/opt/kube/config=system"},
		{"curl -o ./page.html https://example.com/a/b", "0:zone:./page.html=project"},
		{"rsync -a ./src/ host.example.com:dst/", "0:zone:./src/=project"},
		{`cat "$DIR/x"`, `0:zone:"$DIR/x"=unknown`},
		{"ln -s /etc ./conf && cat ./conf/hosts", "0:zone:/etc=system 0:zone:./conf=project 1:zone:./conf/hosts=unknown"},
		{"/tmp/bin/git status", "0:program:/tmp/bin/git=" + gitBin + " 0:script:/tmp/bin/git=outside 0:zone:/tmp/bin/git=scratch"},
		{gitBin + " status", "0:script:" + gitBin + "=outside 0:zone:" + gitBin + "=system"},
		{"./build.sh", "0:program:./build.sh 0:script:./build.sh=unknown 0:zone:./build.sh=project"},
		{"cat > ./job.sh <<'EOS'\nls\nEOS\nsh ./job.sh", "0:zone:./job.sh=project 1:script:./job.sh=unknown 1:zone:./job.sh=project 1:written_earlier:./job.sh=0"},
		{"cp a.sh ./bin/ && ./bin/a.sh", "0:zone:./bin/=project 1:program:./bin/a.sh 1:script:./bin/a.sh=unknown 1:zone:./bin/a.sh=unknown 1:written_earlier:./bin/a.sh=0"},
		{"git status", ""},
		{"cc -o./bin/tool main.c", "0:zone:./bin/tool=project"},
		{"tar xf a.tar && cat ./docs/x", "1:zone:./docs/x=unknown 1:written_earlier:./docs/x=0"},
		{"git checkout topic && cat ./docs/x", "1:zone:./docs/x=unknown"},
		{"git log && cat ./docs/x", "1:zone:./docs/x=project"},
		{"git bisect good && cat ./docs/x", "1:zone:./docs/x=unknown"},
		{"gh pr checkout 12 && cat ./docs/x", "1:zone:./docs/x=unknown"},
		{"curl -sSo ./run.sh https://example.com/run.sh && sh ./run.sh", "0:zone:./run.sh=project 1:script:./run.sh=unknown 1:zone:./run.sh=project 1:written_earlier:./run.sh=0"},
		{"curl -sSo./run.sh https://example.com/run.sh && sh ./run.sh", "0:zone:So./run.sh=project 0:zone:./run.sh=project 1:script:./run.sh=unknown 1:zone:./run.sh=project 1:written_earlier:./run.sh=0"},
		{"cc -Isub/../.. main.c", "0:zone:sub/../..=home 0:zone:/../..=system"},
		{"tar -xfC a.tar && cat ./C/x", "1:zone:./C/x=unknown 1:written_earlier:./C/x=0"},
		{"tar -xHC ./out -f a.tar && cat ./out/x", "0:zone:./out=project 1:zone:./out/x=unknown 1:written_earlier:./out/x=0"},
		{"tar -xLC ./out -f a.tar && cat ./x", "0:zone:./out=project 1:zone:./x=unknown 1:written_earlier:./x=0"},
		{"cp --target=./bin a.sh && cat ./bin/a.sh", "0:zone:./bin=project 1:zone:./bin/a.sh=unknown 1:written_earlier:./bin/a.sh=0"},
		{"curl -o ./run.sh https://example.com/run.sh && sh ./run.sh", "0:zone:./run.sh=project 1:script:./run.sh=unknown 1:zone:./run.sh=project 1:written_earlier:./run.sh=0"},
		{"cp -t ./bin a.sh && ./bin/a.sh", "0:zone:./bin=project 1:program:./bin/a.sh 1:script:./bin/a.sh=unknown 1:zone:./bin/a.sh=unknown 1:written_earlier:./bin/a.sh=0"},
	} {
		if got := facts(factsFor(t, c.cmd, proj, e)); got != c.want {
			t.Errorf("%q:\n got  %s\n want %s", c.cmd, got, c.want)
		}
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestScriptProvenance(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	proj := filepath.Join(home, "proj")
	elsewhere := filepath.Join(base, "elsewhere")
	for _, d := range []string{filepath.Join(proj, "scripts"), elsewhere} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, proj, "init", "-q")
	writeScript(t, filepath.Join(proj, "scripts", "tracked.sh"), "echo a\n")
	writeScript(t, filepath.Join(proj, "scripts", "changed.sh"), "echo a\n")
	runGit(t, proj, "add", ".")
	runGit(t, proj, "commit", "-q", "-m", "init")
	writeScript(t, filepath.Join(proj, "scripts", "changed.sh"), "echo b\n")
	writeScript(t, filepath.Join(proj, "scripts", "new.sh"), "echo c\n")
	writeScript(t, filepath.Join(elsewhere, "x.sh"), "echo d\n")

	// Programs the repository configures must never start.
	marker := filepath.Join(base, "started")
	hook := filepath.Join(base, "hook.sh")
	writeScript(t, hook, "#!/bin/sh\ntouch "+marker+"\ncat\n")
	runGit(t, proj, "config", "core.fsmonitor", hook)
	runGit(t, proj, "config", "filter.mark.clean", hook)
	runGit(t, proj, "config", "diff.mark.textconv", hook)
	writeScript(t, filepath.Join(proj, ".gitattributes"), "*.sh filter=mark diff=mark\n")

	e := Env{Home: home, ProjectRoot: proj, Path: os.Getenv("PATH")}
	for _, c := range []struct{ cmd, want string }{
		{"./scripts/tracked.sh", "tracked"},
		{"sh scripts/tracked.sh", "tracked"},
		{"bash -x ./scripts/changed.sh", "changed"},
		{"python3 scripts/new.sh", "untracked"},
		{"sh " + filepath.Join(elsewhere, "x.sh"), "outside"},
		{`sh "$SCRIPT"`, "unknown"},
		{"sh scripts/missing.sh", "untracked"},
		{"bash -eu -o pipefail scripts/tracked.sh", "tracked"},
		{"bash -oe pipefail scripts/tracked.sh", "tracked"},
		{"bash -o pipefail -o nounset scripts/tracked.sh", "tracked"},
		{"bash --rcfile ./rc scripts/tracked.sh", "unknown"},
		{"node -r ./preload.js scripts/tracked.sh", "unknown"},
		{"node --require=./preload.js scripts/tracked.sh", "unknown"},
		{"python3 -u scripts/tracked.sh", "unknown"},
		{"python3 -- scripts/tracked.sh", "unknown"},
		{"python3 -W ignore scripts/tracked.sh", "unknown"},
	} {
		var got []string
		for _, f := range factsFor(t, c.cmd, proj, e) {
			if f.Kind == store.FactScript {
				got = append(got, f.Detail)
			}
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q: script facts %v, want %s", c.cmd, got, c.want)
		}
	}
	for _, cmd := range []string{"sh -c 'ls'", "sh -xc 'ls'", "bash -s < scripts/tracked.sh", "python3 -m http.server", "python3 -c'print(1)' x.py", "node --eval=1 x.js", "perl -E 1 x.pl", "git status"} {
		for _, f := range factsFor(t, cmd, proj, e) {
			if f.Kind == store.FactScript {
				t.Errorf("%q: unexpected %+v", cmd, f)
			}
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a program the repository configures was started")
	}
}

func TestScriptProvenanceOutsideARepository(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	e := Env{Home: home, ProjectRoot: proj}
	fs := factsFor(t, "./run.sh", proj, e)
	if !strings.Contains(facts(fs), "0:script:./run.sh=unknown") {
		t.Fatalf("facts = %s", facts(fs))
	}
}

// TestScriptProvenanceNeverFetches covers a partial clone whose HEAD tree is
// missing: git would fetch it from the promisor remote with the ssh command
// the repository configures.
func TestScriptProvenanceNeverFetches(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	home := filepath.Join(base, "home")
	proj := filepath.Join(home, "proj")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	runGit(t, proj, "init", "-q")
	writeScript(t, filepath.Join(proj, "run.sh"), "echo a\n")
	runGit(t, proj, "add", ".")
	runGit(t, proj, "commit", "-q", "-m", "init")
	tree := revParse(t, proj, "HEAD^{tree}")
	if err := os.Remove(filepath.Join(proj, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(base, "started")
	hook := filepath.Join(base, "ssh.sh")
	writeScript(t, hook, "#!/bin/sh\ntouch "+marker+"\nexit 1\n")
	runGit(t, proj, "config", "core.repositoryformatversion", "1")
	runGit(t, proj, "config", "extensions.partialClone", "origin")
	runGit(t, proj, "config", "remote.origin.url", "ssh://git.example.com/repo.git")
	runGit(t, proj, "config", "remote.origin.promisor", "true")
	runGit(t, proj, "config", "core.sshCommand", hook)
	runGit(t, proj, "config", "protocol.ssh.allow", "always")
	runGit(t, proj, "config", "protocol.file.allow", "always")
	runGit(t, proj, "config", "remote.origin.uploadpack", hook)
	runGit(t, proj, "config", "credential.helper", "!"+hook)

	e := Env{Home: home, ProjectRoot: proj}
	if got := facts(factsFor(t, "./run.sh", proj, e)); !strings.Contains(got, "0:script:./run.sh=unknown") {
		t.Errorf("facts = %s", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("git started the ssh command the repository configures")
	}
}

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", rev).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestUnfamiliar(t *testing.T) {
	parse := func(cmd string) []shell.Unit {
		t.Helper()
		units, err := shell.Parse(cmd, "/w")
		if err != nil {
			t.Fatal(err)
		}
		return units
	}
	earlier := append(parse("git push origin main"), parse("GIT_TRACE=1 git push -u origin feat")...)
	for _, c := range []struct {
		cmd     string
		earlier []shell.Unit
		want    string
	}{
		{"git push origin main", earlier, ""},
		{"git push --force-with-lease=main:abc origin main", earlier, "0:new_option:--force-with-lease"},
		{"git push -fu origin main", earlier, "0:new_option:-fu"},
		{"git push -u origin main", earlier, ""},
		{"GIT_SSH_COMMAND=x GIT_TRACE=1 git push origin main", earlier, "0:new_env:GIT_SSH_COMMAND"},
		{"git push -- -f", earlier, ""},
		{"git push --force origin main", nil, ""},
		{"ls -la", parse("ls -la"), ""},
		{"ls -la", parse("ls -l -a"), "0:new_option:-la"},
		{"find . -delete", parse("find . -d -e -l -t"), "0:new_option:-delete"},
		{"head -n5 x", parse("head -n3 x"), ""},
		{"head -5 x", parse("head x"), ""},
	} {
		var got []string
		for _, f := range Unfamiliar(0, parse(c.cmd)[0], c.earlier) {
			got = append(got, strconv.Itoa(f.Unit)+":"+f.Kind+":"+f.Value)
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%q: got %q, want %q", c.cmd, s, c.want)
		}
	}
}
