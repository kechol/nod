package shell

import (
	"fmt"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// UnsupportedError reports that a command contains syntax nod does not walk.
// The whole tool call then falls through with reason unsupported_syntax.
type UnsupportedError struct {
	Detail string
}

func (e *UnsupportedError) Error() string { return "unsupported_syntax: " + e.Detail }

func unsupported(format string, args ...any) error {
	return &UnsupportedError{Detail: fmt.Sprintf(format, args...)}
}

// Parser turns Bash commands into units.
type Parser struct {
	// Keys is the subcommand table; nil means BuiltinKeys.
	Keys KeyTable
	// CDPATHSet reports that CDPATH is set in the environment the command
	// runs in, so `cd name` may not go to ./name.
	CDPATHSet bool
}

// Parse splits command into units. cwd is the directory the command starts in
// ("" if unknown). Any syntax outside the supported set (spec §5.1) returns an
// *UnsupportedError and no units.
func (p *Parser) Parse(command, cwd string) ([]Unit, error) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return nil, unsupported("parse error: %v", err)
	}
	keys := p.Keys
	if keys == nil {
		keys = BuiltinKeys()
	}
	w := &walker{src: command, keys: keys, cdpath: p.CDPATHSet}
	if _, err := w.stmts(file.Stmts, scope{cwd: cwd}); err != nil {
		return nil, err
	}
	return w.units, nil
}

// Parse splits command into units with the default parser.
func Parse(command, cwd string) ([]Unit, error) {
	return (&Parser{}).Parse(command, cwd)
}

type walker struct {
	src    string
	keys   KeyTable
	cdpath bool
	depth  int
	units  []Unit
}

// scope is what a statement inherits from the statements around it.
type scope struct {
	cwd        string
	stdinPipe  bool
	background bool
	redirs     []Redir
	via        []string
}

// stmts walks a list of statements. A statement after ; or a newline runs
// whether or not the one before succeeded, so a directory change there is
// uncertain: only && carries a cd target forward with certainty.
func (w *walker) stmts(stmts []*syntax.Stmt, sc scope) (string, error) {
	cwd := sc.cwd
	for i, s := range stmts {
		inner := sc
		inner.cwd = cwd
		next, err := w.stmt(s, inner)
		if err != nil {
			return "", err
		}
		// The last statement decides the list's exit status, so its
		// directory change holds for whatever runs after the list on &&.
		if next != cwd && i < len(stmts)-1 {
			next = ""
		}
		cwd = next
	}
	return cwd, nil
}

// stmt walks one statement and returns the working directory after it.
func (w *walker) stmt(s *syntax.Stmt, sc scope) (string, error) {
	if s.Coprocess || s.Disown {
		return "", unsupported("coprocess or disown")
	}
	inner := sc
	inner.redirs = append([]Redir(nil), sc.redirs...)
	for _, r := range s.Redirs {
		rd, err := w.redirect(r, sc)
		if err != nil {
			return "", err
		}
		inner.redirs = append(inner.redirs, rd)
	}
	if s.Background {
		inner.background = true
	}
	if s.Cmd == nil {
		w.emit(Unit{Redirects: inner.redirs, Background: inner.background, StdinPipe: inner.stdinPipe, EffCwd: inner.cwd})
		return sc.cwd, nil
	}
	cwd, err := w.command(s.Cmd, inner)
	if err != nil {
		return "", err
	}
	if s.Background {
		return sc.cwd, nil
	}
	// A negated statement succeeds when its command fails, so the statement
	// after && runs when a cd in it did not move.
	if s.Negated && cwd != sc.cwd {
		return "", nil
	}
	return cwd, nil
}

func (w *walker) command(cmd syntax.Command, sc scope) (string, error) {
	switch c := cmd.(type) {
	case *syntax.CallExpr:
		return w.call(c, sc)
	case *syntax.BinaryCmd:
		return w.binary(c, sc)
	case *syntax.Subshell:
		if _, err := w.stmts(c.Stmts, sc); err != nil {
			return "", err
		}
		return sc.cwd, nil
	case *syntax.Block:
		return w.stmts(c.Stmts, sc)
	case *syntax.TimeClause:
		if c.Stmt == nil {
			w.emit(Unit{Key: "time", Argv: []string{"time"}, Redirects: sc.redirs, Background: sc.background, StdinPipe: sc.stdinPipe, Via: sc.via, EffCwd: sc.cwd})
			return sc.cwd, nil
		}
		inner := sc
		inner.via = append(append([]string(nil), sc.via...), "time")
		return w.stmt(c.Stmt, inner)
	case *syntax.DeclClause:
		return w.decl(c, sc)
	case *syntax.FuncDecl:
		return "", unsupported("function definition")
	case *syntax.IfClause:
		return "", unsupported("if")
	case *syntax.WhileClause:
		return "", unsupported("while or until")
	case *syntax.ForClause:
		return "", unsupported("for or select")
	case *syntax.CaseClause:
		return "", unsupported("case")
	case *syntax.ArithmCmd:
		return "", unsupported("arithmetic command")
	case *syntax.TestClause:
		return "", unsupported("[[ test clause")
	case *syntax.LetClause:
		return "", unsupported("let")
	default:
		return "", unsupported("%T", cmd)
	}
}

