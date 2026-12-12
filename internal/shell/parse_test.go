package shell

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// summary renders a unit compactly: key, argv and the non-default fields.
func summary(u Unit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s[%s]", u.Key, strings.Join(u.Argv, " "))
	if u.Dynamic {
		b.WriteString(" dyn")
	}
	if u.StdinPipe {
		b.WriteString(" pipe")
	}
	if u.Background {
		b.WriteString(" bg")
	}
	if len(u.Env) > 0 {
		fmt.Fprintf(&b, " env=%s", strings.Join(u.Env, ","))
	}
	if len(u.Via) > 0 {
		fmt.Fprintf(&b, " via=%s", strings.Join(u.Via, ","))
	}
	for _, r := range u.Redirects {
		d := ""
		if r.Dynamic {
			d = "~"
		}
		fmt.Fprintf(&b, " %s%s%q", d, r.Op, r.Target)
	}
	if u.EffCwd != "/w" {
		fmt.Fprintf(&b, " cwd=%q", u.EffCwd)
	}
	return b.String()
}

func summaries(units []Unit) string {
	var parts []string
	for _, u := range units {
		parts = append(parts, summary(u))
	}
	return strings.Join(parts, " ; ")
}

var parseCases = []struct {
	name, cmd, want string
}{
	// Simple commands and quoting.
	{"simple", "git push", "git push[git push]"},
	{"absolute path name", "/usr/bin/git status", "git status[/usr/bin/git status]"},
	{"relative path name", "./scripts/build.sh --fast", "build.sh[./scripts/build.sh --fast]"},
	{"quoted name", `"git" log`, "git log[git log]"},
	{"escaped name", `g\it log`, "git log[git log]"},
	{"single quotes", `echo 'a b' c`, "echo[echo a b c]"},
	{"double quotes literal", `echo "a b"`, "echo[echo a b]"},
	{"double quote escapes", `echo "a \"b\" \$c \\ \d"`, `echo[echo a "b" $c \ \d]`},
	{"backslash escape", `echo a\ b`, "echo[echo a b]"},
	{"line continuation", "echo a \\\nb", "echo[echo a b]"},
	{"empty string arg", `grep "" file`, "grep[grep  file]"},
	{"mixed quoting", `echo pre'mid'"post"`, "echo[echo premidpost]"},
	{"escaped glob", `echo \*`, "echo[echo *]"},
	{"quoted glob", `ls '*.go'`, "ls[ls *.go]"},
	{"find placeholder is literal", `echo {}`, "echo[echo {}]"},
	{"unicode", "echo こんにちは", "echo[echo こんにちは]"},
	{"empty command", "", ""},
	{"comment only", "# nothing", ""},
	{"trailing comment", "ls # list", "ls[ls]"},
	{"negation", "! grep -q x f", "grep[grep -q x f]"},

	// Dynamic arguments.
	{"variable", `echo $HOME`, "echo[echo $HOME] dyn"},
	{"braced variable", `echo ${HOME}/x`, "echo[echo ${HOME}/x] dyn"},
	{"variable in double quotes", `echo "dir: $PWD"`, `echo[echo "dir: $PWD"] dyn`},
	{"glob star", `ls *.go`, "ls[ls *.go] dyn"},
	{"zsh negated glob", `rm ^keep`, "rm[rm ^keep] dyn"},
	{"zsh negated glob in a path", `rm build/^keep`, "rm[rm build/^keep] dyn"},
	{"zsh negated glob inside a word", `git show HEAD^`, "git show[git show HEAD^] dyn"},
	{"quoted caret", `grep '^x' f`, "grep[grep ^x f]"},
	{"escaped caret", `grep \^x f`, "grep[grep ^x f]"},
	{"glob question", `ls file?.txt`, "ls[ls file?.txt] dyn"},
	{"glob bracket", `ls [ab].txt`, "ls[ls [ab].txt] dyn"},
	{"brace list", `echo {a,b}`, "echo[echo {a,b}] dyn"},
	{"brace sequence", `echo {1..3}`, "echo[echo {1..3}] dyn"},
	{"ansi-c quote", `printf $'a\n'`, `printf[printf $'a\n'] dyn`},
	{"locale quote", `echo $"hi"`, `echo[echo $"hi"] dyn`},
	{"arithmetic expansion", `echo $((1+2))`, "echo[echo $((1+2))] dyn"},
	{"parameter default", `echo ${a:-b}`, "echo[echo ${a:-b}] dyn"},
	{"parameter length", `echo ${#a}`, "echo[echo ${#a}] dyn"},
	{"parameter replace", `echo ${a/x/y}`, "echo[echo ${a/x/y}] dyn"},
	{"parameter slice", `echo ${a:1:2}`, "echo[echo ${a:1:2}] dyn"},
	{"bracket test is literal", `[ -f x ]`, "[[[ -f x ]]"},
	{"printf without subscript", `printf '%s\n' x`, `printf[printf %s\n x]`},
	{"printf dynamic value", `printf '%s\n' "$x"`, `printf[printf %s\n "$x"] dyn`},
	{"printf -v static name", `printf -v out '%s' x`, `printf[printf -v out %s x]`},
	{"test -n dynamic", `test -n "$x"`, `test[test -n "$x"] dyn`},
	{"tilde after equals", `cp a b=~root/x`, `cp[cp a b=~root/x] dyn`},
	{"tilde after colon", `ls a:~+/x`, `ls[ls a:~+/x] dyn`},
	{"home tilde after colon", `ls a:~/x`, `ls[ls a:~/x]`},
	{"brace across quotes", `rm -rf {/,'x'}`, `rm[rm -rf {/,'x'}] dyn`},
	{"brace across double quotes", `echo {"a",b}`, `echo[echo {"a",b}] dyn`},
	{"quoted comma is no brace", `echo {a',b'}`, "echo[echo {a,b}]"},
	{"escaped brace", `echo \{a,b\}`, "echo[echo {a,b}]"},
	{"bracket across quotes", `ls ['a'b]`, `ls[ls ['a'b]] dyn`},
	{"tilde home", "ls ~/x", "ls[ls ~/x]"},
	{"bare tilde", "cd ~", "cd[cd ~]"},
	{"tilde user", "ls ~root/x", "ls[ls ~root/x] dyn"},
	{"tilde plus", "ls ~+/x", "ls[ls ~+/x] dyn"},
	{"tilde with quoted rest", `ls ~"x"`, `ls[ls ~"x"] dyn`},
	{"quoted tilde", "ls '~/x'", "ls[ls ~/x]"},
	{"numeric array index", `echo ${a[0]}`, "echo[echo ${a[0]}] dyn"},

	// Chaining and grouping.
	{"and", "make && make test", "make[make] ; make test[make test]"},
	{"or", "make || echo failed", "make[make] ; echo[echo failed]"},
	{"semicolon", "cd a; ls", `cd[cd a] ; ls[ls] cwd=""`},
	{"newline", "ls\npwd", "ls[ls] ; pwd[pwd]"},
	{"mixed chain", "a && b || c; d", "a[a] ; b[b] ; c[c] ; d[d]"},
	{"pipeline", "cat f | grep x", "cat[cat f] ; grep[grep x] pipe"},
	{"long pipeline", "a | b | c", "a[a] ; b[b] pipe ; c[c] pipe"},
	{"pipe all", "make |& tee log", "make[make] ; tee[tee log] pipe"},
	{"cd at the end of a pipeline", "true | cd sub && ls", `true[true] ; cd[cd sub] pipe ; ls[ls] cwd=""`},
	{"cd inside a pipeline", "cd sub | cat && ls", "cd[cd sub] ; cat[cat] pipe ; ls[ls]"},
	{"subshell", "(cd sub && make)", `cd[cd sub] ; make[make] cwd="/w/sub"`},
	{"negated cd", "! cd sub && ls", `cd[cd sub] ; ls[ls] cwd=""`},
	{"block", "{ ls; pwd; }", "ls[ls] ; pwd[pwd]"},
	{"pipe into subshell", "curl x | (sh)", "curl[curl x] ; sh[sh] pipe"},
	{"pipe into block", "ls | { grep a; wc -l; }", "ls[ls] ; grep[grep a] pipe ; wc[wc -l] pipe"},
	{"background", "sleep 10 &", "sleep[sleep 10] bg"},
	{"background then foreground", "server & curl localhost", "server[server] bg ; curl[curl localhost]"},
	{"background pipeline", "a | b &", "a[a] bg ; b[b] pipe bg"},
	{"nested groups", "( { a; } ; (b) )", "a[a] ; b[b]"},

	// Redirections and here-documents.
	{"write redirect", "echo hi > out.txt", `echo[echo hi] >"out.txt"`},
	{"append redirect", "echo hi >> log", `echo[echo hi] >>"log"`},
	{"input redirect", "wc -l < f", `wc[wc -l] <"f"`},
	{"fd duplication", "make 2>&1", `make[make] 2>&"1"`},
	{"stderr to file", "make 2> err.log", `make[make] 2>"err.log"`},
	{"all output", "make &> all.log", `make[make] &>"all.log"`},
	{"append all", "make &>> all.log", `make[make] &>>"all.log"`},
	{"clobber", "echo x >| f", `echo[echo x] >|"f"`},
	{"read write", "cat <> f", `cat[cat] <>"f"`},
	{"close fd", "cmd 2>&-", `cmd[cmd] 2>&"-"`},
	{"dynamic target", `echo x > "$OUT"`, `echo[echo x] ~>"\"$OUT\""`},
	{"redirect only", "> empty.txt", `[] >"empty.txt"`},
	{"redirect before name", "> out ls", `ls[ls] >"out"`},
	{"group redirect", "{ a; b; } > out", `a[a] >"out" ; b[b] >"out"`},
	{"here-string", `cat <<< "hello"`, `cat[cat] <<<"hello"`},
	{"heredoc quoted delimiter", "cat <<'EOF'\nhi $x\nEOF", `cat[cat] <<"hi $x\n"`},
	{"heredoc literal body", "python3 <<EOF\nprint(1)\nEOF", `python3[python3] <<"print(1)\n"`},
	{"heredoc escaped dollar", "cat <<EOF\ncost \\$5\nEOF", `cat[cat] <<"cost $5\n"`},
	{"heredoc expansion", "cat <<EOF\nhi $USER\nEOF", `cat[cat] ~<<"hi $USER\n"`},
	{"heredoc substitution", "cat <<EOF\n$(id)\nEOF", `id[id] ; cat[cat] ~<<"$(id)\n"`},
	{"dash heredoc", "cat <<-EOF\n\tx\n\tEOF", `cat[cat] <<-"x\n"`},

	// Substitutions.
	{"command substitution", "echo $(date)", "date[date] ; echo[echo $(date)] dyn"},
	{"backquotes", "echo `uname -a`", "uname[uname -a] ; echo[echo `uname -a`] dyn"},
	{"nested substitution", "echo $(basename $(pwd))", "pwd[pwd] ; basename[basename $(pwd)] dyn ; echo[echo $(basename $(pwd))] dyn"},
	{"substitution in quotes", `echo "now $(date +%s)"`, `date[date +%s] ; echo[echo "now $(date +%s)"] dyn`},
	{"substitution with pipe", "echo $(ls | wc -l)", "ls[ls] ; wc[wc -l] pipe ; echo[echo $(ls | wc -l)] dyn"},
	{"process substitution in", "diff <(ls a) <(ls b)", "ls[ls a] ; ls[ls b] ; diff[diff <(ls a) <(ls b)] dyn"},
	{"process substitution out", "tee >(gzip > x.gz)", `gzip[gzip] >"x.gz" ; tee[tee >(gzip > x.gz)] dyn`},
	{"substitution in redirect", "echo x > $(mktemp)", `mktemp[mktemp] ; echo[echo x] ~>"$(mktemp)"`},
	{"substitution in default", "echo ${a:-$(whoami)}", "whoami[whoami] ; echo[echo ${a:-$(whoami)}] dyn"},
	{"substitution in assignment", "v=$(git rev-parse HEAD)", "git rev-parse[git rev-parse HEAD] ; [] dyn env=v"},
	{"substitution does not inherit pipe", "ls | echo $(date)", "ls[ls] ; date[date] ; echo[echo $(date)] dyn pipe"},

	// Assignments.
	{"prefix assignment", "FOO=1 make", "make[make] env=FOO"},
	{"two prefix assignments", "A=1 B=2 make", "make[make] env=A,B"},
	{"assignment only", "FOO=bar", "[] env=FOO"},
	{"append assignment", "PATH+=:/x", "[] env=PATH"},
	{"export", "export FOO=1", "export[export FOO=1]"},
	{"export several", "export A=1 B", "export[export A=1 B]"},
	{"export dynamic", "export P=$(pwd)", "pwd[pwd] ; export[export P=$(pwd)] dyn"},
	{"time keyword", "time make", "make[make] via=time"},
}

