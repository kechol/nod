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
	summary string
	run     func(args []string, stdin io.Reader, stdout, stderr io.Writer) int
}

func commands() []command {
	return []command{
		{"hook", "Handle one Claude Code hook event from stdin", runHook},
		{"card", "Edit the card of a key: nod card edit <key>", runCard},
		{"explain", "Show how a command is split into units, keys and hard rules", runExplain},
		{"flag", "Report that an automatic allow was wrong: nod flag <request_id>", runFlag},
		{"gc", "Remove event files older than retention_days", runGC},
		{"init", "Create the data directory and config.yaml, and print the settings snippet", runInit},
		{"learn", "Turn new outcomes and flags into card proposals", runLearn},
		{"log", "List recent requests with their outcomes", runLog},
		{"review", "Approve, edit, keep or reject card proposals", runReview},
		{"stats", "Count requests by key, reason and permission mode", runStats},
		{"version", "Print the version", runVersion},
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		usage(stdout)
		return 0
	}
	for _, c := range commands() {
		if c.name == args[0] {
			return c.run(args[1:], stdin, stdout, stderr)
		}
	}
	fmt.Fprintf(stderr, "nod: unknown command %q\n\n", args[0])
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
}

func runVersion(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "Usage: nod version")
		return 2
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