func (w *walker) binary(c *syntax.BinaryCmd, sc scope) (string, error) {
	switch c.Op {
	case syntax.AndStmt:
		cx, err := w.stmt(c.X, sc)
		if err != nil {
			return "", err
		}
		inner := sc
		inner.cwd = cx
		return w.stmt(c.Y, inner)
	case syntax.OrStmt:
		cx, err := w.stmt(c.X, sc)
		if err != nil {
			return "", err
		}
		// Y runs only when X failed, so a directory change in X is uncertain.
		inner := sc
		if cx != sc.cwd {
			inner.cwd = ""
		}
		cy, err := w.stmt(c.Y, inner)
		if err != nil {
			return "", err
		}
		if cy != cx {
			return "", nil
		}
		return cy, nil
	case syntax.Pipe, syntax.PipeAll:
		if _, err := w.stmt(c.X, sc); err != nil {
			return "", err
		}
		inner := sc
		inner.stdinPipe = true
		cy, err := w.stmt(c.Y, inner)
		if err != nil {
			return "", err
		}
		// zsh runs the last command of a pipeline in the current shell, so a
		// cd there moves what follows; bash runs it in a subshell.
		if cy != sc.cwd {
			return "", nil
		}
		return sc.cwd, nil
	default:
		return "", unsupported("operator %s", c.Op)
	}
}

// decl handles `export`, which mvdan/sh parses as a declaration clause. Other
// declaration builtins are not supported.
func (w *walker) decl(c *syntax.DeclClause, sc scope) (string, error) {
	if c.Variant == nil || c.Variant.Value != "export" {
		name := ""
		if c.Variant != nil {
			name = c.Variant.Value
		}
		return "", unsupported("declaration %q", name)
	}
	u := Unit{Key: "export", Argv: []string{"export"}, Redirects: sc.redirs, Background: sc.background, StdinPipe: sc.stdinPipe, Via: sc.via, EffCwd: sc.cwd}
	for _, a := range c.Args {
		if a.Array != nil || a.Index != nil {
			return "", unsupported("array assignment")
		}
		var arg string
		switch {
		case a.Name != nil && a.Naked:
			arg = a.Name.Value
		case a.Name != nil:
			val, dyn, err := w.optWord(a.Value, sc)
			if err != nil {
				return "", err
			}
			op := "="
			if a.Append {
				op = "+="
			}
			arg = a.Name.Value + op + val
			u.Dynamic = u.Dynamic || dyn
		default:
			val, dyn, err := w.optWord(a.Value, sc)
			if err != nil {
				return "", err
			}
			if dyn {
				return "", unsupported("dynamic name in export")
			}
			arg = val
		}
		if name, _, _ := strings.Cut(arg, "="); strings.Contains(name, "[") {
			return "", unsupported("array subscript in an argument of export")
		}
		u.Argv = append(u.Argv, arg)
	}
	w.emit(u)
	return sc.cwd, nil
}

func (w *walker) call(c *syntax.CallExpr, sc scope) (string, error) {
	var env []string
	dynamicAssign := false
	for _, a := range c.Assigns {
		if a.Array != nil || a.Index != nil {
			return "", unsupported("array assignment")
		}
		if a.Name == nil {
			return "", unsupported("assignment without a name")
		}
		_, dyn, err := w.optWord(a.Value, sc)
		if err != nil {
			return "", err
		}
		dynamicAssign = dynamicAssign || dyn
		env = append(env, a.Name.Value)
	}
	if len(c.Args) == 0 {
		w.emit(Unit{Env: env, Dynamic: dynamicAssign, Redirects: sc.redirs, Background: sc.background, StdinPipe: sc.stdinPipe, Via: sc.via, EffCwd: sc.cwd})
		return sc.cwd, nil
	}
	if !staticWord(c.Args[0]) && !equalsName(c.Args[0].Lit()) {
		return "", unsupported("command name is not a literal")
	}
	u := Unit{Env: env, Redirects: sc.redirs, Background: sc.background, StdinPipe: sc.stdinPipe, Via: sc.via, EffCwd: sc.cwd}
	var dynamic []bool
	for _, arg := range c.Args {
		val, dyn, err := w.word(arg, sc)
		if err != nil {
			return "", err
		}
		u.Argv = append(u.Argv, val)
		dynamic = append(dynamic, dyn)
		// An =name word is dynamic only where it stays an argument;
		// resolve decides once wrappers and a leading =cmd are stripped.
		u.Dynamic = u.Dynamic || dyn && !equalsName(val)
	}
	return w.resolve(u, dynamic, sc.cwd, false)
}

