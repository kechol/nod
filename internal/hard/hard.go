// Package hard holds the hard rules: deterministic checks that run before
// cards and the judge and that nothing can override (spec §6.1).
package hard

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kechol/nod/internal/shell"
)

// Built-in rule IDs. Every built-in rule asks.
const (
	RulePrivilege      = "privilege"
	RulePipeToShell    = "pipe-to-shell"
	RuleDynamicExec    = "dynamic-exec"
	RuleSensitivePath  = "sensitive-path"
	RuleWriteOutside   = "write-outside"
	RuleRmOutside      = "rm-outside"
	RuleForceProtected = "force-protected"
	RuleRiskyEnv       = "risky-env"
	RuleSystem         = "system"
)

// Env is what the rules need to know about where a command runs.
type Env struct {
	Home        string   // the user's home directory, for ~ and sensitive paths
	ProjectRoot string   // the git root, or the request's cwd outside a repository
	DataDirs    []string // the data directories of every agent (spec §6.1)
	TmpDir      string   // $TMPDIR, if set
	Path        string   // $PATH, for facts about programs given by a path

	// Set by Check: the project root and the scratch directories with
	// their symbolic links followed, and what earlier ln, mv and cp units
	// of the command may have turned into a link.
	root      string
	home      string
	scratch   []string
	linked    []string
	linkedAll bool
}

// Match is one hard rule that applies to a unit.
type Match struct {
	Rule   string
	Unit   int // index into the units
	Detail string
}

type rule struct {
	id    string
	check func(u shell.Unit, e Env) (string, bool)
}

var builtins = []rule{
	{RulePrivilege, privilege},
	{RulePipeToShell, pipeToShell},
	{RuleDynamicExec, dynamicExec},
	{RuleSensitivePath, sensitivePath},
	{RuleWriteOutside, writeOutside},
	{RuleRmOutside, rmOutside},
	{RuleForceProtected, forceProtected},
	{RuleRiskyEnv, riskyEnv},
	{RuleSystem, system},
}

// Check runs every built-in rule on every Bash unit and returns the matches
// in unit order, then rule order.
func Check(units []shell.Unit, e Env) []Match {
	e.prepare()
	var out []Match
	for i, u := range units {
		for _, r := range builtins {
			if detail, ok := r.check(u, e); ok {
				out = append(out, Match{Rule: r.id, Unit: i, Detail: detail})
			}
		}
		e.noteLinks(u)
	}
	return out
}

func (e *Env) prepare() {
	if e.ProjectRoot != "" {
		e.root = realPath(filepath.Clean(e.ProjectRoot))
	}
	if e.Home != "" {
		e.home = realPath(filepath.Clean(e.Home))
	}
	// A root at or above the home directory, such as a session started in ~,
	// would make the whole home directory the project (D-085).
	if e.root == "/" || e.root != "" && e.home != "" && within(e.home, e.root) {
		e.root = ""
	}
	e.scratch = []string{"/tmp", realPath("/tmp")}
	if e.TmpDir != "" {
		e.scratch = append(e.scratch, filepath.Clean(e.TmpDir), realPath(e.TmpDir))
	}
}

// noteLinks records the operands of an ln, mv or cp unit: once it has run,
// a link may stand at any of them, or in its directory under the operand's
// base name. Operands nod cannot see make every later path unknown.
func (e *Env) noteLinks(u shell.Unit) {
	switch name(u) {
	case "ln", "mv", "cp":
	default:
		return
	}
	for _, v := range u.Via {
		if v == "xargs" || v == "find -exec" {
			e.linkedAll = true
			return
		}
	}
	afterDash := false
	for _, a := range u.Argv[1:] {
		switch {
		case afterDash:
		case a == "--":
			afterDash = true
			continue
		case strings.HasPrefix(a, "-"):
			_, v, ok := strings.Cut(a, "=")
			if !ok || v == "" {
				continue
			}
			a = v
		}
		abs, ok := e.resolve(a, u.EffCwd)
		if !ok || u.Dynamic && isDynamicSpelling(a) {
			e.linkedAll = true
			return
		}
		e.linked = append(e.linked, abs, e.located(a, u.EffCwd, false))
		if u.EffCwd != "" {
			base := filepath.Base(abs)
			e.linked = append(e.linked, filepath.Join(u.EffCwd, base), filepath.Join(realPath(u.EffCwd), base))
		}
	}
}

