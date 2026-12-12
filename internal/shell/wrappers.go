package shell

import (
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// nameChars are the characters of a command name that zsh's =cmd expansion
// looks up.
const nameChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.+-"

// EqualsWord reports a word that zsh, with its default equals option,
// replaces with the path PATH gives the name after =: =python3 becomes
// /usr/bin/python3.
func EqualsWord(w string) bool {
	return len(w) > 1 && w[0] == '=' && strings.IndexByte(nameChars, w[1]) >= 0
}

// equalsName reports =name written with name characters only, the form of
// a command name zsh looks up on PATH.
func equalsName(w string) bool {
	return EqualsWord(w) && strings.Trim(w[1:], nameChars) == ""
}

// maxShellDepth bounds nested `bash -c` re-parsing.
const maxShellDepth = 4

// trivialKeys are builtins that need no card (spec §5.1). Hard rules still
// check their arguments and redirections.
var trivialKeys = map[string]bool{
	"cd": true, "echo": true, "printf": true, "true": true, "false": true,
	"test": true, "[": true, "pwd": true, "export": true, ":": true,
}

// IsTrivial reports whether u needs no card: a trivial builtin, or a unit
// without a command (assignments or redirections only). A command run by
// xargs or find -exec receives arguments nod never sees, so it is never
// trivial.
func IsTrivial(u Unit) bool {
	for _, v := range u.Via {
		if v == "xargs" || v == "find -exec" {
			return false
		}
	}
	return u.Key == "" || trivialKeys[u.Key]
}

// reparsedShells are the shells whose -c script is re-parsed with the Bash
// grammar. zsh stays a unit of its own: its grammar differs.
var reparsedShells = map[string]bool{"bash": true, "sh": true}

// resolve strips wrappers from a simple command, handles xargs, `bash -c`
// and find's -exec, emits the resulting units and returns the working
// directory after the command. cwd is the directory before it. forceDynamic
// marks every resulting unit dynamic (commands run by xargs or find).
func (w *walker) resolve(u Unit, dyn []bool, cwd string, forceDynamic bool) (string, error) {
	wrapped := false
	for {
		if equalsName(u.Argv[0]) {
			// zsh runs =cmd as the path PATH gives cmd; bash looks for a
			// program named =cmd, which fails. Either way cmd is judged.
			u.Argv = append([]string{u.Argv[0][1:]}, u.Argv[1:]...)
			dyn = append([]bool{false}, dyn[1:]...)
			u.Via = append(append([]string(nil), u.Via...), "=")
			// For =cd zsh runs a program, not the builtin, so the shell
			// stays where it was.
			wrapped = true
		}
		if dyn[0] {
			return "", unsupported("command name is not a literal")
		}
		name := filepath.Base(u.Argv[0])
		var next int
		var err error
		switch name {
		case "env", "timeout", "nice", "nohup", "time", "command", "exec":
			next, err = stripWrapper(name, &u, dyn)
		case "builtin":
			// builtin runs the shell's own command of that name, or fails.
			next = 1
			if len(u.Argv) > 1 && !dyn[1] && u.Argv[1] == "--" {
				next = 2
			} else if len(u.Argv) > 1 && strings.HasPrefix(u.Argv[1], "-") && u.Argv[1] != "-" {
				return "", unsupported("builtin option %s", u.Argv[1])
			}
		case "noglob", "nocorrect", "-":
			// zsh precommand modifiers; in bash a program by these names
			// is looked for and normally not found.
			next = 1
		case "repeat":
			// zsh's short repeat N cmd runs cmd N times.
			if len(u.Argv) < 3 || dyn[1] || !isNumber(u.Argv[1]) {
				return "", unsupported("repeat count")
			}
			next = 2
		case "xargs":
			next, err = xargsCommand(u.Argv, dyn)
			if next > 0 {
				forceDynamic = true
			}
		case "find":
			return cwd, w.find(u, dyn, forceDynamic)
		default:
			if reparsedShells[name] && !forceDynamic {
				// Under xargs or find the script text gets file names
				// substituted into it, so it is not literal.
				done, err := w.shellC(u, dyn, forceDynamic)
				if err != nil || done {
					return cwd, err
				}
			}
		}
		if err != nil {
			return "", err
		}
		if next <= 0 || next >= len(u.Argv) {
			break
		}
		wrapped = true
		u.Via = append(append([]string(nil), u.Via...), name)
		u.Argv = u.Argv[next:]
		dyn = dyn[next:]
	}
	if err := checkNameArgs(u.Argv, dyn); err != nil {
		return "", err
	}
	if forceDynamic || slices.Contains(dyn, true) {
		u.Dynamic = true
	}
	u.Key = w.keys.Key(u.Argv, dyn)
	w.emit(u)
	switch u.Key {
	case "cd":
		if wrapped {
			// A wrapper may run cd in another process or not at all.
			return "", nil
		}
		return cdTarget(u, dyn, cwd, w.cdpath), nil
	case "pushd", "popd", "builtin":
		return "", nil
	}
	return cwd, nil
}

// stripWrapper parses the options of a transparent wrapper and returns the
// index of the wrapped command, or 0 when the wrapper runs nothing (env alone,
// command -v, exec with redirections only). Unknown options are unsupported.
func stripWrapper(name string, u *Unit, dyn []bool) (int, error) {
	argv := u.Argv
	i := 1
	value := func() (string, error) {
		if i+1 >= len(argv) {
			return "", unsupported("%s option without a value", name)
		}
		i += 2
		return argv[i-1], nil
	}
	for i < len(argv) {
		if dyn[i] {
			return 0, unsupported("dynamic %s argument", name)
		}
		a := argv[i]
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" && name != "env" {
			if name == "env" && isAssignment(a) {
				u.Env = append(u.Env, a[:strings.IndexByte(a, '=')])
				i++
				continue
			}
			if name == "timeout" {
				i++ // the duration
			}
			break
		}
		switch name {
		case "env":
			switch {
			case a == "-" || a == "-i" || a == "--ignore-environment" || a == "-0" || a == "--null" || a == "-v" || a == "--debug":
				i++
			case a == "-u" || a == "--unset":
				if _, err := value(); err != nil {
					return 0, err
				}
			case strings.HasPrefix(a, "--unset=") || strings.HasPrefix(a, "-u"):
				i++
			case a == "-C" || a == "--chdir":
				dir, err := value()
				if err != nil {
					return 0, err
				}
				u.EffCwd = joinDir(u.EffCwd, dir)
			case strings.HasPrefix(a, "--chdir="):
				u.EffCwd = joinDir(u.EffCwd, strings.TrimPrefix(a, "--chdir="))
				i++
			case strings.HasPrefix(a, "-C"):
				u.EffCwd = joinDir(u.EffCwd, strings.TrimPrefix(a, "-C"))
				i++
			default:
				return 0, unsupported("env option %s", a)
			}
		case "timeout":
			switch {
			case a == "-s" || a == "--signal" || a == "-k" || a == "--kill-after":
				if _, err := value(); err != nil {
					return 0, err
				}
			case a == "--preserve-status" || a == "--foreground" || a == "-v" || a == "--verbose",
				strings.HasPrefix(a, "--signal=") || strings.HasPrefix(a, "--kill-after="),
				len(a) > 2 && (a[:2] == "-s" || a[:2] == "-k"):
				i++
			default:
				return 0, unsupported("timeout option %s", a)
			}
		case "nice":
			switch {
			case a == "-n" || a == "--adjustment":
				if _, err := value(); err != nil {
					return 0, err
				}
			case strings.HasPrefix(a, "--adjustment=") || len(a) > 2 && a[:2] == "-n" || isNumber(strings.TrimLeft(a[1:], "+-")):
				i++
			default:
				return 0, unsupported("nice option %s", a)
			}
		case "time":
			switch {
			case a == "-p" || a == "-l" || a == "-v" || a == "--verbose" || a == "--portability" || a == "-q" || a == "--quiet",
				a == "-a" || a == "--append":
				i++
			case a == "-o" || a == "--output":
				f, err := value()
				if err != nil {
					return 0, err
				}
				u.Redirects = append(u.Redirects, Redir{Op: ">", Target: f})
			case strings.HasPrefix(a, "--output="):
				u.Redirects = append(u.Redirects, Redir{Op: ">", Target: strings.TrimPrefix(a, "--output=")})
				i++
			case a == "-f" || a == "--format":
				if _, err := value(); err != nil {
					return 0, err
				}
			case strings.HasPrefix(a, "--format="):
				i++
			default:
				return 0, unsupported("time option %s", a)
			}
		case "command":
			switch a {
			case "-p":
				i++
			case "-v", "-V":
				return 0, nil
			default:
				return 0, unsupported("command option %s", a)
			}
		case "exec":
			switch a {
			case "-c", "-l":
				i++
			case "-a":
				if _, err := value(); err != nil {
					return 0, err
				}
			default:
				return 0, unsupported("exec option %s", a)
			}
		case "nohup":
			return 0, unsupported("nohup option %s", a)
		}
	}
	if i >= len(argv) {
		return 0, nil
	}
	return i, nil
}

