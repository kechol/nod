package shell

import (
	"path/filepath"
	"strings"
)

// KeySpec says how many subcommand words join the command name in a key.
type KeySpec struct {
	// Depth is the number of subcommand words after the command name.
	Depth int `yaml:"depth"`
	// ValueFlags are options whose value is the next word; that word is never
	// taken as a subcommand.
	ValueFlags []string `yaml:"value_flags"`
	// BoolFlags are options that take no value. An option in neither list ends the
	// key (see Key).
	BoolFlags []string `yaml:"bool_flags"`
	// SubDepth replaces Depth when the first subcommand word is a key.
	SubDepth map[string]int `yaml:"-"`
	// NumericOptions take an optional value that is skipped only when it is a
	// number (make -j 4).
	NumericOptions []string `yaml:"-"`
	// SkipAssignments skips NAME=value words (make VAR=1 target).
	SkipAssignments bool `yaml:"-"`
}

// KeyTable maps a command's base name to its KeySpec. Commands not in the table
// are keyed by their name alone.
type KeyTable map[string]KeySpec

// BuiltinKeys returns the built-in subcommand table (spec §5.1).
func BuiltinKeys() KeyTable {
	depth1 := func(value, boolean []string) KeySpec { return KeySpec{Depth: 1, ValueFlags: value, BoolFlags: boolean} }
	return KeyTable{
		"git": {
			Depth: 1,
			ValueFlags: []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env",
				"-f", "--file", "--blob", "--type", "--default"},
			BoolFlags: []string{"-p", "--paginate", "-P", "--no-pager", "--bare", "--no-replace-objects", "--literal-pathspecs",
				"--glob-pathspecs", "--noglob-pathspecs", "--icase-pathspecs", "--no-optional-locks", "--no-advice",
				"-q", "--quiet", "-v", "--verbose", "--global", "--local", "--system", "--worktree", "--get", "--get-all",
				"--get-regexp", "--unset", "--unset-all", "--add", "--replace-all", "-l", "--list", "--show-origin", "--name-only"},
			SubDepth: map[string]int{"remote": 2, "stash": 2, "submodule": 2, "worktree": 2, "config": 2, "bisect": 2},
		},
		"gh": {
			Depth:      2,
			ValueFlags: []string{"-R", "--repo", "--hostname"},
			SubDepth:   map[string]int{"api": 1},
		},
		"docker": {
			Depth: 1,
			ValueFlags: []string{"-H", "--host", "-c", "--context", "--config", "-l", "--log-level",
				"-f", "--file", "-p", "--project-name", "--project-directory", "--env-file", "--profile"},
			BoolFlags: []string{"-D", "--debug", "--tls", "--tlsverify", "--dry-run", "--compatibility", "--all-resources"},
			SubDepth:  map[string]int{"compose": 2, "image": 2, "container": 2, "volume": 2, "network": 2, "system": 2},
		},
		"kubectl": {
			Depth:      1,
			ValueFlags: []string{"-n", "--namespace", "--context", "--cluster", "--kubeconfig", "--user", "-s", "--server", "--as", "--token"},
			BoolFlags:  []string{"-A", "--all-namespaces", "--insecure-skip-tls-verify", "--match-server-version"},
			SubDepth:   map[string]int{"rollout": 2, "config": 2},
		},
		"gcloud": {
			Depth: 3,
			ValueFlags: []string{"--project", "--account", "--configuration", "--region", "--zone", "--format",
				"--verbosity", "--impersonate-service-account", "--billing-project", "--flags-file"},
			BoolFlags: []string{"-q", "--quiet", "--log-http", "--user-output-enabled", "--no-user-output-enabled"},
		},
		"aws": {
			Depth:      2,
			ValueFlags: []string{"--profile", "--region", "--output", "--endpoint-url", "--ca-bundle", "--cli-read-timeout", "--cli-connect-timeout"},
			BoolFlags:  []string{"--debug", "--no-verify-ssl", "--no-paginate", "--no-cli-pager", "--no-sign-request"},
		},
		"terraform": depth1([]string{"-chdir"}, nil),
		"npm":       depth1([]string{"--prefix", "-C", "-w", "--workspace"}, []string{"-g", "--global", "-s", "--silent", "-q", "--quiet", "-y", "--yes"}),
		"pnpm":      depth1([]string{"-C", "--dir", "-F", "--filter"}, []string{"-r", "--recursive", "-w", "--workspace-root", "-s", "--silent"}),
		"yarn":      depth1([]string{"--cwd"}, []string{"-s", "--silent"}),
		"bun":       depth1([]string{"--cwd"}, []string{"--silent"}),
		"go":        depth1([]string{"-C"}, nil),
		"cargo":     depth1([]string{"-C", "--config", "-Z"}, []string{"-q", "--quiet", "-v", "--verbose", "--frozen", "--locked", "--offline"}),
		"make": {
			Depth:           1,
			ValueFlags:      []string{"-C", "--directory", "-f", "--file", "--makefile", "-I", "--include-dir", "-o", "--old-file", "-W", "--what-if"},
			BoolFlags:       []string{"-s", "--silent", "-k", "--keep-going", "-B", "--always-make", "-n", "--dry-run", "-i", "-e", "-q", "-r", "-R", "-w", "--no-print-directory"},
			NumericOptions:  []string{"-j", "--jobs", "-l", "--load-average"},
			SkipAssignments: true,
		},
		"mise": depth1([]string{"-C", "--cd", "-E", "--env"}, []string{"-q", "--quiet", "-v", "--verbose", "-y", "--yes"}),
		"brew": depth1(nil, []string{"-v", "--verbose", "-d", "--debug", "-q", "--quiet"}),
	}
}

