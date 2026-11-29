package shell

import (
	"path/filepath"
	"strings"
)

// KeySpec says how many subcommand words join the command name in a key.
type KeySpec struct {
	// Depth is the number of subcommand words after the command name.
	Depth int `yaml:"depth"`
	// ValueFlags are flags whose value is the next word; that word is never
	// taken as a subcommand.
	ValueFlags []string `yaml:"value_flags"`
	// SubDepth replaces Depth when the first subcommand word is a key.
	SubDepth map[string]int `yaml:"-"`
	// NumericFlags take an optional value that is skipped only when it is a
	// number (make -j 4).
	NumericFlags []string `yaml:"-"`
	// SkipAssignments skips NAME=value words (make VAR=1 target).
	SkipAssignments bool `yaml:"-"`
}

// KeyTable maps a command's base name to its KeySpec. Commands not in the table
// are keyed by their name alone.
type KeyTable map[string]KeySpec

// BuiltinKeys returns the built-in subcommand table (spec §5.1).
func BuiltinKeys() KeyTable {
	depth1 := func(flags ...string) KeySpec { return KeySpec{Depth: 1, ValueFlags: flags} }
	return KeyTable{
		"git": {
			Depth:      1,
			ValueFlags: []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--config-env"},
			SubDepth:   map[string]int{"remote": 2, "stash": 2, "submodule": 2, "worktree": 2, "config": 2, "bisect": 2},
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
			SubDepth: map[string]int{"compose": 2, "image": 2, "container": 2, "volume": 2, "network": 2, "system": 2},
		},
		"kubectl": {
			Depth:      1,
			ValueFlags: []string{"-n", "--namespace", "--context", "--cluster", "--kubeconfig", "--user", "-s", "--server", "--as", "--token"},
			SubDepth:   map[string]int{"rollout": 2, "config": 2},
		},
		"gcloud": {
			Depth: 3,
			ValueFlags: []string{"--project", "--account", "--configuration", "--region", "--zone", "--format",
				"--verbosity", "--impersonate-service-account", "--billing-project", "--flags-file"},
		},
		"aws": {
			Depth:      2,
			ValueFlags: []string{"--profile", "--region", "--output", "--endpoint-url", "--ca-bundle", "--cli-read-timeout", "--cli-connect-timeout"},
		},
		"terraform": depth1("-chdir"),
		"npm":       depth1("--prefix", "-C", "-w", "--workspace"),
		"pnpm":      depth1("-C", "--dir", "-F", "--filter"),
		"yarn":      depth1("--cwd"),
		"bun":       depth1("--cwd"),
		"go":        depth1("-C"),
		"cargo":     depth1("-C", "--config", "-Z"),
		"make": {
			Depth:           1,
			ValueFlags:      []string{"-C", "--directory", "-f", "--file", "--makefile", "-I", "--include-dir", "-o", "--old-file", "-W", "--what-if"},
			NumericFlags:    []string{"-j", "--jobs", "-l", "--load-average"},
			SkipAssignments: true,
		},
		"mise": depth1("-C", "--cd", "-E", "--env"),
		"brew": depth1(),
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
// dynamic word; a dynamic word never becomes part of a key.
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
			if spec.takesValue(a) {
				i++
			} else if spec.takesNumber(a) && i+1 < len(argv) && isNumber(argv[i+1]) {
				i++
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

func (s KeySpec) takesValue(flag string) bool {
	for _, f := range s.ValueFlags {
		if flag == f {
			return true
		}
	}
	return false
}

func (s KeySpec) takesNumber(flag string) bool {
	for _, f := range s.NumericFlags {
		if flag == f {
			return true
		}
	}
	return false
}

func isNumber(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
