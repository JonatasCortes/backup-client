package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
)

// handler runs one subcommand. args are the arguments that come after the
// subcommand name, stdout receives the normal output and stderr the warnings.
type handler func(ctx context.Context, args []string, stdout, stderr io.Writer) error

// run is the entry point used by main and by the tests. args must not include
// the program name. It returns the exit code: 0 on success, 1 on any failure.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return dispatch(ctx, args, stdout, stderr, defaultHandlers())
}

// dispatch picks the subcommand named by args[0] in handlers, runs it with the
// remaining arguments and turns its result into an exit code and a message.
func dispatch(ctx context.Context, args []string, stdout, stderr io.Writer, handlers map[string]handler) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 1
	}

	cmd := args[0]
	if cmd == "-h" || cmd == "--help" || cmd == "help" {
		printUsage(stdout)
		return 0
	}

	h, ok := handlers[cmd]
	if !ok {
		fmt.Fprintf(stderr, "unknown command %q\n", cmd)
		printUsage(stderr)
		return 1
	}

	err := h(ctx, args[1:], stdout, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "interrupted")
			return 1
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	return 0
}

// printUsage writes the usage text (section 5) to w.
func printUsage(w io.Writer) {
	const usage = `Usage: backup-client <command> [options]

Commands:
  login    --server <url> --credential <id:key>
  backup   --path <folder> [--name <name>] [--label <text>]
  list     [--name <name>]
  restore  --snapshot <id> --to <folder>
  delete   --snapshot <id>
`
	fmt.Fprint(w, usage)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