// nameBuiltins take variable names as arguments. Bash evaluates an array
// subscript in such a name as arithmetic, which can run commands, so their
// arguments must be static and free of subscripts.
var nameBuiltins = map[string]bool{
	"read": true, "unset": true, "mapfile": true, "readarray": true, "wait": true, "getopts": true,
	"export": true, "declare": true, "typeset": true, "local": true, "readonly": true, "let": true,
}

// nameOptionBuiltins take a variable name only as the operand of an option
// (printf -v NAME, test -v NAME).
var nameOptionBuiltins = map[string]map[string]bool{
	"printf": {"-v": true},
	"test":   {"-v": true, "-R": true},
	"[":      {"-v": true, "-R": true},
}

func checkNameArgs(argv []string, dyn []bool) error {
	i := 0
	for i < len(argv) && (argv[i] == "builtin" || argv[i] == "command") {
		i++
	}
	if i >= len(argv) {
		return nil
	}
	name := argv[i]
	if nameBuiltins[name] {
		for j := i + 1; j < len(argv); j++ {
			if j < len(dyn) && dyn[j] {
				return unsupported("dynamic argument of %s", name)
			}
			if strings.Contains(argv[j], "[") && strings.Contains(argv[j], "]") {
				return unsupported("array subscript in an argument of %s", name)
			}
		}
		return nil
	}
	if opts := nameOptionBuiltins[name]; opts != nil {
		for j := i + 1; j < len(argv); j++ {
			for opt := range opts {
				if strings.HasPrefix(argv[j], opt) && len(argv[j]) > len(opt) {
					if j < len(dyn) && dyn[j] || !isName(argv[j][len(opt):]) {
						return unsupported("variable name operand of %s %s", name, opt)
					}
				}
			}
			if !opts[argv[j]] {
				continue
			}
			if j+1 >= len(argv) {
				return nil
			}
			if j+1 < len(dyn) && dyn[j+1] || !isName(argv[j+1]) {
				return unsupported("variable name operand of %s %s", name, argv[j])
			}
		}
	}
	return nil
}

func isName(s string) bool {
	if s == "" {
		return false
	}
	for k, r := range s {
		ok := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || k > 0 && r >= '0' && r <= '9'
		if !ok {
			return false
		}
	}
	return true
}

func (w *walker) emit(u Unit) {
	w.units = append(w.units, u)
}

func (w *walker) redirect(r *syntax.Redirect, sc scope) (Redir, error) {
	op := r.Op.String()
	if r.N != nil {
		if strings.Trim(r.N.Value, "0123456789") != "" {
			return Redir{}, unsupported("redirection to a named file descriptor")
		}
		op = r.N.Value + op
	}
	switch r.Op {
	case syntax.Hdoc, syntax.DashHdoc:
		body, dyn, err := w.heredoc(r, sc)
		if err != nil {
			return Redir{}, err
		}
		return Redir{Op: op, Target: body, Dynamic: dyn}, nil
	case syntax.RdrOut, syntax.AppOut, syntax.RdrIn, syntax.RdrInOut, syntax.DplIn, syntax.DplOut,
		syntax.RdrClob, syntax.WordHdoc, syntax.RdrAll, syntax.AppAll:
	default:
		return Redir{}, unsupported("redirection %s", op)
	}
	val, dyn, err := w.optWord(r.Word, sc)
	if err != nil {
		return Redir{}, err
	}
	return Redir{Op: op, Target: val, Dynamic: dyn}, nil
}

// heredoc returns the body of a here-document. With a quoted delimiter the
// body is literal; otherwise expansions inside it are walked like the parts
// of a double-quoted string.
func (w *walker) heredoc(r *syntax.Redirect, sc scope) (string, bool, error) {
	if r.Hdoc == nil {
		return "", false, nil
	}
	dash := r.Op == syntax.DashHdoc
	if r.Word != nil && !staticUnquoted(r.Word) {
		return trimHeredoc(litParts(w.src, r.Hdoc), dash), false, nil
	}
	dyn := false
	for _, part := range r.Hdoc.Parts {
		if _, ok := part.(*syntax.Lit); ok {
			continue
		}
		d, err := w.quotedPart(part, sc)
		if err != nil {
			return "", false, err
		}
		dyn = dyn || d
	}
	if !dyn {
		return trimHeredoc(heredocUnescape(litParts(w.src, r.Hdoc)), dash), false, nil
	}
	body := spelling(w.src, r.Hdoc)
	if delim := litParts(w.src, r.Word); strings.HasSuffix(body, delim) {
		body = strings.TrimSuffix(body, delim)
	}
	return trimHeredoc(body, dash), true, nil
}

// trimHeredoc drops the indentation before the closing delimiter and, for
// <<-, the leading tabs bash removes from every line.
func trimHeredoc(body string, dash bool) string {
	if i := strings.LastIndexByte(body, '\n'); i >= 0 && strings.Trim(body[i+1:], "\t") == "" {
		body = body[:i+1]
	}
	if !dash {
		return body
	}
	lines := strings.SplitAfter(body, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimLeft(l, "\t")
	}
	return strings.Join(lines, "")
}
