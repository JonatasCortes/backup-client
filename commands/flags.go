package commands

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// newFlagSet returns a FlagSet for the command called name. Its output is
// discarded, so the command decides what the person sees.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parseFlags reads the options of a command. On --help it prints the synopsis
// and the options to stdout and returns flag.ErrHelp. It also fails when an
// option is unknown or when there is an argument left over.
func parseFlags(fs *flag.FlagSet, args []string, synopsis string, stdout io.Writer) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printHelp(fs, synopsis, stdout)
			return flag.ErrHelp
		}
		return fmt.Errorf("%s: run backup-client %s --help", flagErrorText(err), fs.Name())
	}
	if fs.NArg() > 0 {
		// The argument is not repeated: it may be a credential typed without its option name.
		return fmt.Errorf("unexpected argument: run backup-client %s --help", fs.Name())
	}
	return nil
}

// requireOptions fails with "missing required option" for the first of names
// whose value is empty or only spaces.
func requireOptions(fs *flag.FlagSet, names ...string) error {
	for _, name := range names {
		option := fs.Lookup(name)
		if option == nil {
			return fmt.Errorf("option --%s is not defined", name)
		}
		if strings.TrimSpace(option.Value.String()) == "" {
			return fmt.Errorf("missing required option --%s", name)
		}
	}
	return nil
}

// printHelp writes the synopsis and, in alphabetical order, the options of fs.
func printHelp(fs *flag.FlagSet, synopsis string, stdout io.Writer) {
	fmt.Fprintf(stdout, "Usage: %s\n", synopsis)

	table := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	hasOptions := false
	fs.VisitAll(func(option *flag.Flag) {
		if !hasOptions {
			fmt.Fprintln(stdout, "\nOptions:")
			hasOptions = true
		}
		fmt.Fprintf(table, "  --%s\t%s\n", option.Name, option.Usage)
	})
	table.Flush()
}

// flagErrorText returns the text of an error of the flag package. The error of
// a malformed option repeats the whole argument, which could be a credential
// typed with a typo (---credential=...), so it is replaced by a fixed text.
func flagErrorText(err error) string {
	if strings.HasPrefix(err.Error(), "bad flag syntax") {
		return "bad flag syntax"
	}
	return err.Error()
}
