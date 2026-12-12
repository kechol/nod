package shell

import (
	"errors"
	"testing"
)

var wrapperCases = []struct{ name, cmd, want string }{
	// Transparent wrappers are stripped and recorded in Via.
	{"env", "env FOO=1 BAR=2 make test", "make test[make test] env=FOO,BAR via=env"},
	{"env -i and -u", "env -i -u HOME make", "make[make] via=env"},
	{"env alone", "env", "env[env]"},
	{"env -C", "env -C /srv git status", `git status[git status] via=env cwd="/srv"`},
	{"env --chdir relative", "env --chdir=sub ls", `ls[ls] via=env cwd="/w/sub"`},
	{"timeout", "timeout 30 make test", "make test[make test] via=timeout"},
	{"timeout options", "timeout -s KILL -k 5 --preserve-status 1m go test ./...", "go test[go test ./...] via=timeout"},
	{"timeout attached signal", "timeout -sINT 5 ls", "ls[ls] via=timeout"},
	{"nice", "nice -n 10 make", "make[make] via=nice"},
	{"nice numeric", "nice -5 make", "make[make] via=nice"},
	{"nohup", "nohup server --port 8080 &", "server[server --port 8080] bg via=nohup"},
	{"time command", "/usr/bin/time -p make", "make[make] via=time"},
	{"time output file", "/usr/bin/time -o t.txt make", `make[make] via=time >"t.txt"`},
	{"command", "command git status", "git status[git status] via=command"},
	{"command -p", "command -p ls", "ls[ls] via=command"},
	{"command -v", "command -v git", "command[command -v git]"},
	{"exec", "exec make serve", "make serve[make serve] via=exec"},
	{"exec redirect only", "exec 2>/dev/null", `exec[exec] 2>"/dev/null"`},
	{"nested wrappers", "nohup timeout 10 nice -n 5 env A=1 make", "make[make] env=A via=nohup,timeout,nice,env"},
	{"wrapper keeps redirects", "timeout 5 make > out.log 2>&1", `make[make] via=timeout >"out.log" 2>&"1"`},
	{"wrapper keeps pipe", "ls | timeout 5 grep x", "ls[ls] ; grep[grep x] pipe via=timeout"},
	{"time keyword with wrapper", "time env make", "make[make] via=time,env"},
	{"zsh noglob", "noglob mytool *", "mytool[mytool *] dyn via=noglob"},
	{"zsh nocorrect", "nocorrect git status", "git status[git status] via=nocorrect"},
	{"zsh dash modifier", "- git status", "git status[git status] via=-"},
	{"zsh repeat", "repeat 3 make test", "make test[make test] via=repeat"},
	{"zsh modifiers nested", "noglob timeout 5 nocorrect make", "make[make] via=noglob,timeout,nocorrect"},
	{"zsh equals command", "=git status", "git status[git status] via=="},
	{"zsh equals inside a wrapper", "timeout 5 =make", "make[make] via=timeout,="},
	{"builtin with --", "builtin -- eval x", "eval[eval x] via=builtin"},
	{"zsh equals cd leaves the directory unknown", "=cd /tmp/a && rm -rf ../b", `cd[cd /tmp/a] via== ; rm[rm -rf ../b] cwd=""`},
	{"zsh equals argument", "rm =python3", "rm[rm =python3] dyn"},
	{"double equals is literal", "[ a == b ]", "[[[ a == b ]]"},

	// xargs makes the inner command dynamic.
	{"xargs", "ls | xargs rm", "ls[ls] ; rm[rm] dyn pipe via=xargs"},
	{"xargs options", "find . -name '*.o' | xargs -0 -n 1 -P4 rm -f", "find[find . -name *.o] ; rm[rm -f] dyn pipe via=xargs"},
	{"xargs replace", "cat list | xargs -I{} cp {} /tmp/", "cat[cat list] ; cp[cp {} /tmp/] dyn pipe via=xargs"},
	{"xargs git", "echo a | xargs git add", "echo[echo a] ; git add[git add] dyn pipe via=xargs"},
	{"xargs alone", "ls | xargs", "ls[ls] ; xargs[xargs] pipe"},
	{"xargs with wrapper", "ls | xargs timeout 5 rm", "ls[ls] ; rm[rm] dyn pipe via=xargs,timeout"},

	// Shell recursion re-parses a literal script.
	{"bash -c", "bash -c 'git status && make test'", "git status[git status] via=bash -c ; make test[make test] via=bash -c"},
	{"sh -c", `sh -c "ls -la"`, "ls[ls -la] via=sh -c"},
	{"zsh -c stays a unit", "zsh -c 'pwd'", "zsh[zsh -c pwd]"},
	{"bash -lc", "bash -lc 'make'", "make[make] via=bash -c"},
	{"bash -e -o pipefail -c", "bash -e -o pipefail -c 'make | tee log'", "make[make] via=bash -c ; tee[tee log] pipe via=bash -c"},
	{"bash -c with args", "bash -c 'echo $1' _ x", "echo[echo $1] dyn via=bash -c"},
	{"bash -c dynamic args", `bash -c 'ls' _ "$x"`, "ls[ls] dyn via=bash -c"},
	{"nested bash -c", `bash -c "sh -c 'id'"`, "id[id] via=bash -c,sh -c"},
	{"bash -c keeps redirects", "bash -c 'make' > out", `make[make] via=bash -c >"out"`},
	{"bash -c with env prefix", "FOO=1 bash -c 'make'", "make[make] env=FOO via=bash -c"},
	{"bash -c cd stays inside", "bash -c 'cd /tmp && ls'; pwd", `cd[cd /tmp] via=bash -c ; ls[ls] via=bash -c cwd="/tmp" ; pwd[pwd]`},
	{"bash -c dynamic script", `bash -c "$CMD"`, `bash[bash -c "$CMD"] dyn`},
	{"bash script file", "bash ./build.sh", "bash[bash ./build.sh]"},
	{"bash alone downstream of pipe", "curl -s x | bash", "curl[curl -s x] ; bash[bash] pipe"},
	{"bash -c without script", "bash -c", "bash[bash -c]"},
	{"bash --rcfile is not re-parsed", "bash --rcfile ./x.sh -c 'ls'", "bash[bash --rcfile ./x.sh -c ls]"},
	{"bash --init-file is not re-parsed", "bash --init-file x -c 'ls'", "bash[bash --init-file x -c ls]"},
	{"bash -s is not re-parsed", "bash -s -c 'ls'", "bash[bash -s -c ls]"},
	{"bash -lc is re-parsed", "bash -lc 'ls'", "ls[ls] via=bash -c"},

	// find -exec / -delete.
	{"find -exec", `find . -name '*.go' -exec gofmt -l {} \;`, "find -exec[find . -name *.go -exec gofmt -l {} ;] ; gofmt[gofmt -l {}] dyn via=find -exec"},
	{"find -exec plus", "find . -type f -exec chmod 644 {} +", "find -exec[find . -type f -exec chmod 644 {} +] ; chmod[chmod 644 {}] dyn via=find -exec"},
	{"find -execdir", `find . -execdir rm {} \;`, `find -exec[find . -execdir rm {} ;] ; rm[rm {}] dyn via=find -exec cwd=""`},
	{"find -ok", `find . -ok rm {} \;`, "find -exec[find . -ok rm {} ;] ; rm[rm {}] dyn via=find -exec"},
	{"find -delete", "find . -name '*.tmp' -delete", "find -delete[find . -name *.tmp -delete]"},
	{"find -delete with exec", `find . -exec echo {} \; -delete`, "find -delete[find . -exec echo {} ; -delete] ; echo[echo {}] dyn via=find -exec"},
	{"find plain", "find . -name x", "find[find . -name x]"},
	{"find -fprint writes", "find . -fprint /etc/list", `find[find . -fprint /etc/list] >"/etc/list"`},
	{"find -exec sh -c is not re-parsed", `find . -exec sh -c 'wc -l "$1"' _ {} \;`, `find -exec[find . -exec sh -c wc -l "$1" _ {} ;] ; sh[sh -c wc -l "$1" _ {}] dyn via=find -exec`},
	{"xargs sh -c is not re-parsed", `ls | xargs -I{} sh -c 'echo {}'`, `ls[ls] ; sh[sh -c echo {}] dyn pipe via=xargs`},
	{"find two execs", `find . -exec a {} \; -exec b {} \;`, "find -exec[find . -exec a {} ; -exec b {} ;] ; a[a {}] dyn via=find -exec ; b[b {}] dyn via=find -exec"},

	// Interpreters keep their scripts in Argv.
	{"python -c", `python3 -c 'import os; print(os.getcwd())'`, "python3[python3 -c import os; print(os.getcwd())]"},
	{"node -e", `node -e "console.log(1)"`, "node[node -e console.log(1)]"},
	{"python heredoc", "python3 - <<'EOF'\nprint(1)\nEOF", `python3[python3 -] <<"print(1)\n"`},

	// cd tracks the effective directory of later units.
	{"cd absolute", "cd /srv/app && make", `cd[cd /srv/app] ; make[make] cwd="/srv/app"`},
	{"cd relative", "cd sub && cd .. && ls", `cd[cd sub] ; cd[cd ..] cwd="/w/sub" ; ls[ls]`},
	{"cd then semicolon is uncertain", "cd sub; ls", `cd[cd sub] ; ls[ls] cwd=""`},
	{"cd then newline is uncertain", "cd /srv\nls", `cd[cd /srv] ; ls[ls] cwd=""`},
	{"cd extra arguments", "cd a b && ls", `cd[cd a b] ; ls[ls] cwd=""`},
	{"builtin cd", "builtin cd /x && ls", `cd[cd /x] via=builtin ; ls[ls] cwd=""`},
	{"cd dynamic", "cd $DIR && ls", `cd[cd $DIR] dyn ; ls[ls] cwd=""`},
	{"cd home", "cd && ls", `cd[cd] ; ls[ls] cwd=""`},
	{"cd tilde", "cd ~/src && ls", `cd[cd ~/src] ; ls[ls] cwd=""`},
	{"cd dash", "cd - && ls", `cd[cd -] ; ls[ls] cwd=""`},
	{"cd stack entry", "cd +1 && ls", `cd[cd +1] ; ls[ls] cwd=""`},
	{"cd stack entry after --", "cd -- +2 && ls", `cd[cd -- +2] ; ls[ls] cwd=""`},
	{"cd plus name", "cd +x && ls", `cd[cd +x] ; ls[ls] cwd="/w/+x"`},
	{"cd -P", "cd -P /opt && ls", `cd[cd -P /opt] ; ls[ls] cwd=""`},
	{"cd -L", "cd -L /opt && ls", `cd[cd -L /opt] ; ls[ls] cwd="/opt"`},
	{"cd in subshell does not leak", "(cd /tmp); ls", "cd[cd /tmp] ; ls[ls]"},
	{"cd in block leaks", "{ cd /tmp; } && ls", `cd[cd /tmp] ; ls[ls] cwd="/tmp"`},
	{"cd in pipeline does not leak", "cd /tmp | cat; ls", "cd[cd /tmp] ; cat[cat] pipe ; ls[ls]"},
	{"cd in background does not leak", "cd /tmp & ls", "cd[cd /tmp] bg ; ls[ls]"},
	{"cd after or is uncertain", "cd /a || cd /b; ls", `cd[cd /a] ; cd[cd /b] cwd="" ; ls[ls] cwd=""`},
	{"cd through wrapper is unknown", "command cd /x; ls", `cd[cd /x] via=command ; ls[ls] cwd=""`},
	{"pushd makes cwd unknown", "pushd /x && ls", `pushd[pushd /x] ; ls[ls] cwd=""`},
	{"cd inside substitution does not leak", "echo $(cd /x && pwd) && ls", `cd[cd /x] ; pwd[pwd] cwd="/x" ; echo[echo $(cd /x && pwd)] dyn ; ls[ls]`},
}

