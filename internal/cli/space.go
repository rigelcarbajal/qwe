package cli

import (
	"context"
	"flag"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func spaceAddCmd() command {
	return command{
		name: "space add", args: "<folder>", min: 1, max: 1,
		short:    "register a folder as a space",
		examples: []string{"qwe space add ~/work", "qwe space add ~/work --all", "qwe space add /mnt/disk/code --name disk"},
		flags: func(fs *flag.FlagSet) runner {
			all := fs.Bool("all", false, "also track every folder inside")
			name := fs.String("name", "", "use this `name` instead of the folder's")
			return func(ctx context.Context, a *app, args []string) error {
				r, err := a.ws.AddSpace(ctx, args[0], *name, *all)
				if err != nil {
					return err
				}
				return a.result(r, func() { a.printSpaceAdded(r, *all) })
			}
		},
	}
}

func (a *app) printSpaceAdded(r workspace.SpaceAdded, all bool) {
	place := clean(r.Space.Name) + "  " + a.out.dim(a.out.path(r.Space.Path))
	switch {
	case r.New:
		a.out.line("%s the space %s", a.did("Added", "add"), place)
	case len(r.Tracked) == 0:
		a.out.line("Nothing to change: %s", place)
	}
	for _, s := range r.Skipped {
		a.warn("not tracked: %s: %s", clean(s.Name), clean(s.Reason))
	}
	if all && len(r.Tracked) > 0 {
		a.out.line("%s %s", a.did("Tracked", "track"), count(len(r.Tracked), "folder"))
	}
	if n := len(r.Space.Untracked); n > 0 && !all {
		a.out.line("%s. Track them all: qwe space add %s --all", count(n, "untracked folder"), a.out.path(r.Space.Path))
	}
}

func spaceLsCmd() command {
	return command{
		name:     "space ls",
		short:    "list spaces",
		examples: []string{"qwe space ls", "qwe space ls --json"},
		flags: run(func(_ context.Context, a *app, _ []string) error {
			spaces, err := a.ws.List()
			if err != nil {
				return err
			}
			return a.result(map[string]any{"spaces": spaces}, func() {
				if len(spaces) == 0 {
					a.out.line("No spaces yet. Start here: qwe setup")
				}
				for _, s := range spaces {
					a.spaceLine(s)
				}
			})
		}),
	}
}

func spaceDefaultCmd() command {
	return command{
		name: "space default", args: "<space>", min: 1, max: 1,
		short:    "set the default space",
		examples: []string{"qwe space default work"},
		flags: run(func(ctx context.Context, a *app, args []string) error {
			s, err := a.ws.SetDefault(ctx, args[0])
			if err != nil {
				return err
			}
			return a.result(s, func() {
				a.out.line("%s %s", a.did("The default space is now", "make this the default space:"), clean(s.Name))
			})
		}),
	}
}

func spaceUntrackCmd() command {
	return command{
		name: "space untrack", args: "<space>", min: 1, max: 1,
		short:    "forget a space; nothing is deleted",
		examples: []string{"qwe space untrack work"},
		flags: run(func(ctx context.Context, a *app, args []string) error {
			s, err := a.ws.UntrackSpace(ctx, args[0])
			if err != nil {
				return err
			}
			return a.result(s, func() {
				a.out.line("%s the space %s", a.did("Forgot", "forget"), clean(s.Name))
				a.next("Undo: qwe space add %s", a.out.path(s.Path))
				if s.Default {
					a.next("Choose a new default: qwe space default <space>")
				}
			})
		}),
	}
}