func isAssignment(a string) bool {
	eq := strings.IndexByte(a, '=')
	if eq <= 0 {
		return false
	}
	for k, r := range a[:eq] {
		ok := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || k > 0 && r >= '0' && r <= '9'
		if !ok {
			return false
		}
	}
	return true
}

// xargsCommand returns the index of the command xargs runs, or 0 when none is
// given.
func xargsCommand(argv []string, dyn []bool) (int, error) {
	valueOptions := map[string]bool{"-I": true, "-L": true, "-n": true, "-P": true, "-s": true, "-E": true, "-d": true, "-a": true,
		"--arg-file": true, "--delimiter": true, "--max-args": true, "--max-lines": true, "--max-procs": true, "--max-chars": true, "--eof": true}
	boolOptions := map[string]bool{"-0": true, "--null": true, "-r": true, "--no-run-if-empty": true, "-t": true, "--verbose": true,
		"-p": true, "--interactive": true, "-x": true, "--exit": true, "-o": true, "--open-tty": true}
	for i := 1; i < len(argv); i++ {
		if dyn[i] {
			return 0, unsupported("dynamic xargs argument")
		}
		a := argv[i]
		switch {
		case a == "--":
			if i+1 < len(argv) {
				return i + 1, nil
			}
			return 0, nil
		case !strings.HasPrefix(a, "-") || a == "-":
			return i, nil
		case valueOptions[a]:
			i++
		case boolOptions[a], strings.HasPrefix(a, "--") && strings.Contains(a, "="):
		case len(a) > 2 && strings.ContainsAny(a[1:2], "ILnPsEdaile"):
			// A short value option with its value attached (-I{}, -n1), or an
			// optional-value option (-i, -l, -e) written with its value.
		case a == "-i" || a == "-l" || a == "-e":
		default:
			return 0, unsupported("xargs option %s", a)
		}
	}
	return 0, nil
}

