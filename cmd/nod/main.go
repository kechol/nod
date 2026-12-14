// Command nod is a Claude Code PermissionRequest hook that allows asks only
// within the range a human has already judged.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

// version is overridden at link time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type command struct {
	name    string
	usage   string // the arguments after "nod <name>" on the usage line
	summary string
	run     func(args []string, stdin io.Reader, stdout, stderr io.Writer) int
}

func commands() []command {
	return []command{
		{"hook", "[--agent AGENT]", "Handle one hook event of the agent from stdin", runHook},
		{"card", "edit [--agent AGENT] '<key>'", "Edit the card of a key: nod card edit <key>", runCard},
		{"explain", "[--agent AGENT] [--cwd DIR] [--judge] '<command>'", "Show how a command is split into units, keys and hard rules", runExplain},
		{"gc", "[--agent AGENT]", "Remove event files older than retention_days", runGC},
		{"init", "[--agent AGENT]", "Create the data directory and config.yaml, and print the hooks snippet", runInit},
		{"log", "[--agent AGENT] [--key KEY] [--decision DECISION] [-n N]", "List recent requests with their outcomes", runLog},
		{"review", "[--agent AGENT] [--no-learn]", "Flag wrong automatic allows, learn, then approve, edit, keep or reject card proposals", runReview},
		{"stats", "[--agent AGENT] [--since WINDOW]", "Count requests by key, reason and permission mode", runStats},
		{"version", "", "Print the version", runVersion},
	}
}

func lookupCommand(name string) (command, bool) {
	for _, c := range commands() {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		if args[0] == "help" && len(args) > 1 {
			return runHelp(args[1:], stdin, stdout, stderr)
		}
		usage(stdout)
		return 0
	case "-v", "-version", "--version":
		return runVersion(args[1:], stdin, stdout, stderr)
	}
	if c, ok := lookupCommand(args[0]); ok {
		return c.run(args[1:], stdin, stdout, stderr)
	}
	return unknownCommand(stderr, args[0])
}

// runHelp answers nod help <command> as <command> --help would. nod hook
// answers no --help itself, since its stdout is for the agent (R-054), so its
// help is printed here.
func runHelp(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: nod help <command>")
		return 2
	}
	c, ok := lookupCommand(args[0])
	if !ok {
		return unknownCommand(stderr, args[0])
	}
	if c.name == "hook" {
		fs, _ := newHookFlagSet()
		printHelp(stdout, c.name, fs)
		return 0
	}
	return c.run([]string{"--help"}, stdin, stdout, stderr)
}

func unknownCommand(stderr io.Writer, name string) int {
	fmt.Fprintf(stderr, "nod: unknown command %q\n\n", name)
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: nod <command> [arguments]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-12s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, `Run "nod help <command>" for the options of a command.`)
}

func runVersion(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("version")
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	if fs.NArg() != 0 {
		return usageError(stderr, "version", "")
	}
	fmt.Fprintf(stdout, "nod %s\n", resolveVersion())
	return 0
}

func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}