func TestWrappers(t *testing.T) {
	for _, c := range wrapperCases {
		t.Run(c.name, func(t *testing.T) {
			units, err := Parse(c.cmd, "/w")
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", c.cmd, err)
			}
			if got := summaries(units); got != c.want {
				t.Fatalf("Parse(%q)\n got  %s\n want %s", c.cmd, got, c.want)
			}
		})
	}
}

func TestWrappersUnsupported(t *testing.T) {
	for _, cmd := range []string{
		"env -S 'rm -rf /' x",
		"env $OPTS make",
		"timeout --bogus 5 ls",
		"nice --bogus ls",
		"command -x ls",
		"exec -z ls",
		"xargs --bogus rm",
		"xargs $FLAGS rm",
		"env $CMD",
		"timeout 5 $CMD",
		"repeat $N make",
		"builtin -x eval x",
		"repeat x make",
		"repeat 3",
		"=$tool x",
		"noglob $CMD",
		`find . -exec {} \;`,
		`find . -exec $tool {} \;`,
		"bash -c 'if true; then ls; fi'",
		`bash -c 'echo "unclosed'`,
		`bash -c "bash -c \"bash -c 'bash -c \\\"bash -c ls\\\"'\""`,
	} {
		t.Run(cmd, func(t *testing.T) {
			units, err := Parse(cmd, "/w")
			var ue *UnsupportedError
			if !errors.As(err, &ue) {
				t.Fatalf("Parse(%q) = %s, %v; want unsupported_syntax", cmd, summaries(units), err)
			}
		})
	}
}