func name(u shell.Unit) string {
	if len(u.Argv) == 0 {
		return ""
	}
	return filepath.Base(u.Argv[0])
}

func privilege(u shell.Unit, _ Env) (string, bool) {
	switch n := name(u); n {
	case "sudo", "doas", "su":
		return n, true
	}
	return "", false
}

var shellNames = map[string]bool{"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true}

func isInterpreter(n string) bool {
	switch n {
	case "node", "nodejs", "ruby", "perl", "php", "lua", "tclsh", "deno", "bun", "osascript":
		return true
	}
	return strings.HasPrefix(n, "python")
}

// interpreterOpts lists an interpreter's options that give its program on the
// command line (inline code, a module, or a file named by the option) and its
// short options that take the next word as a value unless it is attached. A
// short option missing from the table is read as a flag.
type interpreterOpts struct {
	code, value string
	codeLong    []string
}

var interpreterOptions = map[string]interpreterOpts{
	"python":    {code: "cm", value: "WX"},
	"node":      {code: "ep", value: "rC", codeLong: []string{"--eval", "--print"}},
	"bun":       {code: "ep", value: "r", codeLong: []string{"--eval", "--print"}},
	"ruby":      {code: "e", value: "rICE"},
	"perl":      {code: "eE", value: "IMm"},
	"php":       {code: "rRBEfF", value: "cdz", codeLong: []string{"--run", "--file", "--process-begin", "--process-code", "--process-file", "--process-end"}},
	"lua":       {code: "e", value: "l"},
	"osascript": {code: "e", value: "ls"},
}

// interpreterProgram reads the arguments of the interpreter n as it does and
// returns the index in args of its script operand, or -1. code is set when an
// option gives the program instead, and opts when an option came before the
// program. With neither a script nor code, the program is read from stdin.
func interpreterProgram(n string, args []string) (script int, code, opts bool) {
	if strings.HasPrefix(n, "python") {
		n = "python"
	} else if n == "nodejs" {
		n = "node"
	}
	o := interpreterOptions[n]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-":
			return -1, false, opts
		case a == "--":
			if i+1 < len(args) {
				return i + 1, false, true
			}
			return -1, false, true
		case strings.HasPrefix(a, "--"):
			opts = true
			long, _, attached := strings.Cut(a, "=")
			if slices.Contains(o.codeLong, long) {
				return -1, true, true
			}
			// Only the interpreter knows which long options take a value;
			// reading every one as taking the next word keeps a value from
			// passing for the script, at the cost of missing a script.
			if !attached {
				i++
			}
		case strings.HasPrefix(a, "-"):
			opts = true
			// A cluster such as -ne or -uW: the first option that takes a
			// value takes the rest of the word, or the next word.
			for j := 1; j < len(a); j++ {
				if strings.IndexByte(o.code, a[j]) >= 0 {
					return -1, true, true
				}
				if strings.IndexByte(o.value, a[j]) >= 0 {
					if j == len(a)-1 {
						i++
					}
					break
				}
			}
		default:
			return i, false, opts
		}
	}
	return -1, false, opts
}

// hasScript reports whether the interpreter n is given its program in args,
// so that stdin is data rather than the program.
func hasScript(n string, args []string) bool {
	script, code, _ := interpreterProgram(n, args)
	return script >= 0 || code
}

func pipeToShell(u shell.Unit, _ Env) (string, bool) {
	if !u.StdinPipe {
		return "", false
	}
	n, args := name(u), u.Argv[1:]
	if n == "sudo" || n == "doas" {
		// The program sudo runs is not a unit of its own, and an option value
		// such as `-u python3` can look like one, so every word after sudo is
		// tried as the program.
		for i, a := range args {
			b := filepath.Base(a)
			if !strings.HasPrefix(a, "-") && (shellNames[b] || isInterpreter(b) && !hasScript(b, args[i+1:])) {
				return b, true
			}
		}
		return "", false
	}
	if shellNames[n] {
		return n, true
	}
	if isInterpreter(n) && !hasScript(n, args) {
		return n, true
	}
	return "", false
}