// shellC handles bash/sh/zsh. With -c and a literal script it re-parses the
// script and emits its units (done is true). Without -c, or with a dynamic
// script, the shell stays a unit of its own and hard rules decide.
func (w *walker) shellC(u Unit, dyn []bool, forceDynamic bool) (bool, error) {
	argv := u.Argv
	sawC := false
	i := 1
	for ; i < len(argv); i++ {
		a := argv[i]
		if dyn[i] {
			break
		}
		if a == "--" || a == "-" {
			i++
			break
		}
		if strings.HasPrefix(a, "--") {
			if a == "--rcfile" || a == "--init-file" {
				// The shell runs that file first; its code is not in
				// the command, so the shell stays a unit.
				return false, nil
			}
			continue
		}
		if (a[0] == '-' || a[0] == '+') && len(a) > 1 {
			if a[0] == '-' && strings.ContainsRune(a, 's') {
				// -s reads commands from stdin as well.
				return false, nil
			}
			if a[0] == '-' && strings.ContainsRune(a, 'c') {
				sawC = true
			}
			if strings.ContainsAny(a, "oO") {
				i++
			}
			continue
		}
		break
	}
	if !sawC || i >= len(argv) || dyn[i] {
		return false, nil
	}
	if w.depth >= maxShellDepth {
		return false, unsupported("shell -c nested too deeply")
	}
	script := argv[i]
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(script), "")
	if err != nil {
		return false, unsupported("parse error in %s -c: %v", filepath.Base(argv[0]), err)
	}
	child := &walker{src: script, keys: w.keys, cdpath: w.cdpath, depth: w.depth + 1}
	sc := scope{
		cwd:        u.EffCwd,
		stdinPipe:  u.StdinPipe,
		background: u.Background,
		redirs:     u.Redirects,
		via:        append(append([]string(nil), u.Via...), filepath.Base(argv[0])+" -c"),
	}
	if _, err := child.stmts(file.Stmts, sc); err != nil {
		return false, err
	}
	outerDynamic := forceDynamic || u.Dynamic
	for _, cu := range child.units {
		cu.Env = append(append([]string(nil), u.Env...), cu.Env...)
		if outerDynamic {
			cu.Dynamic = true
		}
		w.emit(cu)
	}
	return true, nil
}

