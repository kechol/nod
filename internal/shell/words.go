package shell

import (
	"bytes"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// optWord is word for an optional word: a nil word is the empty literal.
func (w *walker) optWord(word *syntax.Word, sc scope) (string, bool, error) {
	if word == nil {
		return "", false, nil
	}
	return w.word(word, sc)
}

// word returns the literal value of word with quotes removed, or its original
// spelling when it contains an expansion, a glob, a brace expansion or a tilde
// prefix other than ~ and ~/ (dynamic). Command and process substitutions
// inside it become units.
func (w *walker) word(word *syntax.Word, sc scope) (string, bool, error) {
	var lit strings.Builder
	dyn := tildeDynamic(word) || hasPattern(wordShape(word))
	for _, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			v, _ := unescapeUnquoted(p.Value)
			lit.WriteString(v)
		case *syntax.SglQuoted:
			if p.Dollar {
				dyn = true
				continue
			}
			lit.WriteString(p.Value)
		case *syntax.DblQuoted:
			if p.Dollar {
				dyn = true
			}
			for _, qp := range p.Parts {
				if l, ok := qp.(*syntax.Lit); ok {
					lit.WriteString(unescapeDouble(l.Value))
					continue
				}
				if _, err := w.quotedPart(qp, sc); err != nil {
					return "", false, err
				}
				dyn = true
			}
		case *syntax.ExtGlob:
			// In zsh, which runs Claude Code's commands on macOS, *(...)
			// is a glob qualifier and *(e:cmd:) or *(+cmd) runs cmd.
			return "", false, unsupported("extended glob %s%s", p.Op, p.Pattern.Value)
		default:
			if _, err := w.quotedPart(part, sc); err != nil {
				return "", false, err
			}
			dyn = true
		}
	}
	if dyn {
		return spelling(w.src, word), true, nil
	}
	return lit.String(), false, nil
}

// wordShape renders word for pattern detection: unquoted, unescaped
// characters as they are, and every quoted part or escaped character as "_",
// so that a brace or bracket pattern spanning quoted parts is still seen.
func wordShape(word *syntax.Word) string {
	var b strings.Builder
	for _, part := range word.Parts {
		if l, ok := part.(*syntax.Lit); ok {
			_, shape := unescapeUnquoted(l.Value)
			b.WriteString(shape)
			continue
		}
		b.WriteByte('_')
	}
	return b.String()
}

// hasPattern reports whether shape holds a glob or a brace expansion. A ^
// that starts the word or a path component is a negated glob in zsh with
// extendedglob, an option shell snapshots often set: ^keep matches every
// file but keep.
func hasPattern(shape string) bool {
	if strings.ContainsAny(shape, "*?") || strings.HasPrefix(shape, "^") || strings.Contains(shape, "/^") {
		return true
	}
	if i := strings.IndexByte(shape, '['); i >= 0 && strings.IndexByte(shape[i+1:], ']') >= 0 {
		return true
	}
	for i := 0; i < len(shape); i++ {
		if shape[i] != '{' {
			continue
		}
		end := strings.IndexByte(shape[i+1:], '}')
		if end < 0 {
			break
		}
		body := shape[i+1 : i+1+end]
		if strings.Contains(body, ",") || strings.Contains(body, "..") {
			return true
		}
	}
	return false
}

// tildeDynamic reports whether word holds an unquoted tilde prefix whose
// expansion nod cannot know (~user, ~+, ~-), at its start or after an = or :
// as bash expands in assignments. A plain ~ or ~/ stays literal and hard rules
// resolve it to the home directory.
func tildeDynamic(word *syntax.Word) bool {
	if len(word.Parts) == 0 {
		return false
	}
	l, ok := word.Parts[0].(*syntax.Lit)
	if !ok {
		return false
	}
	v := l.Value
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' {
			i++
			continue
		}
		if v[i] != '~' || i > 0 && v[i-1] != '=' && v[i-1] != ':' {
			continue
		}
		rest := v[i+1:]
		if end := strings.IndexAny(rest, "/:"); end >= 0 {
			rest = rest[:end]
		} else if len(word.Parts) > 1 {
			return true
		}
		if rest != "" {
			return true
		}
	}
	return false
}

// quotedPart walks an expansion that may appear inside double quotes or a
// here-document. It reports whether the part is dynamic (always true for
// expansions).
func (w *walker) quotedPart(part syntax.WordPart, sc scope) (bool, error) {
	switch p := part.(type) {
	case *syntax.Lit:
		return false, nil
	case *syntax.ParamExp:
		return true, w.paramExp(p, sc)
	case *syntax.CmdSubst:
		if p.TempFile || p.ReplyVar {
			return false, unsupported("mksh command substitution")
		}
		return true, w.substitution(p.Stmts, sc)
	case *syntax.ProcSubst:
		return true, w.substitution(p.Stmts, sc)
	case *syntax.ArithmExp:
		return true, w.arith(p.X, sc)
	default:
		return false, unsupported("word part %T", part)
	}
}

// substitution walks the statements of a command or process substitution as
// their own units. They inherit the directory but not pipes or redirections.
func (w *walker) substitution(stmts []*syntax.Stmt, sc scope) error {
	_, err := w.stmts(stmts, scope{cwd: sc.cwd, via: sc.via})
	return err
}

