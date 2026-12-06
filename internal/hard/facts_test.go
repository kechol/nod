package hard

import (
	"os"
	"path/filepath"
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
	e := Env{Home: home, ProjectRoot: proj, DataDir: filepath.Join(home, ".claude", "nod"), TmpDir: tmp, Path: bin}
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
		{"/tmp/bin/git status", "0:program:/tmp/bin/git=" + gitBin + " 0:zone:/tmp/bin/git=scratch"},
		{gitBin + " status", "0:zone:" + gitBin + "=system"},
		{"./build.sh", "0:program:./build.sh 0:zone:./build.sh=project"},
		{"cat > ./job.sh <<'EOS'\nls\nEOS\nsh ./job.sh", "0:zone:./job.sh=project 1:zone:./job.sh=project 1:written_earlier:./job.sh=0"},
		{"cp a.sh ./bin/ && ./bin/a.sh", "0:zone:./bin/=project 1:program:./bin/a.sh 1:zone:./bin/a.sh=unknown 1:written_earlier:./bin/a.sh=0"},
		{"git status", ""},
		{"cc -o./bin/tool main.c", "0:zone:./bin/tool=project"},
		{"tar xf a.tar && cat ./docs/x", "1:zone:./docs/x=unknown 1:written_earlier:./docs/x=0"},
		{"git checkout topic && cat ./docs/x", "1:zone:./docs/x=unknown"},
		{"git log && cat ./docs/x", "1:zone:./docs/x=project"},
		{"git bisect good && cat ./docs/x", "1:zone:./docs/x=unknown"},
		{"gh pr checkout 12 && cat ./docs/x", "1:zone:./docs/x=unknown"},
		{"curl -sSo ./run.sh https://example.com/run.sh && sh ./run.sh", "0:zone:./run.sh=project 1:zone:./run.sh=project 1:written_earlier:./run.sh=0"},
		{"curl -sSo./run.sh https://example.com/run.sh && sh ./run.sh", "0:zone:So./run.sh=project 0:zone:./run.sh=project 1:zone:./run.sh=project 1:written_earlier:./run.sh=0"},
		{"cc -Isub/../.. main.c", "0:zone:sub/../..=home 0:zone:/../..=system"},
		{"tar -xfC a.tar && cat ./C/x", "1:zone:./C/x=unknown 1:written_earlier:./C/x=0"},
		{"tar -xHC ./out -f a.tar && cat ./out/x", "0:zone:./out=project 1:zone:./out/x=unknown 1:written_earlier:./out/x=0"},
		{"tar -xLC ./out -f a.tar && cat ./x", "0:zone:./out=project 1:zone:./x=unknown 1:written_earlier:./x=0"},
		{"cp --target=./bin a.sh && cat ./bin/a.sh", "0:zone:./bin=project 1:zone:./bin/a.sh=unknown 1:written_earlier:./bin/a.sh=0"},
		{"curl -o ./run.sh https://example.com/run.sh && sh ./run.sh", "0:zone:./run.sh=project 1:zone:./run.sh=project 1:written_earlier:./run.sh=0"},
		{"cp -t ./bin a.sh && ./bin/a.sh", "0:zone:./bin=project 1:program:./bin/a.sh 1:zone:./bin/a.sh=unknown 1:written_earlier:./bin/a.sh=0"},
	} {
		if got := facts(factsFor(t, c.cmd, proj, e)); got != c.want {
			t.Errorf("%q:\n got  %s\n want %s", c.cmd, got, c.want)
		}
	}
}
