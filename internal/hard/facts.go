package hard

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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

// Provenances of a script (D-084).
const (
	ScriptTracked   = "tracked"
	ScriptChanged   = "changed"
	ScriptUntracked = "untracked"
	ScriptOutside   = "outside"
	ScriptUnknown   = "unknown"
)

// gitTimeout bounds all git calls of one Facts call.
const gitTimeout = time.Second

// startupFiles are the shell startup files in the home directory.
var startupFiles = []string{".bashrc", ".bash_profile", ".bash_login", ".profile", ".zshrc", ".zshenv", ".zprofile", ".zlogin", ".config/fish"}

// Facts returns the facts about the units of one Bash call (D-080, D-083),
// in unit order: the zone of every path, a program given by a path, and a
// path an earlier unit wrote.
func Facts(units []shell.Unit, e Env) []store.Fact {
	e.prepare()
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	var out []store.Fact
	var written []write
	for i, u := range units {
		add := func(kind, value, detail string) {
			out = append(out, store.Fact{Unit: i, Kind: kind, Value: value, Detail: detail})
		}
		if found, other := e.otherProgram(u); other {
			add(store.FactProgram, u.Argv[0], found)
		}
		if s, unsure, ok := scriptOf(u); ok {
			add(store.FactScript, s, e.provenance(ctx, s, u.EffCwd, unsure))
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
	f := strings.Fields(u.Key)
	switch name(u) {
	case "tar", "bsdtar", "gtar", "unzip", "cpio", "pax", "7z", "7za", "ditto", "rsync", "patch":
		return true
	case "git":
		// Any subcommand but those known to leave the work tree alone.
		return len(f) < 2 || !gitTreeSafe[f[1]]
	case "gh":
		return len(f) >= 3 && f[1] == "pr" && f[2] == "checkout" || len(f) >= 3 && f[1] == "repo" && f[2] == "clone"
	}
	return false
}

var gitTreeSafe = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "blame": true, "grep": true, "ls-files": true, "ls-tree": true,
	"rev-parse": true, "rev-list": true, "describe": true, "branch": true, "tag": true, "remote": true, "fetch": true,
	"push": true, "add": true, "commit": true, "shortlog": true, "reflog": true, "cat-file": true, "config": true,
	"version": true, "help": true, "count-objects": true, "for-each-ref": true, "show-ref": true, "name-rev": true,
	"merge-base": true, "whatchanged": true, "fsck": true, "notes": true,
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
				// A value attached to one short option (-o/tmp/out) or to
				// the last of a cluster (-sSo./out); both readings count.
				addWord(a[2:], dyn)
				if i := strings.IndexAny(a, "/.~"); i > 2 {
					addWord(a[i:], dyn)
				}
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

// valueShorts are, per program, the short options that take a value: in a
// cluster such as -fC, getopt gives the rest of the word to the first one. A
// letter that takes a value in only some versions of a program (GNU against
// BSD tar) is left out, so a writer option after it is still seen.
var valueShorts = map[string]string{
	"cp": "tS", "mv": "tS", "install": "tSmog",
	"curl": "oHduAexXbcKTwFrmEUYyz", "wget": "OPoaeiUtTwQlADIXRT",
	"tar": "CfTXb", "bsdtar": "CfTXb", "gtar": "CfTXbLNgVH", "unzip": "dx",
}

// writerOption reports whether the argument a gives one of opts, read as
// getopt does: a long option or an unambiguous prefix of one (--target or
// --target=dir), or a cluster of short options (-sSo out or -sSoout) that
// reaches the option before any other one in shorts that takes a value. The
// value is in a itself, or in the next argument when takesNext is set.
func writerOption(a string, opts []string, shorts string) (value string, takesNext, matched bool) {
	if strings.HasPrefix(a, "--") {
		opt, v, hasValue := strings.Cut(a, "=")
		if len(opt) < 4 {
			return "", false, false
		}
		for _, o := range opts {
			if strings.HasPrefix(o, "--") && strings.HasPrefix(o, opt) {
				return v, !hasValue, true
			}
		}
		return "", false, false
	}
	if len(a) < 2 || a[0] != '-' {
		return "", false, false
	}
	for j := 1; j < len(a); j++ {
		for _, o := range opts {
			if len(o) == 2 && o[0] == '-' && a[j] == o[1] {
				if rest := a[j+1:]; rest != "" {
					return rest, false, true
				}
				return "", true, true
			}
		}
		if strings.IndexByte(shorts, a[j]) >= 0 {
			return "", false, false
		}
	}
	return "", false, false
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
		value, takesNext, matched := writerOption(a, opts, valueShorts[n])
		if takesNext && i+1 < len(args) {
			value = args[i+1]
			i++
		}
		if matched && value != "" {
			dests = append(dests, value)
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
	case "tar", "bsdtar", "gtar":
		// Where a cluster such as -xLC means -C for one tar and not for
		// another, both readings count: the -C directory and the cwd.
		out = append(out, ".")
	case "unzip":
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
	case e.inProject(loc):
		return ZoneProject
	case e.home != "" && within(loc, e.home):
		return ZoneHome
	case e.home != "" && filepath.Dir(e.home) != "/" && within(strings.ToLower(loc), strings.ToLower(filepath.Dir(e.home))):
		// Another user's home directory, unless the project is there.
		return ZoneSensitive
	}
	return ZoneSystem
}

// inProject reports a resolved path inside the project root.
func (e Env) inProject(loc string) bool {
	return e.root != "" && within(loc, e.root)
}

// scriptOf returns the script u runs: a program given by a path, or the
// first operand of a shell or an interpreter given no inline code. unsure is
// set when an option before it may load other code, such as node -r or a
// shell's --rcfile, or is one nod does not know: the script is then not all
// that runs, and its provenance is unknown.
func scriptOf(u shell.Unit) (script string, unsure, ok bool) {
	if len(u.Argv) == 0 {
		return "", false, false
	}
	if strings.Contains(u.Argv[0], "/") {
		return u.Argv[0], u.Dynamic && isDynamicSpelling(u.Argv[0]), true
	}
	n := name(u)
	sh := shellNames[n]
	if !sh && !isInterpreter(n) {
		return "", false, false
	}
	args := u.Argv[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if i+1 < len(args) {
				return args[i+1], true, true
			}
			return "", false, false
		case a == "-" || a == "+":
			return "", false, false
		case !strings.HasPrefix(a, "-") && !(sh && strings.HasPrefix(a, "+")):
			return a, unsure || u.Dynamic && isDynamicSpelling(a), true
		case sh && !strings.HasPrefix(a, "--"):
			// A cluster such as -ex or +o: c gives inline code and s reads
			// the script from stdin; o takes the next word.
			letters := a[1:]
			if strings.ContainsAny(letters, "cs") {
				return "", false, false
			}
			if strings.Trim(letters, "xveuafnhkmpBCHPo") != "" {
				unsure = true
			}
			// Each o takes one following word, wherever it stands.
			i = min(i+strings.Count(letters, "o"), len(args))
		case sh:
			unsure = true
			if (a == "--rcfile" || a == "--init-file") && i+1 < len(args) {
				i++
			}
		default:
			if inlineCode(a) {
				return "", false, false
			}
			unsure = true
			switch a {
			case "-r", "--require", "--import", "--loader", "--experimental-loader", "-I", "-M", "-X", "-W":
				i++
			}
		}
	}
	return "", false, false
}

// inlineCode reports an interpreter option that gives the code to run on the
// command line or names a module instead of a script, attached or not.
func inlineCode(a string) bool {
	for _, p := range []string{"--eval", "--print", "--run"} {
		if a == p || strings.HasPrefix(a, p+"=") {
			return true
		}
	}
	if strings.HasPrefix(a, "--") {
		return false
	}
	return strings.ContainsAny(a[1:2], "cemEp")
}

// provenance tells where the script p, given in cwd, comes from by asking
// git in the project root (D-084). Only git ls-tree and git hash-object
// --no-filters run: neither starts a program the repository configures.
func (e Env) provenance(ctx context.Context, p, cwd string, unsure bool) string {
	if unsure {
		return ScriptUnknown
	}
	loc, ok := e.real(p, cwd, true)
	if !ok {
		return ScriptUnknown
	}
	if !e.inProject(loc) {
		return ScriptOutside
	}
	rel, err := filepath.Rel(e.root, loc)
	if err != nil {
		return ScriptUnknown
	}
	rel = "./" + filepath.ToSlash(rel)
	tree, err := git(ctx, e.root, "ls-tree", "HEAD", "--", rel)
	if err != nil {
		return ScriptUnknown
	}
	f := strings.Fields(tree)
	if len(f) == 0 {
		return ScriptUntracked
	}
	if len(f) < 3 || f[1] != "blob" {
		return ScriptUnknown
	}
	head := f[2]
	now, err := git(ctx, e.root, "hash-object", "--no-filters", "--", rel)
	if err != nil {
		return ScriptUnknown
	}
	if strings.TrimSpace(now) == head {
		return ScriptTracked
	}
	return ScriptChanged
}

// git runs the git on PATH in dir without the GIT_ variables of the
// environment, optional locks or a file system monitor, and with no way to
// reach a remote: a partial clone would otherwise fetch a missing object with
// the ssh command or helper the repository configures.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	safe := []string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "protocol.allow=never", "-c", "core.sshCommand=false", "-C", dir}
	cmd := exec.CommandContext(ctx, "git", append(safe, args...)...)
	// GIT_ALLOW_PROTOCOL outranks every protocol setting a repository can
	// make, so no transport, upload-pack or credential helper can start,
	// including on git older than GIT_NO_LAZY_FETCH (2.44).
	cmd.Env = []string{"GIT_ALLOW_PROTOCOL=none", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0"}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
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

// Unfamiliar gives the new_option and new_env facts of unit i (D-086): its
// options and prefix assignment names that none of earlier, the units of the
// same key the user allowed before, used. A short option cluster counts as
// seen when each of its letters was seen alone or in a cluster. With no
// earlier unit there is nothing to compare, so it gives none.
func Unfamiliar(i int, u shell.Unit, earlier []shell.Unit) []store.Fact {
	if len(earlier) == 0 {
		return nil
	}
	seenWords, seenLetters, seenEnv := map[string]bool{}, map[byte]bool{}, map[string]bool{}
	for _, e := range earlier {
		for _, o := range optionWords(e) {
			seenWords[o] = true
			for _, c := range shortLetters(o) {
				seenLetters[c] = true
			}
		}
		for _, n := range e.Env {
			seenEnv[n] = true
		}
	}
	var facts []store.Fact
	for _, o := range optionWords(u) {
		if seenWords[o] {
			continue
		}
		letters := shortLetters(o)
		known := len(letters) > 0
		for _, c := range letters {
			known = known && seenLetters[c]
		}
		if !known {
			facts = append(facts, store.Fact{Unit: i, Kind: store.FactNewOption, Value: o})
		}
	}
	for _, n := range u.Env {
		if !seenEnv[n] {
			facts = append(facts, store.Fact{Unit: i, Kind: store.FactNewEnv, Value: n})
		}
	}
	return facts
}

// optionWords returns the distinct options of u, each up to any =, before a
// -- that ends them. A negative number is not an option.
func optionWords(u shell.Unit) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range u.Argv[1:] {
		if a == "--" {
			break
		}
		if len(a) < 2 || a[0] != '-' || isDigits(a[1:]) {
			continue
		}
		o, _, _ := strings.Cut(a, "=")
		if !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	return out
}

// shortLetters returns the letters of a short option cluster such as -rf, up
// to the first character that is not a letter, or nil for a long option.
func shortLetters(o string) []byte {
	if strings.HasPrefix(o, "--") {
		return nil
	}
	var out []byte
	for i := 1; i < len(o); i++ {
		c := o[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			break
		}
		out = append(out, c)
	}
	return out
}