// With returns a copy of t where each entry of overrides replaces the entry
// of the same command entirely.
func (t KeyTable) With(overrides map[string]KeySpec) KeyTable {
	out := make(KeyTable, len(t)+len(overrides))
	for k, v := range t {
		out[k] = v
	}
	for k, v := range overrides {
		out[k] = v
	}
	return out
}

// Key returns the key for argv. dynamic[i] reports whether argv[i] came from a
// dynamic word; a dynamic word never becomes part of a key. An option before
// the last subcommand word that is in neither option list might take the next
// word as its value, so the key ends with that option itself (`npm
// --userconfig`): no card for an ordinary key can then be selected by an
// unknown option.
func (t KeyTable) Key(argv []string, dynamic []bool) string {
	if len(argv) == 0 {
		return ""
	}
	name := filepath.Base(argv[0])
	spec, ok := t[name]
	if !ok || spec.Depth <= 0 {
		return name
	}
	words := []string{name}
	depth := spec.Depth
	for i := 1; i < len(argv) && len(words)-1 < depth; i++ {
		if i < len(dynamic) && dynamic[i] {
			break
		}
		a := argv[i]
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			switch {
			case spec.takesValue(a):
				i++
			case spec.takesNumber(a):
				if i+1 < len(argv) && isNumber(argv[i+1]) {
					i++
				}
			case spec.isBool(a), strings.HasPrefix(a, "--") && strings.Contains(a, "="), spec.attachedValue(a):
			default:
				return strings.Join(append(words, a), " ")
			}
			continue
		}
		if spec.SkipAssignments && strings.Contains(a, "=") {
			continue
		}
		words = append(words, a)
		if len(words) == 2 {
			if d, ok := spec.SubDepth[a]; ok {
				depth = d
			}
		}
	}
	return strings.Join(words, " ")
}

func (s KeySpec) takesValue(opt string) bool {
	for _, f := range s.ValueFlags {
		if opt == f {
			return true
		}
	}
	return false
}

func (s KeySpec) isBool(opt string) bool {
	switch opt {
	case "-h", "--help", "--version":
		return true
	}
	for _, f := range s.BoolFlags {
		if opt == f {
			return true
		}
	}
	return false
}

// attachedValue reports a value option written together with its value, as in
// -C../x, -j4 or -chdir=infra.
func (s KeySpec) attachedValue(opt string) bool {
	for _, f := range append(append([]string(nil), s.ValueFlags...), s.NumericOptions...) {
		if strings.HasPrefix(opt, f+"=") {
			return true
		}
		if !strings.HasPrefix(f, "--") && len(f) == 2 && len(opt) > 2 && strings.HasPrefix(opt, f) {
			return true
		}
	}
	return false
}

func (s KeySpec) takesNumber(opt string) bool {
	for _, f := range s.NumericOptions {
		if opt == f {
			return true
		}
	}
	return false
}

func isNumber(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
