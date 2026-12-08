// Package cli is the krondns command line: users, hosts, credentials and backups. It runs
// against the same database as the server (the container's environment holds the key), so
// "docker compose exec krondns krondns hosts list" works while the server runs. Anything
// that has rules (creating a host, a credential, a user) goes through the server's own API
// in-process, so the command line cannot behave differently from the web interface.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/peltonapp/krondns/internal/backup"
	"github.com/peltonapp/krondns/internal/server"
	"github.com/peltonapp/krondns/internal/store"
)

// Runtime is what the commands work on, opened once per invocation.
type Runtime struct {
	Store   *store.Store
	Deps    server.Deps
	Backups *backup.Manager
}

// Env connects the commands to the outside world, so tests can replace all of it.
type Env struct {
	Stdout, Stderr io.Writer
	Stdin          io.Reader
	// Open prepares the database, key and backup folder. Commands that only print help never call it.
	Open func() (*Runtime, func(), error)
	// Password asks for a secret without echoing it; nil when there is no terminal.
	Password func(prompt string) (string, error)
}

type command struct {
	name, args, help string
	run              func(ctx context.Context, rt *Runtime, env Env, a *args) error
}

type group struct {
	name, help string
	cmds       []command
}

var groups = []group{
	{"users", "Accounts (admin)", usersCommands},
	{"hosts", "Domains kept up to date", hostsCommands},
	{"credentials", "DNS provider access", credentialCommands},
	{"backup", "Database backups", backupCommands},
}

// usageError is a mistake in how the command was typed; it is followed by the usage text.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usage(msg string, a ...any) error { return usageError{fmt.Sprintf(msg, a...)} }

// Run executes one command line (without the program name) and returns the exit code.
func Run(ctx context.Context, argv []string, env Env) int {
	if len(argv) == 0 || argv[0] == "help" || argv[0] == "-h" || argv[0] == "--help" {
		printHelp(env.Stdout, nil)
		return 0
	}
	var g *group
	for i := range groups {
		if groups[i].name == argv[0] {
			g = &groups[i]
		}
	}
	if g == nil {
		fmt.Fprintf(env.Stderr, "krondns: unknown command %q\n\n", argv[0])
		printHelp(env.Stderr, nil)
		return 2
	}
	if len(argv) == 1 || argv[1] == "help" || argv[1] == "-h" || argv[1] == "--help" {
		printHelp(env.Stdout, g)
		return 0
	}
	var cmd *command
	for i := range g.cmds {
		if g.cmds[i].name == argv[1] {
			cmd = &g.cmds[i]
		}
	}
	if cmd == nil {
		fmt.Fprintf(env.Stderr, "krondns %s: unknown command %q\n\n", g.name, argv[1])
		printHelp(env.Stderr, g)
		return 2
	}
	rt, closeRT, err := env.Open()
	if err != nil {
		fmt.Fprintf(env.Stderr, "krondns: %v\n", err)
		return 1
	}
	defer closeRT()
	if err := cmd.run(ctx, rt, env, newArgs(argv[2:])); err != nil {
		var ue usageError
		if errors.As(err, &ue) {
			fmt.Fprintf(env.Stderr, "krondns %s %s: %s\nusage: krondns %s %s %s\n", g.name, cmd.name, ue.msg, g.name, cmd.name, cmd.args)
			return 2
		}
		fmt.Fprintf(env.Stderr, "krondns: %v\n", err)
		return 1
	}
	return 0
}

func printHelp(w io.Writer, g *group) {
	if g == nil {
		fmt.Fprintln(w, "usage: krondns [serve | healthcheck | version | <command> ...]")
		fmt.Fprintln(w, "\nWithout a command, krondns starts the server. Commands:")
		for _, g := range groups {
			fmt.Fprintf(w, "  %-12s %s\n", g.name, g.help)
		}
		fmt.Fprintln(w, "\nRun \"krondns <command>\" to list what it can do. Every command takes --json.")
		return
	}
	fmt.Fprintf(w, "krondns %s: %s\n\n", g.name, strings.ToLower(g.help[:1])+g.help[1:])
	for _, c := range g.cmds {
		fmt.Fprintf(w, "  krondns %s %s %s\n      %s\n", g.name, c.name, c.args, c.help)
	}
}