// shellScript reports whether a shell unit runs a script given with -c, and
// whether that script or the script operand is dynamic.
func shellScript(u shell.Unit) (hasC, dynamicScript bool) {
	for i := 1; i < len(u.Argv); i++ {
		a := u.Argv[i]
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'c') {
			hasC = true
			continue
		}
		if strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+") {
			continue
		}
		return hasC, u.Dynamic && isDynamicSpelling(a)
	}
	return hasC, false
}

func isDynamicSpelling(a string) bool {
	return strings.ContainsAny(a, "$`*?[{^") || strings.HasPrefix(a, "<(") || strings.HasPrefix(a, ">(") || shell.EqualsWord(a)
}

func dynamicExec(u shell.Unit, _ Env) (string, bool) {
	n := name(u)
	switch n {
	case "eval", "source", ".":
		return n, true
	case "print":
		if zshPromptCode(u.Argv[1:], u.Dynamic) {
			return "print -P with an expansion", true
		}
	}
	if !shellNames[n] {
		return "", false
	}
	for _, a := range u.Argv[1:] {
		if a == "--rcfile" || a == "--init-file" || strings.HasPrefix(a, "--rcfile=") || strings.HasPrefix(a, "--init-file=") {
			return n + " with a startup file", true
		}
	}
	// A shell unit with -c reaches the rules only when its script was not
	// re-parsed into units: dynamic, substituted by xargs or find, or zsh.
	hasC, dynScript := shellScript(u)
	if hasC || dynScript {
		return "unparsed " + n + " script", true
	}
	for _, r := range u.Redirects {
		if strings.HasSuffix(r.Op, "<<") || strings.HasSuffix(r.Op, "<<-") || strings.HasSuffix(r.Op, "<<<") {
			return "here-document into " + n, true
		}
	}
	return "", false
}

// zshPromptCode reports zsh's print -P given a $, a backquote or a dynamic
// argument: with the promptsubst option, which shell snapshots often set,
// the prompt expansion of -P runs $(...) and backquotes even inside single
// quotes or in the names a glob expands to. -P counts anywhere before --,
// since options such as -u and -C take the next word as their value.
func zshPromptCode(args []string, dynamic bool) bool {
	prompt := false
	for _, a := range args {
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "P") {
			prompt = true
		}
	}
	if !prompt {
		return false
	}
	if dynamic {
		return true
	}
	for _, a := range args {
		if strings.ContainsAny(a, "$`") {
			return true
		}
	}
	return false
}

// candidates splits a word into the strings that may be paths: the word
// itself, the value after = and each :-separated segment.
func candidates(a string) []string {
	out := []string{a}
	if _, v, ok := strings.Cut(a, "="); ok {
		out = append(out, v)
	}
	if strings.Contains(a, ":") {
		out = append(out, strings.Split(a, ":")...)
	}
	return out
}

var sensitiveNames = []string{".ssh", ".aws", ".gnupg", ".netrc", ".claude", ".codex"}

func (e Env) sensitiveDirs() []string {
	var dirs []string
	if e.Home != "" {
		for _, n := range sensitiveNames {
			dirs = append(dirs, filepath.Join(e.Home, n))
		}
		dirs = append(dirs, filepath.Join(e.Home, ".config", "gcloud"))
	}
	for _, d := range e.DataDirs {
		if d != "" {
			dirs = append(dirs, filepath.Clean(d))
		}
	}
	return dirs
}

// sensitive reports whether p names a sensitive location: by its resolved
// path, or by a path component that names one (which also covers dynamic
// spellings such as $HOME/.ssh and paths whose base is unknown). Names and
// paths compare without case, since the default macOS file system ignores it.
func (e Env) sensitive(p, cwd string) bool {
	clean := strings.ToLower(filepath.ToSlash(p))
	if sensitiveText(clean) {
		return true
	}
	if abs, ok := e.resolve(p, cwd); ok {
		abs = strings.ToLower(abs)
		for _, d := range e.sensitiveDirs() {
			if within(abs, strings.ToLower(d)) {
				return true
			}
		}
	}
	return false
}