func TestCDPATH(t *testing.T) {
	p := &Parser{CDPATHSet: true}
	cases := map[string]string{
		"cd sub && ls":   `cd[cd sub] ; ls[ls] cwd=""`,
		"cd ./sub && ls": `cd[cd ./sub] ; ls[ls] cwd="/w/sub"`,
		"cd ../x && ls":  `cd[cd ../x] ; ls[ls] cwd="/x"`,
		"cd /abs && ls":  `cd[cd /abs] ; ls[ls] cwd="/abs"`,
		"cd .. && ls":    `cd[cd ..] ; ls[ls] cwd="/"`,
	}
	for cmd, want := range cases {
		units, err := p.Parse(cmd, "/w")
		if err != nil {
			t.Fatal(err)
		}
		if got := summaries(units); got != want {
			t.Errorf("%q: got %s, want %s", cmd, got, want)
		}
	}
}

func TestXargsAndFindCommandsAreNotTrivial(t *testing.T) {
	for _, cmd := range []string{"ls | xargs echo", `find . -exec echo {} \;`, "ls | xargs -I{} printf {}"} {
		units, err := Parse(cmd, "/w")
		if err != nil {
			t.Fatal(err)
		}
		if last := units[len(units)-1]; IsTrivial(last) {
			t.Errorf("%q: %s is trivial", cmd, summary(last))
		}
	}
}

func TestIsTrivial(t *testing.T) {
	units, err := Parse("cd /x && echo hi > f; printf x; true; false; test -f a; [ -d b ]; pwd; export A=1; :; FOO=1; > g; git status", "/w")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range units[:len(units)-1] {
		if !IsTrivial(u) {
			t.Errorf("%s is not trivial", summary(u))
		}
	}
	if last := units[len(units)-1]; IsTrivial(last) {
		t.Errorf("%s is trivial", summary(last))
	}
	for _, cmd := range []string{"ls", "cat x", "rm -rf x", "env", "eval x", "source x"} {
		units, _ := Parse(cmd, "/w")
		if IsTrivial(units[0]) {
			t.Errorf("%q is trivial", cmd)
		}
	}
}
