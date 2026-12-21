// Package cli turns arguments into calls to workspace, and results into text or
// JSON.
package cli

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

// Exit codes, as documented in docs/design-doc.md.
const (
	exitOK = iota
	exitError
	exitUsage
	exitNotFound
	exitAmbiguous
	exitConflict
)

// Env is everything the program takes from its surroundings.
type Env struct {
	Args           []string
	Stdin          *os.File
	Stdout, Stderr *os.File
	Getenv         func(string) string
	Version        string
	// Skill is the agent skill embedded in the program.
	Skill string
}

type app struct {
	Env
	out, err *screen
	ws       *workspace.Workspace

	// name is the command being run.
	name string

	json, yes, dryRun, noColor bool
}

// command is one entry of the command line.
type command struct {
	name string
	// args is the usage after the name.
	args     string
	min, max int
	short    string
	examples []string
	// flags registers the command's flags and returns what it runs.
	flags func(*flag.FlagSet) runner
}

type runner func(ctx context.Context, a *app, args []string) error

// run is for commands without flags of their own.
func run(r runner) func(*flag.FlagSet) runner {
	return func(*flag.FlagSet) runner { return r }
}

func commands() []command {
	return []command{
		lsCmd(), goCmd(), newCmd(), addCmd(), archiveCmd(), restoreCmd(),
		mvCmd(), untrackCmd(), exportCmd(), importCmd(), rmCmd(),
		spaceAddCmd(), spaceLsCmd(), spaceDefaultCmd(), spaceUntrackCmd(),
		setupCmd(), skillCmd(), doctorCmd(), uninstallCmd(),
	}
}

// Main runs one command and returns the exit code.
func Main(ctx context.Context, env Env) int {
	a := &app{Env: env}
	a.out, a.err = newScreen(env.Stdout, env.Getenv), newScreen(env.Stderr, env.Getenv)
	err := a.dispatch(ctx)
	if err == nil {
		return exitOK
	}
	if ctx.Err() != nil {
		err = errors.New("canceled")
	}
	a.printError(err)
	return exitCode(err)
}

func exitCode(err error) int {
	switch {
	case errors.Is(err, workspace.ErrUsage):
		return exitUsage
	case errors.Is(err, workspace.ErrNotFound):
		return exitNotFound
	case errors.Is(err, workspace.ErrAmbiguous):
		return exitAmbiguous
	case errors.Is(err, workspace.ErrConflict):
		return exitConflict
	}
	return exitError
}

func (a *app) dispatch(ctx context.Context) error {
	args := a.Args
	// Global flags may come before the command.
	var early []string
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		early, args = append(early, args[0]), args[1:]
	}
	if len(args) == 0 {
		return a.home(early)
	}
	if args[0] == "help" {
		return a.help(args[1:])
	}
	cmd, rest, err := lookup(args)
	if err != nil {
		return err
	}
	a.name = cmd.name
	fs := flag.NewFlagSet(cmd.name, flag.ContinueOnError)
	exec := cmd.flags(fs)
	rest, err = a.parse(fs, append(early, rest...))
	if errors.Is(err, flag.ErrHelp) {
		a.commandHelp(cmd)
		return nil
	}
	if err != nil {
		return usage("See: qwe help "+cmd.name, "%s", err)
	}
	if len(rest) < cmd.min || len(rest) > cmd.max {
		return usage("See: qwe help "+cmd.name, "usage: qwe %s %s", cmd.name, cmd.args)
	}
	if err := a.open(); err != nil {
		return err
	}
	return exec(ctx, a, rest)
}

// lookup finds the command that args start with. Names may have two words.
func lookup(args []string) (command, []string, error) {
	for n := min(2, len(args)); n > 0; n-- {
		name := strings.Join(args[:n], " ")
		if name == "list" {
			name = "ls"
		}
		for _, c := range commands() {
			if c.name == name {
				return c, args[n:], nil
			}
		}
	}
	if args[0] == "space" {
		return command{}, nil, usage("Use: qwe space add, ls, default or untrack", "%q needs a known subcommand", "space")
	}
	return command{}, nil, usage("See all commands: qwe help", "unknown command %q", args[0])
}