func TestParse(t *testing.T) {
	for _, c := range parseCases {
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

var unsupportedCases = []struct{ name, cmd string }{
	{"function definition", "f() { ls; }"},
	{"extglob", `ls !(x)`},
	{"zsh glob qualifier that runs code", `echo *(e:mytool:)`},
	{"zsh qualifier after a question mark", `echo a.tx?(e:mytool:)`},
	{"zsh qualifier after a bracket", `echo [a]*(+mytool)`},
	{"zsh qualifier after a quoted part", `echo "a"*(e:mytool:)`},
	{"zsh qualifier in a redirection", `echo x > *(e:mytool:)`},
	{"zsh qualifier in an assignment", `x=*(e:mytool:) ls`},
	{"zsh qualifier in a substitution", `echo $(ls *(e:mytool:))`},
	{"function keyword", "function f { ls; }"},
	{"if", "if true; then ls; fi"},
	{"if inside chain", "make && if true; then ls; fi"},
	{"for", "for f in *; do rm $f; done"},
	{"c-style for", "for ((i=0;i<3;i++)); do echo; done"},
	{"while", "while true; do ls; done"},
	{"until", "until false; do ls; done"},
	{"case", "case $x in a) ls;; esac"},
	{"select", "select x in a b; do ls; done"},
	{"arithmetic command", "((i++))"},
	{"command in arithmetic", "echo $(( $(id -u) + 1 ))"},
	{"backquotes in arithmetic", "echo $(( `id -u` ))"},
	{"command in array index", `echo "${a[$(id)]}"`},
	{"command in slice", "echo ${a:$(id):1}"},
	{"variable in arithmetic", "echo $((x*2))"},
	{"parameter in arithmetic", "echo $(( $x + 1 ))"},
	{"variable array index", `echo ${a[i]}`},
	{"variable slice", `echo ${a:$n}`},
	{"indirect expansion", `echo ${!x}`},
	{"prefix names", `echo ${!BASH*}`},
	{"prompt transformation", `echo ${x@P}`},
	{"recursive arithmetic bypass", `x='a[$(id)]'; echo $((x))`},
	{"glob command name across quotes", `/usr/bin/{g,'x'}it status`},
	{"tilde user command name", "~root/bin/tool"},
	{"printf -v with subscript", `printf -v 'a[$(id)]' x`},
	{"test -v with subscript", `test -v 'a[$(id)]'`},
	{"bracket -v with subscript", `[ -v 'a[i]' ]`},
	{"read with subscript", `read 'a[$(id)]'`},
	{"unset with subscript", `unset 'a[$(id)]'`},
	{"export with subscript", `export 'a[$(id)]'`},
	{"builtin printf -v with subscript", `builtin printf -v 'a[$(id)]' x`},
	{"command builtin printf -v", `command builtin printf -v 'a[$(id)]' x`},
	{"printf -v attached subscript", `printf '-va[$(id)]' x`},
	{"printf -v attached dynamic", `printf -v"$x" y`},
	{"read dynamic name", `x='a[$(id)]'; read "$x"`},
	{"unset dynamic name", `unset "$x"`},
	{"printf -v dynamic name", `printf -v "$x" y`},
	{"test -v dynamic name", `test -v "$x"`},
	{"export dynamic name", `export "$x"`},
	{"readonly through command", `command readonly 'a[1]'`},
	{"variable command name", "$CMD arg"},
	{"braced variable command name", "${CMD} arg"},
	{"substitution command name", "$(which git) push"},
	{"backquote command name", "`which git` push"},
	{"partly dynamic command name", "/usr/bin/$tool x"},
	{"glob command name", "/usr/bin/gi* status"},
	{"ansi-c command name", "$'\\x67it' push"},
	{"function inside substitution", "echo $(f() { :; })"},
	{"if inside subshell", "(if true; then ls; fi)"},
	{"loop inside pipe", "ls | while read l; do echo $l; done"},
	{"test clause", "[[ -f x ]]"},
	{"let", "let x=1"},
	{"coprocess", "coproc ls"},
	{"declare", "declare -x FOO=1"},
	{"local", "local x=1"},
	{"readonly", "readonly X=1"},
	{"array assignment", "a=(1 2)"},
	{"indexed assignment", "a[0]=1"},
	{"named fd redirect", "exec {fd}>file"},
	{"parse error unclosed quote", `echo "abc`},
	{"parse error unclosed paren", "(ls"},
	{"parse error stray token", "ls )"},
	{"parse error bad redirect", "ls >"},
}

func TestParseUnsupported(t *testing.T) {
	for _, c := range unsupportedCases {
		t.Run(c.name, func(t *testing.T) {
			units, err := Parse(c.cmd, "/w")
			var ue *UnsupportedError
			if !errors.As(err, &ue) {
				t.Fatalf("Parse(%q) = %s, %v; want unsupported_syntax", c.cmd, summaries(units), err)
			}
			if units != nil {
				t.Fatalf("Parse(%q) returned units with the error", c.cmd)
			}
			if !strings.HasPrefix(err.Error(), "unsupported_syntax: ") {
				t.Fatalf("error text %q", err)
			}
		})
	}
}

func TestParseKeepsCwd(t *testing.T) {
	units, err := Parse("ls; (pwd)", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range units {
		if u.EffCwd != "" {
			t.Fatalf("unknown cwd became %q", u.EffCwd)
		}
	}
}
