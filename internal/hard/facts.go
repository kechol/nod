package hard

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// Zones (D-082).
const (
	ZoneScratch   = "scratch"
	ZoneProject   = "project"
	ZoneHome      = "home"
	ZoneSensitive = "sensitive"
	ZoneSystem    = "system"
	ZoneUnknown   = "unknown"
)

// startupFiles are the shell startup files in the home directory.
var startupFiles = []string{".bashrc", ".bash_profile", ".bash_login", ".profile", ".zshrc", ".zshenv", ".zprofile", ".zlogin", ".config/fish"}

// Facts returns the facts about the units of one Bash call (D-080, D-083),
// in unit order: the zone of every path, a program given by a path, and a
// path an earlier unit wrote.
func Facts(units []shell.Unit, e Env) []store.Fact {
	e.prepare()
	var out []store.Fact
	var written []write
	for i, u := range units {
		add := func(kind, value, detail string) {
			out = append(out, store.Fact{Unit: i, Kind: kind, Value: value, Detail: detail})
		}
		if found, other := e.otherProgram(u); other {
			add(store.FactProgram, u.Argv[0], found)
		}
		seen := map[string]bool{}
		for _, w := range pathWords(u) {
			if seen[w.text] {
				continue
			}
			seen[w.text] = true
			zone := ZoneUnknown
			loc, ok := "", false
			if !w.dynamic {
				loc, ok = e.real(w.text, u.EffCwd, true)
			}
			if ok {
				zone = e.zone(w.text, u.EffCwd, loc)
			}
			add(store.FactZone, w.text, zone)
			if j, ok := e.writtenBy(written, w.text, u.EffCwd); ok && !w.dynamic {
				add(store.FactWrittenEarlier, w.text, strconv.Itoa(j))
			}
		}
		for _, p := range writes(u) {
			for _, s := range e.spellings(p, u.EffCwd) {
				written = append(written, write{s, i})
			}
		}
		e.noteLinks(u)
		if mayCreateLinks(u) {
			e.linkedAll = true
		}
	}
	return out
}

// mayCreateLinks reports a unit that can create symbolic links anywhere under
// its destination, so the zones of later paths are no longer known. Unlike
// ln, mv and cp, these do not affect the hard rules (D-082).
func mayCreateLinks(u shell.Unit) bool {
	switch name(u) {
	case "tar", "bsdtar", "gtar", "unzip", "cpio", "pax", "7z", "7za", "ditto", "rsync":
		return true
	case "git":
		f := strings.Fields(u.Key)
		if len(f) < 2 {
			return true
		}
		switch f[1] {
		case "clone", "checkout", "switch", "restore", "reset", "pull", "merge", "rebase", "stash", "worktree", "am", "apply", "cherry-pick", "revert", "submodule":
			return true
		}
	}
	return false
}

type write struct {
	path string
	unit int
}

// spellings returns the path p as written and with its links followed,
// lowercased, so a later path matches either without case.
func (e Env) spellings(p, cwd string) []string {
	abs, ok := e.resolve(p, cwd)
	if !ok {
		return nil
	}
	return []string{strings.ToLower(abs), strings.ToLower(e.located(p, cwd, true))}
}

// writtenBy returns the earliest unit in written that writes p or a
// directory above it.
func (e Env) writtenBy(written []write, p, cwd string) (int, bool) {
	for _, s := range e.spellings(p, cwd) {
		for _, w := range written {
			if within(s, w.path) {
				return w.unit, true
			}
		}
	}
	return 0, false
}

type pathWord struct {
	text    string
	dynamic bool
}

// pathWords returns the words of u that name a path: arguments, option
// values after = and redirection targets that contain a slash or start with
// ~ or ., except URLs and host:path remotes.
func pathWords(u shell.Unit) []pathWord {
	var out []pathWord
	addWord := func(s string, dynamic bool) {
		if !pathLike(s) {
			return
		}
		out = append(out, pathWord{s, dynamic})
	}
	for i, a := range u.Argv {
		if i == 0 && !strings.Contains(a, "/") {
			continue
		}
		dyn := u.Dynamic && isDynamicSpelling(a)
		if strings.HasPrefix(a, "-") {
			if _, v, ok := strings.Cut(a, "="); ok {
				addWord(v, dyn)
			} else if len(a) > 2 && a[1] != '-' {
				// A value attached to a short option, as in -o/tmp/out.
				addWord(a[2:], dyn)
			}
			continue
		}
		addWord(a, dyn)
	}
	for _, r := range u.Redirects {
		if isHeredoc(r.Op) || strings.HasSuffix(r.Op, "&") && !r.Dynamic && (r.Target == "-" || isDigits(r.Target)) {
			continue
		}
		addWord(r.Target, r.Dynamic)
	}
	return out
}

