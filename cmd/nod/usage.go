package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// newFlagSet returns the flag set of the command name. It prints nothing
// itself: parseArgs writes the help and errors in nod's format (R-094).
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// parseArgs parses args into fs. When the command must stop, it returns false
// and the exit status: 0 after printing the help to stdout for -h or --help,
// 2 after printing the error to stderr.
func parseArgs(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) (int, bool) {
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		printHelp(stdout, fs.Name(), fs)
		return 0, false
	}
	if err != nil {
		return usageError(stderr, fs.Name(), err.Error()), false
	}
	return 0, true
}

// usageError prints problem, when there is one, the usage line of the command
// name and where to read more, all to stderr, and returns the exit status for
// wrong arguments.
func usageError(stderr io.Writer, name, problem string) int {
	if problem != "" {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(problem))
	}
	fmt.Fprintf(stderr, "Usage: %s\n", usageLine(name))
	fmt.Fprintf(stderr, "Run \"nod %s --help\" for more.\n", name)
	return 2
}

func usageLine(name string) string {
	c, _ := lookupCommand(name)
	return strings.TrimSpace("nod " + name + " " + c.usage)
}

// printHelp prints the summary, the usage line and, when fs has any, the
// options of the command name. A value name comes from backquotes in the
// option's usage text (flag.UnquoteUsage).
func printHelp(w io.Writer, name string, fs *flag.FlagSet) {
	c, _ := lookupCommand(name)
	fmt.Fprintf(w, "%s\n\nUsage: %s\n", c.summary, usageLine(name))
	if fs == nil {
		return
	}
	first := true
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fs.VisitAll(func(f *flag.Flag) {
		if first {
			fmt.Fprintln(w, "\nOptions:")
			first = false
		}
		value, usage := flag.UnquoteUsage(f)
		opt := "--" + f.Name
		if len(f.Name) == 1 {
			opt = "-" + f.Name
		}
		if value != "" {
			opt += " " + value
		}
		switch f.DefValue {
		case "", "0", "false":
		default:
			usage += fmt.Sprintf(" (default %s)", f.DefValue)
		}
		fmt.Fprintf(tw, "  %s\t%s\n", opt, usage)
	})
	tw.Flush()
}