var findExec = map[string]bool{"-exec": true, "-execdir": true, "-ok": true, "-okdir": true}

var findWrites = map[string]bool{"-fprint": true, "-fprint0": true, "-fls": true, "-fprintf": true}

// find keys a find with -exec or -delete as `find -exec` / `find -delete`
// and makes each command inside -exec a unit of its own.
func (w *walker) find(u Unit, dyn []bool, forceDynamic bool) error {
	type inner struct {
		argv []string
		dyn  []bool
		dir  bool
	}
	var inners []inner
	hasDelete, hasExec := false, false
	for i := 1; i < len(u.Argv); i++ {
		a := u.Argv[i]
		switch {
		case findExec[a] && !dyn[i]:
			hasExec = true
			j := i + 1
			for j < len(u.Argv) && (dyn[j] || u.Argv[j] != ";" && u.Argv[j] != "+") {
				j++
			}
			inners = append(inners, inner{u.Argv[i+1 : j], dyn[i+1 : j], strings.HasSuffix(a, "dir")})
			i = j
		case a == "-delete" && !dyn[i]:
			hasDelete = true
		case findWrites[a] && !dyn[i] && i+1 < len(u.Argv):
			u.Redirects = append(append([]Redir(nil), u.Redirects...), Redir{Op: ">", Target: u.Argv[i+1], Dynamic: dyn[i+1]})
			i++
		}
	}
	if forceDynamic {
		u.Dynamic = true
	}
	switch {
	case hasDelete:
		u.Key = "find -delete"
	case hasExec:
		u.Key = "find -exec"
	default:
		u.Key = w.keys.Key(u.Argv, dyn)
	}
	w.emit(u)
	for _, in := range inners {
		if len(in.argv) == 0 {
			continue
		}
		if in.argv[0] == "{}" {
			return unsupported("find -exec runs the found file")
		}
		cu := Unit{
			Argv:       in.argv,
			Env:        u.Env,
			Background: u.Background,
			Via:        append(append([]string(nil), u.Via...), "find -exec"),
			EffCwd:     u.EffCwd,
		}
		if in.dir {
			cu.EffCwd = ""
		}
		if _, err := w.resolve(cu, in.dyn, cu.EffCwd, true); err != nil {
			return err
		}
	}
	return nil
}

// cdTarget returns the directory after `cd`, resolved lexically, or "" when
// it cannot be known: no argument, -, ~, -P (symbolic links resolved), +N or
// -N (an entry of zsh's directory stack), extra arguments, a dynamic target,
// an unknown starting directory, or a bare relative name while CDPATH is set.
func cdTarget(u Unit, dyn []bool, cwd string, cdpath bool) string {
	args := u.Argv[1:]
	dargs := dyn[1:]
	for len(args) > 0 && (args[0] == "-L" || args[0] == "-e" || args[0] == "-@") {
		args, dargs = args[1:], dargs[1:]
	}
	if len(args) > 0 && args[0] == "--" {
		args, dargs = args[1:], dargs[1:]
	}
	if len(args) != 1 || dargs[0] {
		return ""
	}
	t := args[0]
	if strings.HasPrefix(t, "-") || strings.HasPrefix(t, "~") || dirStackEntry(t) {
		return ""
	}
	if cdpath && !filepath.IsAbs(t) && t != "." && t != ".." && !strings.HasPrefix(t, "./") && !strings.HasPrefix(t, "../") {
		return ""
	}
	return joinDir(cwd, t)
}

// dirStackEntry reports whether a cd argument is +N, which zsh reads as an
// entry of the directory stack. Claude Code restores the user's zsh options,
// so autopushd can fill the stack within one command.
func dirStackEntry(t string) bool {
	return len(t) > 1 && t[0] == '+' && strings.Trim(t[1:], "0123456789") == ""
}

// joinDir resolves dir against cwd lexically; the result is "" when it cannot
// be known.
func joinDir(cwd, dir string) string {
	switch {
	case dir == "" || strings.HasPrefix(dir, "~"):
		return ""
	case filepath.IsAbs(dir):
		return filepath.Clean(dir)
	case cwd == "":
		return ""
	default:
		return filepath.Join(cwd, dir)
	}
}
