// Command transitloom is the whole server: the HTTP API, the background jobs and the administration commands.
//
//	transitloom serve                 start the server (runs migrations first)
//	transitloom migrate               apply database migrations and exit
//	transitloom help                  list every command
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

// errNotDone ends a command with exit code 2: it ran, but did not reach its goal (a release that did not go live,
// a feed that was rejected), which scripts and cron jobs check for.
var errNotDone = errors.New("not done")

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:]))
}

func run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		args = []string{"serve"}
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(os.Stderr, "Unknown command %q.\n\n", args[0])
		usage()
		return 2
	}
	if cmd.args >= 0 && len(args)-1 < cmd.args {
		fmt.Fprintf(os.Stderr, "Usage: transitloom %s %s\n", args[0], cmd.usage)
		return 2
	}
	err := cmd.run(ctx, args[1:])
	if errors.Is(err, errNotDone) {
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