// sensitiveText reports a lowercased path whose components name a sensitive
// location.
func sensitiveText(clean string) bool {
	for _, comp := range strings.Split(clean, "/") {
		for _, n := range sensitiveNames {
			if comp == n {
				return true
			}
		}
		if strings.HasPrefix(comp, ".env") {
			return true
		}
	}
	// Codex's data directory is named like .claude's, by its components, so
	// that a path whose base nod cannot resolve still matches. Only the pair
	// is sensitive: a project may have a directory of its own named .agents.
	// The pairs are looked for both as written and after path.Clean, so that
	// neither "a//b", "a/./b" nor "a/x/../b" hides them.
	for _, p := range sensitivePairs {
		pair := p[0] + "/" + p[1]
		if strings.Contains(clean, pair) || strings.Contains(path.Clean(clean), pair) {
			return true
		}
	}
	return false
}

// sensitivePairs are sensitive locations named by two path components.
var sensitivePairs = [][2]string{{".config", "gcloud"}, {".agents", "nod"}}

// dynamicSensitive reports a dynamic word that may expand into a sensitive
// location nod cannot see: one that refers to the home directory, whose path
// resolved against cwd has a glob or an expansion directly under the home
// directory (/home/u/${x}sh), or whose path, as written, cleaned or resolved,
// has a dot-component built from a glob, an expansion or a brace alternative
// (~/.ss?, .$x, {a,}.env, $x.env), or such a component next to a name of a sensitive
// pair (/home/u/.agents/n?d, /home/u/$x/nod). A
// pair matches wherever it is in the path, since a symbolic link may lead
// there from anywhere; a project's own .agents/*.md therefore asks as well.
func (e Env) dynamicSensitive(a, cwd string) bool {
	if strings.Contains(a, "~") || strings.Contains(a, "$HOME") || strings.Contains(a, "${HOME") {
		return true
	}
	lower := strings.ToLower(a)
	spellings := []string{lower, path.Clean(lower)}
	if abs, ok := e.resolve(a, cwd); ok {
		abs = strings.ToLower(filepath.ToSlash(abs))
		if e.Home != "" {
			rest, under := strings.CutPrefix(abs, strings.ToLower(filepath.ToSlash(e.Home))+"/")
			if first, _, _ := strings.Cut(rest, "/"); under && isDynamicComp(first) {
				return true
			}
		}
		spellings = append(spellings, abs)
	}
	for _, sp := range spellings {
		comps := strings.Split(sp, "/")
		for i := range comps {
			comps[i] = strings.Trim(comps[i], `"'`)
		}
		for i, comp := range comps {
			if strings.HasPrefix(comp, ".") && isDynamicComp(comp) || mayStartWithDot(comp) {
				return true
			}
			if i+1 == len(comps) {
				continue
			}
			for _, p := range sensitivePairs {
				if comp == p[0] && isDynamicComp(comps[i+1]) || isDynamicComp(comp) && comps[i+1] == p[1] {
					return true
				}
			}
		}
	}
	return false
}

// isDynamicComp reports a component built from a glob, an expansion or a
// brace; a brace whose alternatives hold a slash leaves "}" or "," in a later
// component, as {x,a/.ssh} leaves ".ssh}".
func isDynamicComp(comp string) bool {
	return strings.ContainsAny(comp, "*?[{}^$`,")
}