// parse accepts flags before and after the arguments, and joined short flags
// such as -al.
func (a *app) parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	fs.BoolVar(&a.json, "json", false, "print the result as JSON")
	fs.BoolVar(&a.yes, "yes", false, "answer yes to every question")
	fs.BoolVar(&a.dryRun, "dry-run", false, "show what would happen and change nothing")
	fs.BoolVar(&a.noColor, "no-color", false, "print without color")

	args = slices.Clone(args)
	var positional []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--":
			// Everything after it is an argument, even if it starts with a dash.
			positional = append(positional, args[i+1:]...)
			i = len(args)
		case len(args[i]) < 2 || args[i][0] != '-':
			positional = append(positional, args[i])
		default:
			if joined := split(fs, args[i]); joined != nil {
				args = slices.Replace(args, i, i+1, joined...)
			}
			if err := fs.Parse(args[i:]); err != nil {
				return nil, err
			}
			// Parse stops at the first argument, or consumes a "--" and stops.
			i = len(args) - fs.NArg() - 1
			if args[i] == "--" {
				i--
			}
		}
	}
	if a.noColor {
		a.out.color, a.err.color = false, false
	}
	return positional, nil
}

// split turns -al into -a -l when both are flags and "al" is not.
func split(fs *flag.FlagSet, arg string) []string {
	if len(arg) < 3 || arg[1] == '-' || fs.Lookup(arg[1:]) != nil {
		return nil
	}
	var flags []string
	for _, c := range arg[1:] {
		if fs.Lookup(string(c)) == nil {
			return nil
		}
		flags = append(flags, "-"+string(c))
	}
	return flags
}

// open locates the user's folders.
func (a *app) open() error {
	home := a.Getenv("HOME")
	if !filepath.IsAbs(home) {
		return errors.New("HOME is not set to a folder")
	}
	config := a.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(home, ".config")
	}
	cwd, err := os.Getwd()
	if err != nil {
		// The current folder may have been deleted. Only relative paths need it.
		cwd = home
	}
	a.out.home, a.err.home = home, home
	a.ws = &workspace.Workspace{
		Home: home, ConfigDir: filepath.Join(config, "qwe"), Cwd: cwd, DryRun: a.dryRun,
	}
	return nil
}

func usage(hint, format string, args ...any) error {
	return &workspace.Error{Kind: workspace.ErrUsage, Msg: fmt.Sprintf(format, args...), Hint: hint}
}

// result prints v as JSON, or calls text for people.
func (a *app) result(v any, text func()) error {
	if !a.json {
		text()
		return nil
	}
	if a.dryRun {
		v = struct {
			DryRun bool `json:"dry_run"`
			Result any  `json:"result"`
		}{true, v}
	}
	if err := json.MarshalWrite(a.Stdout, v, jsontext.WithIndent("  "), jsontext.AllowInvalidUTF8(true)); err != nil {
		return err
	}
	_, err := fmt.Fprintln(a.Stdout)
	return err
}

// did picks the verb for what happened, or would happen in a dry run.
func (a *app) did(done, would string) string {
	if a.dryRun {
		return "Would " + would
	}
	return done
}

func (a *app) printError(err error) {
	a.err.line("%s %s", a.err.red("error:"), clean(err.Error()))
	e, ok := errors.AsType[*workspace.Error](err)
	if !ok {
		return
	}
	if len(e.Matches) > 0 {
		a.err.line("")
		for _, p := range e.Matches {
			a.err.line("%s  %s", a.err.green(fmt.Sprintf("%4d", p.Number)), clean(p.Space+"/"+p.Name))
		}
		a.err.line("")
		a.err.line("Use a number or a full name: qwe %s %d", a.name, e.Matches[0].Number)
	}
	if e.Hint != "" {
		a.err.line("%s", clean(e.Hint))
	}
}

// warn prints something that did not stop the command.
func (a *app) warn(format string, args ...any) {
	a.err.line("%s %s", a.err.yellow("warning:"), fmt.Sprintf(format, args...))
}