func (w *walker) paramExp(p *syntax.ParamExp, sc scope) error {
	if p.NestedParam != nil || p.Flags != nil || len(p.Modifiers) > 0 {
		return unsupported("zsh parameter expansion")
	}
	// Indirect expansion and the @ operators (such as @P) evaluate the value
	// of a variable as code.
	if p.Excl || p.Names != 0 {
		return unsupported("indirect parameter expansion")
	}
	if p.Exp != nil && p.Exp.Op == syntax.OtherParamOps {
		return unsupported("parameter transformation operator")
	}
	if p.Index != nil {
		if err := w.arith(p.Index, sc); err != nil {
			return err
		}
	}
	if p.Slice != nil {
		if err := w.arith(p.Slice.Offset, sc); err != nil {
			return err
		}
		if err := w.arith(p.Slice.Length, sc); err != nil {
			return err
		}
	}
	if p.Repl != nil {
		if _, _, err := w.optWord(p.Repl.Orig, sc); err != nil {
			return err
		}
		if _, _, err := w.optWord(p.Repl.With, sc); err != nil {
			return err
		}
	}
	if p.Exp != nil {
		if _, _, err := w.optWord(p.Exp.Word, sc); err != nil {
			return err
		}
	}
	return nil
}

// arith walks an arithmetic expression. Bash evaluates the value of a variable
// used in arithmetic as an expression, which can run commands through an
// array subscript, so only numeric literals and operators are supported.
func (w *walker) arith(x syntax.ArithmExpr, sc scope) error {
	switch e := x.(type) {
	case nil:
		return nil
	case *syntax.BinaryArithm:
		if err := w.arith(e.X, sc); err != nil {
			return err
		}
		return w.arith(e.Y, sc)
	case *syntax.UnaryArithm:
		return w.arith(e.X, sc)
	case *syntax.ParenArithm:
		return w.arith(e.X, sc)
	case *syntax.Word:
		return w.arithWord(e.Parts, sc)
	default:
		return unsupported("arithmetic %T", x)
	}
}

func (w *walker) arithWord(parts []syntax.WordPart, sc scope) error {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if p.Value == "" || p.Value[0] < '0' || p.Value[0] > '9' {
				return unsupported("variable inside arithmetic")
			}
		case *syntax.ArithmExp:
			if err := w.arith(p.X, sc); err != nil {
				return err
			}
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return unsupported("command execution inside arithmetic")
		case *syntax.ParamExp:
			return unsupported("variable inside arithmetic")
		default:
			return unsupported("arithmetic word part %T", part)
		}
	}
	return nil
}

// staticWord reports whether word is literal text only, quoted or not,
// without expansions, globs or an unknown tilde prefix.
func staticWord(word *syntax.Word) bool {
	if tildeDynamic(word) || hasPattern(wordShape(word)) {
		return false
	}
	for _, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
		case *syntax.SglQuoted:
			if p.Dollar {
				return false
			}
		case *syntax.DblQuoted:
			if p.Dollar {
				return false
			}
			for _, qp := range p.Parts {
				if _, ok := qp.(*syntax.Lit); !ok {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

// staticUnquoted reports whether word is plain unquoted, unescaped text, which
// for a here-document delimiter means the body is subject to expansion.
func staticUnquoted(word *syntax.Word) bool {
	for _, part := range word.Parts {
		l, ok := part.(*syntax.Lit)
		if !ok || strings.Contains(l.Value, `\`) {
			return false
		}
	}
	return true
}

func litParts(src string, word *syntax.Word) string {
	var b strings.Builder
	for _, part := range word.Parts {
		l, ok := part.(*syntax.Lit)
		if !ok {
			return spelling(src, word)
		}
		b.WriteString(l.Value)
	}
	return b.String()
}

// spelling returns the source text of node, or prints it when its position
// does not map onto src.
func spelling(src string, node syntax.Node) string {
	start, end := node.Pos().Offset(), node.End().Offset()
	if node.Pos().IsValid() && start <= end && end <= uint(len(src)) {
		return src[start:end]
	}
	var buf bytes.Buffer
	if err := syntax.NewPrinter().Print(&buf, node); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// unescapeUnquoted removes backslash escapes from an unquoted literal. It
// also returns the literal's shape for pattern detection, with each escaped
// character replaced by "_".
func unescapeUnquoted(v string) (value, shape string) {
	if !strings.Contains(v, `\`) {
		return v, v
	}
	var b, sh strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c == '\\' && i+1 < len(v) {
			i++
			if v[i] != '\n' {
				b.WriteByte(v[i])
				sh.WriteByte('_')
			}
			continue
		}
		b.WriteByte(c)
		sh.WriteByte(c)
	}
	return b.String(), sh.String()
}

// unescapeDouble removes the escapes that are special inside double quotes.
func unescapeDouble(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+1 < len(v) {
			switch v[i+1] {
			case '$', '`', '"', '\\':
				b.WriteByte(v[i+1])
				i++
				continue
			case '\n':
				i++
				continue
			}
		}
		b.WriteByte(v[i])
	}
	return b.String()
}

// heredocUnescape removes the escapes that are special in an unquoted
// here-document body.
func heredocUnescape(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+1 < len(v) {
			switch v[i+1] {
			case '$', '`', '\\':
				b.WriteByte(v[i+1])
				i++
				continue
			case '\n':
				i++
				continue
			}
		}
		b.WriteByte(v[i])
	}
	return b.String()
}