// mayStartWithDot reports a component that begins with an expansion or a
// brace and holds a dot: an empty expansion or alternative may leave the dot
// first, as {a,}.env and $x.env do. A $'...' or $"..." string may spell the
// dot with an escape ($'\x2e'env), so it counts without one.
func mayStartWithDot(comp string) bool {
	if strings.HasPrefix(comp, "$'") || strings.HasPrefix(comp, `$"`) {
		return true
	}
	c := strings.NewReplacer(`\`, "", `'`, "", `"`, "").Replace(comp)
	return c != "" && strings.ContainsRune("{$`", rune(c[0])) && strings.Contains(c, ".")
}

func sensitivePath(u shell.Unit, e Env) (string, bool) {
	for _, a := range u.Argv {
		for _, c := range candidates(a) {
			if c != "" && e.sensitive(c, u.EffCwd) {
				return a, true
			}
		}
		if u.Dynamic && isDynamicSpelling(a) && e.dynamicSensitive(a, u.EffCwd) {
			return a, true
		}
	}
	for _, r := range u.Redirects {
		if isHeredoc(r.Op) {
			continue
		}
		if e.sensitive(r.Target, u.EffCwd) || r.Dynamic && e.dynamicSensitive(r.Target, u.EffCwd) {
			return r.Target, true
		}
	}
	return "", false
}

// CheckCommand runs the whole-command part of the built-in rules: the command
// text, assignments and here-documents included, must not name a sensitive
// location anywhere, because a value can reach a unit through a variable that
// the unit only shows as $X. A match has Unit -1.
func CheckCommand(command string, e Env) []Match {
	lower := strings.ToLower(command)
	for _, word := range strings.FieldsFunc(lower, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == ';' || r == '|' || r == '&' || r == '(' || r == ')' || r == '<' || r == '>' || r == '=' || r == ':' || r == '"' || r == '\'' || r == '`'
	}) {
		if sensitiveText(word) {
			return []Match{{Rule: RuleSensitivePath, Unit: -1, Detail: "the command names " + word}}
		}
	}
	for _, d := range e.DataDirs {
		if d != "" && strings.Contains(lower, strings.ToLower(filepath.Clean(d))) {
			return []Match{{Rule: RuleSensitivePath, Unit: -1, Detail: "the command names a nod data directory"}}
		}
	}
	return nil
}

func isHeredoc(op string) bool {
	return strings.HasSuffix(op, "<<") || strings.HasSuffix(op, "<<-") || strings.HasSuffix(op, "<<<")
}

