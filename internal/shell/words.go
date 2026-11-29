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
// spelling when it contains an expansion or a glob (dynamic). Command and
// process substitutions inside it become units.
func (w *walker) word(word *syntax.Word, sc scope) (string, bool, error) {
	var lit strings.Builder
	dyn := false
	for _, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			v, glob := unescapeUnquoted(p.Value)
			lit.WriteString(v)
			dyn = dyn || glob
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
			dyn = true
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

// arith walks an arithmetic expression. Command or process substitution
// anywhere inside it is unsupported.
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
		case *syntax.Lit, *syntax.SglQuoted:
		case *syntax.DblQuoted:
			if err := w.arithWord(p.Parts, sc); err != nil {
				return err
			}
		case *syntax.ParamExp:
			if err := w.paramExp(p, sc); err != nil {
				return err
			}
		case *syntax.ArithmExp:
			if err := w.arith(p.X, sc); err != nil {
				return err
			}
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return unsupported("command execution inside arithmetic")
		default:
			return unsupported("arithmetic word part %T", part)
		}
	}
	return nil
}

// staticWord reports whether word is literal text only, quoted or not,
// without expansions or globs.
func staticWord(word *syntax.Word) bool {
	for _, part := range word.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if _, glob := unescapeUnquoted(p.Value); glob {
				return false
			}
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

// unescapeUnquoted removes backslash escapes from an unquoted literal and
// reports whether it holds an unescaped glob or brace expansion.
func unescapeUnquoted(v string) (string, bool) {
	if !strings.ContainsAny(v, `\*?[{`) {
		return v, false
	}
	var b strings.Builder
	glob := false
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c == '\\' && i+1 < len(v) {
			i++
			if v[i] != '\n' {
				b.WriteByte(v[i])
			}
			continue
		}
		switch c {
		case '*', '?':
			glob = true
		case '[':
			if strings.IndexByte(v[i+1:], ']') >= 0 {
				glob = true
			}
		case '{':
			if braceExpansion(v[i+1:]) {
				glob = true
			}
		}
		b.WriteByte(c)
	}
	return b.String(), glob
}

// braceExpansion reports whether the text after "{" forms {a,b} or {a..b}.
func braceExpansion(rest string) bool {
	end := strings.IndexByte(rest, '}')
	if end < 0 {
		return false
	}
	body := rest[:end]
	return strings.Contains(body, ",") || strings.Contains(body, "..")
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