func pathLike(s string) bool {
	if s == "" || strings.Contains(s, "://") {
		return false
	}
	if host, _, ok := strings.Cut(s, ":"); ok && !strings.Contains(host, "/") && !strings.HasPrefix(host, "~") && !strings.HasPrefix(host, ".") {
		return false
	}
	return strings.Contains(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, ".")
}

// writerOptions are, per program, the options that name where it writes.
var writerOptions = map[string][]string{
	"cp": {"-t", "--target-directory"}, "mv": {"-t", "--target-directory"}, "install": {"-t", "--target-directory"},
	"curl": {"-o", "--output"}, "wget": {"-O", "--output-document", "-P", "--directory-prefix"},
	"tar": {"-C", "--directory"}, "bsdtar": {"-C", "--directory"}, "gtar": {"-C", "--directory"}, "unzip": {"-d"},
}

// writes returns the paths u writes: its write redirections, the
// destinations of tee, cp, mv, install, curl, wget and dd, and the
// directory an archive is extracted into.
func writes(u shell.Unit) []string {
	var out []string
	for _, r := range u.Redirects {
		if isWrite(r) && !r.Dynamic && !deviceExceptions[r.Target] {
			out = append(out, r.Target)
		}
	}
	n := name(u)
	opts := writerOptions[n]
	var operands, dests []string
	args := u.Argv[min(1, len(u.Argv)):]
	for i := 0; i < len(args); i++ {
		a := args[i]
		matched := false
		for _, o := range opts {
			switch {
			case a == o && i+1 < len(args):
				dests = append(dests, args[i+1])
				i++
				matched = true
			case strings.HasPrefix(a, o+"=") || len(o) == 2 && len(a) > 2 && strings.HasPrefix(a, o) && !strings.HasPrefix(a, "--"):
				dests = append(dests, strings.TrimPrefix(strings.TrimPrefix(a, o), "="))
				matched = true
			}
			if matched {
				break
			}
		}
		switch {
		case matched:
		case n == "dd" && strings.HasPrefix(a, "of="):
			dests = append(dests, strings.TrimPrefix(a, "of="))
		case !strings.HasPrefix(a, "-"):
			operands = append(operands, a)
		}
	}
	out = append(out, dests...)
	switch n {
	case "tee":
		out = append(out, operands...)
	case "cp", "mv", "install":
		if len(dests) == 0 && len(operands) > 1 {
			out = append(out, operands[len(operands)-1])
		}
	case "tar", "bsdtar", "gtar", "unzip":
		if len(dests) == 0 {
			out = append(out, ".")
		}
	}
	return out
}

// zone classifies the path p, given in cwd, whose links followed lead to loc.
func (e Env) zone(p, cwd, loc string) string {
	if e.sensitive(p, cwd) || e.sensitive(loc, "") || e.sensitiveLoc(loc) {
		return ZoneSensitive
	}
	switch {
	case e.inScratch(loc):
		return ZoneScratch
	case e.root != "" && e.root != "/" && !(e.home != "" && within(e.home, e.root)) && within(loc, e.root):
		// A root at or above the home directory, such as a session started
		// in ~ outside a repository, is no project for zones.
		return ZoneProject
	case e.home != "" && within(loc, e.home):
		return ZoneHome
	case e.home != "" && filepath.Dir(e.home) != "/" && within(strings.ToLower(loc), strings.ToLower(filepath.Dir(e.home))):
		// Another user's home directory, unless the project is there.
		return ZoneSensitive
	}
	return ZoneSystem
}

// sensitiveLoc reports a .git directory or a shell startup file, which D-082
// adds to the sensitive-path locations.
func (e Env) sensitiveLoc(loc string) bool {
	lower := strings.ToLower(loc)
	for _, c := range strings.Split(lower, "/") {
		if c == ".git" {
			return true
		}
	}
	if e.home == "" {
		return false
	}
	home := strings.ToLower(e.home)
	for _, f := range startupFiles {
		if within(lower, filepath.Join(home, f)) {
			return true
		}
	}
	return false
}

// otherProgram reports a unit whose program is given by a path that is not
// the one PATH finds under the same name, with what PATH finds, or "".
func (e Env) otherProgram(u shell.Unit) (string, bool) {
	if len(u.Argv) == 0 || !strings.Contains(u.Argv[0], "/") {
		return "", false
	}
	found := e.lookPath(filepath.Base(u.Argv[0]))
	if found == "" || u.Dynamic && isDynamicSpelling(u.Argv[0]) {
		return found, true
	}
	loc, ok := e.real(u.Argv[0], u.EffCwd, true)
	return found, !ok || loc != realPath(found)
}

// lookPath returns the executable that e.Path finds for name, or "".
func (e Env) lookPath(name string) string {
	for _, dir := range filepath.SplitList(e.Path) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}