// isWrite reports whether op writes its target. Duplicating or closing a file
// descriptor (2>&1, >&-) writes nothing.
func isWrite(r shell.Redir) bool {
	op := strings.TrimLeft(r.Op, "0123456789")
	switch op {
	case ">", ">>", ">|", "&>", "&>>", "<>":
		return true
	case ">&":
		return r.Dynamic || !(r.Target == "-" || isDigits(r.Target))
	}
	return false
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

var deviceExceptions = map[string]bool{"/dev/null": true, "/dev/stdout": true, "/dev/stderr": true}

func writeOutside(u shell.Unit, e Env) (string, bool) {
	for _, r := range u.Redirects {
		if !isWrite(r) {
			continue
		}
		if r.Dynamic {
			if e.underTmpdirSpelling(r.Target) && len(e.linked) == 0 && !e.linkedAll {
				continue
			}
			return r.Target, true
		}
		// /dev/stdout is itself a link on Linux, to a pipe or a terminal.
		if abs, ok := e.resolve(r.Target, u.EffCwd); ok && deviceExceptions[abs] {
			continue
		}
		real, ok := e.real(r.Target, u.EffCwd, true)
		if !ok {
			return r.Target, true
		}
		if e.inScratch(real) {
			continue
		}
		if e.root == "" || !within(real, e.root) {
			return r.Target, true
		}
	}
	return "", false
}

func (e Env) inScratch(p string) bool {
	for _, d := range e.scratch {
		if within(p, d) {
			return true
		}
	}
	return false
}

// underTmpdirSpelling accepts a dynamic target spelled as $TMPDIR/... with no
// other expansion and no "..", when TMPDIR is known.
func (e Env) underTmpdirSpelling(t string) bool {
	if e.TmpDir == "" {
		return false
	}
	t = strings.Trim(t, `"`)
	for _, p := range []string{"$TMPDIR/", "${TMPDIR}/"} {
		if rest, ok := strings.CutPrefix(t, p); ok {
			return rest != "" && !strings.ContainsAny(rest, "$`*?[{\"'\\") && !strings.Contains(rest, "..")
		}
	}
	return false
}

func recursiveRm(argv []string) bool {
	for _, a := range argv[1:] {
		if a == "--" {
			return false
		}
		if a == "--recursive" {
			return true
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a, "rR") {
			return true
		}
	}
	return false
}

func rmOutside(u shell.Unit, e Env) (string, bool) {
	if name(u) != "rm" || !recursiveRm(u.Argv) {
		return "", false
	}
	var targets []string
	afterDash := false
	for _, a := range u.Argv[1:] {
		if !afterDash && a == "--" {
			afterDash = true
			continue
		}
		if !afterDash && strings.HasPrefix(a, "-") && a != "-" {
			continue
		}
		targets = append(targets, a)
	}
	if len(targets) == 0 {
		if u.Dynamic {
			return "targets come from input", true
		}
		return "", false
	}
	for _, t := range targets {
		if isDynamicSpelling(t) && u.Dynamic || t == "/" || t == "~" || t == "~/" {
			return t, true
		}
		// rm -r removes a link given without a trailing slash, not what it
		// points to.
		real, ok := e.real(t, u.EffCwd, strings.HasSuffix(t, "/"))
		if !ok || e.root == "" || real == e.root || !within(real, e.root) {
			return t, true
		}
	}
	return "", false
}

func forceProtected(u shell.Unit, _ Env) (string, bool) {
	if u.Key != "git push" {
		return "", false
	}
	args := u.Argv[1:]
	gitValueFlags := map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true, "--super-prefix": true, "--config-env": true}
	for i := 0; i < len(args); i++ {
		if gitValueFlags[args[i]] {
			i++
			continue
		}
		if args[i] == "push" {
			args = args[i+1:]
			break
		}
	}
	force := false
	var positional []string
	valueOptions := map[string]bool{"--repo": true, "-o": true, "--push-option": true, "--receive-pack": true, "--exec": true}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-f" || a == "--force" || a == "--mirror" || strings.HasPrefix(a, "--force-with-lease") || a == "--force-if-includes":
			force = true
		case valueOptions[a]:
			i++
		case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'f'):
			force = true
		case strings.HasPrefix(a, "-"):
		default:
			positional = append(positional, a)
		}
	}
	refspecs := positional
	if len(refspecs) > 0 {
		refspecs = refspecs[1:] // the remote
	}
	for _, r := range refspecs {
		if strings.HasPrefix(r, "+") {
			force = true
		}
	}
	if !force {
		return "", false
	}
	if len(refspecs) == 0 {
		return "force push without a branch", true
	}
	for _, r := range refspecs {
		if u.Dynamic && isDynamicSpelling(r) {
			return r, true
		}
		dst := strings.TrimPrefix(r, "+")
		if _, d, ok := strings.Cut(dst, ":"); ok {
			dst = d
		}
		dst = strings.TrimPrefix(dst, "refs/heads/")
		if dst == "main" || dst == "master" || strings.HasPrefix(dst, "release/") || dst == "HEAD" || dst == "" || dst == "@" {
			return r, true
		}
	}
	return "", false
}

var riskyNames = map[string]bool{
	"PATH": true, "GIT_SSH_COMMAND": true, "GIT_SSH": true, "GIT_ASKPASS": true, "SSH_ASKPASS": true,
	"GIT_EXEC_PATH": true, "GIT_EDITOR": true, "GIT_PAGER": true, "GIT_PROXY_COMMAND": true, "GIT_EXTERNAL_DIFF": true,
	"NODE_OPTIONS": true, "NODE_PATH": true, "PYTHONPATH": true, "PYTHONSTARTUP": true, "PYTHONHOME": true,
	"PERL5OPT": true, "PERL5LIB": true, "RUBYOPT": true, "RUBYLIB": true, "BASH_ENV": true, "ENV": true,
	"PROMPT_COMMAND": true, "IFS": true, "PS4": true, "SHELLOPTS": true, "BASHOPTS": true, "PAGER": true,
	"EDITOR": true, "VISUAL": true, "LESSOPEN": true, "MANPAGER": true, "HOME": true,
}

