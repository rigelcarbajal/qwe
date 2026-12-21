package cli

import (
	"flag"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

const wordmark = "  __ ___ __ _____\n / _` \\ V  V / -_)\n \\__, |\\_/\\_/\\___|"

// minWordmark is the narrowest terminal that shows the wordmark.
const minWordmark = 40

func (a *app) home(args []string) error {
	var version bool
	fs := flag.NewFlagSet("qwe", flag.ContinueOnError)
	fs.BoolVar(&version, "version", false, "print the version")
	if _, err := a.parse(fs, args); err != nil {
		if err == flag.ErrHelp { //nolint:errorlint // flag returns it unwrapped.
			return a.help(nil)
		}
		return usage("See all commands: qwe help", "%s", err)
	}
	if version {
		return a.result(map[string]string{"version": a.Version}, func() { a.out.line("qwe %s", a.Version) })
	}
	if err := a.open(); err != nil {
		return err
	}
	spaces, err := a.ws.List()
	if err != nil {
		return err
	}
	sum := struct {
		Spaces   int `json:"spaces"`
		Projects int `json:"projects"`
		Archived int `json:"archived"`
	}{Spaces: len(spaces)}
	for _, s := range spaces {
		for _, p := range s.Projects {
			if p.State == workspace.Archived {
				sum.Archived++
			} else {
				sum.Projects++
			}
		}
	}
	return a.result(sum, func() {
		if a.out.width >= minWordmark {
			a.out.line("%s", a.out.green(wordmark+" _\n    |_|"))
			a.out.line("")
		}
		a.out.line("  Your projects, one command away.")
		a.out.line("")
		for _, row := range [][2]string{
			{"ls", "list projects"},
			{"go", "jump to a project"},
			{"new", "create a project"},
			{"add", "track an existing folder"},
			{"archive", "put a project away"},
			{"restore", "bring it back"},
		} {
			a.out.line("  %s%s", padRight(row[0], 11), row[1])
		}
		a.out.line("")
		if sum.Spaces == 0 {
			a.out.line("  Start here: qwe setup")
		} else {
			a.out.line("  %s, %s, %d archived", count(sum.Spaces, "space"), count(sum.Projects, "project"), sum.Archived)
		}
		a.out.line("  qwe help   all commands")
	})
}

func (a *app) help(args []string) error {
	if len(args) > 0 {
		cmd, _, err := lookup(args)
		if err != nil {
			return err
		}
		a.commandHelp(cmd)
		return nil
	}
	a.out.line("Organize project folders.")
	a.out.line("")
	a.out.line("Usage: qwe <command> [flags]")
	a.out.line("")
	for _, c := range commands() {
		a.out.line("  %s%s", padRight(c.name, 16), c.short)
	}
	a.out.line("")
	a.out.line("Flags for every command:")
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	if _, err := a.parse(fs, nil); err != nil {
		return err
	}
	a.printFlags(fs)
	a.out.line("  %s%s", padRight("--version", 16), "print the version")
	a.out.line("")
	a.out.line("Name a project by name, number or space/name. A space ends in a slash: work/")
	a.out.line("More about one command: qwe help <command>")
	return nil
}

func (a *app) commandHelp(c command) {
	a.out.line("%s.", strings.ToUpper(c.short[:1])+c.short[1:])
	a.out.line("")
	a.out.line("Usage: %s", strings.TrimSpace("qwe "+c.name+" "+c.args))
	a.out.line("")
	for _, example := range c.examples {
		a.out.line("  %s", example)
	}
	fs := flag.NewFlagSet(c.name, flag.ContinueOnError)
	c.flags(fs)
	own := 0
	fs.VisitAll(func(*flag.Flag) { own++ })
	if own > 0 {
		a.out.line("")
		a.out.line("Flags:")
		a.printFlags(fs)
	}
	a.out.line("")
	a.out.line("Also: --json, --yes, --dry-run, --no-color")
}

func (a *app) printFlags(fs *flag.FlagSet) {
	fs.VisitAll(func(f *flag.Flag) {
		name := "--" + f.Name
		if len(f.Name) == 1 {
			name = "-" + f.Name
		}
		value, text := flag.UnquoteUsage(f)
		if value != "" {
			name += " <" + value + ">"
		}
		a.out.line("  %s%s", padRight(name, 16), text)
	})
}
