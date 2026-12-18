package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"go.uber.org/fx"
)

// AdminCommandsGroup is the fx value group of Command. A context offers an
// admin command with
//
//	fx.Provide(fx.Annotate(NewXCommand, fx.ResultTags(`group:"admin_commands"`)))
const AdminCommandsGroup = "admin_commands"

// cliTimeout bounds start, one command and stop.
const cliTimeout = 30 * time.Second

// ErrUsage marks a wrong command line. RunCLI prints the usage and exits 2.
var ErrUsage = errors.New("usage")

// Command is one admin command that Oleh runs on the remote host.
type Command struct {
	// Name is the first argument, e.g. "create-home".
	Name string
	// Usage is one line: the arguments, then what the command does.
	Usage string
	// Run gets the arguments after the name. It writes its result to
	// stdout and nothing else; a usage error wraps ErrUsage.
	Run func(ctx context.Context, args []string, stdout io.Writer) error
}

type commandsIn struct {
	fx.In
	Commands []Command `group:"admin_commands"`
}

// NewCLILogger logs warnings and errors to stderr as text.
func NewCLILogger() *slog.Logger {
	l := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	slog.SetDefault(l)
	return l
}

// RunCLI builds an fx app from opts, runs the one command that args name,
// stops the app and returns the process exit code: 0 on success, 1 when the
// command fails, 2 on a usage error.
func RunCLI(args []string, stdout, stderr io.Writer, opts ...fx.Option) int {
	var cmds []Command
	app := fx.New(append(opts,
		fx.NopLogger,
		fx.Invoke(func(in commandsIn) { cmds = in.Commands }),
	)...)
	if err := app.Err(); err != nil {
		say(stderr, "dolenctl: %v\n", err)
		return 1
	}
	slices.SortFunc(cmds, func(a, b Command) int { return strings.Compare(a.Name, b.Name) })

	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(stderr, cmds)
		return 2
	}
	i := slices.IndexFunc(cmds, func(c Command) bool { return c.Name == args[0] })
	if i < 0 {
		say(stderr, "dolenctl: unknown command %q\n", args[0])
		printUsage(stderr, cmds)
		return 2
	}
	cmd := cmds[i]

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()

	if err := app.Start(ctx); err != nil {
		say(stderr, "dolenctl: start: %v\n", err)
		return 1
	}
	runErr := cmd.Run(ctx, args[1:], stdout)
	stopCtx, stopCancel := context.WithTimeout(context.Background(), cliTimeout)
	defer stopCancel()
	if err := app.Stop(stopCtx); err != nil {
		say(stderr, "dolenctl: stop: %v\n", err)
	}

	switch {
	case runErr == nil:
		return 0
	case errors.Is(runErr, ErrUsage):
		say(stderr, "dolenctl %s: %v\nusage: dolenctl %s %s\n", cmd.Name, runErr, cmd.Name, cmd.Usage)
		return 2
	default:
		say(stderr, "dolenctl %s: %v\n", cmd.Name, runErr)
		return 1
	}
}

func printUsage(w io.Writer, cmds []Command) {
	say(w, "usage: dolenctl <command> [flags]\n")
	say(w, "commands:\n")
	for _, c := range cmds {
		say(w, "  %s %s\n", c.Name, c.Usage)
	}
}

// say writes a line for a person; a failed write to stderr has no better
// place to go.
func say(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}