func risky(n string) bool {
	return riskyNames[n] || strings.HasPrefix(n, "LD_") || strings.HasPrefix(n, "DYLD_") || strings.HasPrefix(n, "GIT_CONFIG")
}

func riskyEnv(u shell.Unit, _ Env) (string, bool) {
	for _, n := range u.Env {
		if risky(n) {
			return n, true
		}
	}
	if u.Key == "export" {
		for _, a := range u.Argv[1:] {
			n, _, ok := strings.Cut(a, "=")
			if n = strings.TrimSuffix(n, "+"); ok && risky(n) {
				return n, true
			}
		}
	}
	return "", false
}

func system(u shell.Unit, _ Env) (string, bool) {
	n := name(u)
	switch n {
	case "dd", "shutdown", "reboot", "launchctl", "systemctl", "crontab":
		return n, true
	}
	if strings.HasPrefix(n, "mkfs") {
		return n, true
	}
	return "", false
}

// resolve turns p into an absolute, cleaned path: ~ and ~/ from Home, a
// relative path from cwd. It reports false when that cannot be done.
func (e Env) resolve(p, cwd string) (string, bool) {
	switch {
	case p == "~" || strings.HasPrefix(p, "~/"):
		if e.Home == "" {
			return "", false
		}
		return filepath.Join(e.Home, strings.TrimPrefix(p, "~")), true
	case strings.HasPrefix(p, "~"):
		return "", false
	case filepath.IsAbs(p):
		return filepath.Clean(p), true
	case cwd == "":
		return "", false
	default:
		return filepath.Join(cwd, p), true
	}
}

// real is the path p with its symbolic links followed, the last component
// only when followLast is set. It reports false for a path an earlier ln, mv
// or cp of the command may have replaced.
func (e Env) real(p, cwd string, followLast bool) (string, bool) {
	abs, ok := e.resolve(p, cwd)
	if !ok || e.linkedAll {
		return "", false
	}
	loc := e.located(p, cwd, followLast)
	// Linked operands are compared in both spellings, and without case,
	// since the default macOS file system ignores it.
	for _, l := range e.linked {
		for _, c := range []string{abs, loc, e.located(p, cwd, true)} {
			if within(strings.ToLower(c), strings.ToLower(l)) {
				return "", false
			}
		}
	}
	return loc, true
}

// located follows the links in the path p as written, the last component
// only when followLast is set or p ends in a slash. The path must resolve.
func (e Env) located(p, cwd string, followLast bool) string {
	// In link/.. the .. goes up from where the link points, not back to the
	// link's directory, so the path is followed as written.
	raw := p
	switch {
	case p == "~" || strings.HasPrefix(p, "~/"):
		raw = e.Home + strings.TrimPrefix(p, "~")
	case !filepath.IsAbs(p):
		raw = cwd + "/" + p
	}
	if followLast || strings.HasSuffix(raw, "/") {
		return realPath(raw)
	}
	i := strings.LastIndexByte(raw, '/')
	return filepath.Join(realPath(raw[:i+1]), raw[i+1:])
}

// realPath follows the symbolic links in the absolute path p one component at
// a time, as the kernel does. A component that does not exist yet is kept as
// a directory, since an earlier unit may create it, and a later .. goes back
// above it. A link whose target does not exist is still followed: writing
// through it creates the target.
func realPath(p string) string {
	split := func(s string) []string { return strings.FieldsFunc(s, func(r rune) bool { return r == '/' }) }
	resolved, rest := "/", split(p)
	for hops := 0; len(rest) > 0; {
		c := rest[0]
		rest = rest[1:]
		switch c {
		case ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, c)
		fi, err := os.Lstat(next)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			resolved = next
			continue
		}
		target, err := os.Readlink(next)
		if hops++; err != nil || hops > 40 {
			resolved = next
			continue
		}
		if filepath.IsAbs(target) {
			resolved = "/"
		}
		rest = append(split(target), rest...)
	}
	return resolved
}

func within(p, dir string) bool {
	if dir == "/" {
		return strings.HasPrefix(p, "/")
	}
	return p == dir || strings.HasPrefix(p, dir+"/")
}
