package cli

import (
	"context"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func newCmd() command {
	return command{
		name: "new", args: "<name>", min: 1, max: 1,
		short:    "create a project in the current or default space",
		examples: []string{"qwe new api", "qwe new work/api"},
		flags: run(func(ctx context.Context, a *app, args []string) error {
			r, err := a.ws.New(ctx, args[0])
			if err != nil {
				return err
			}
			return a.result(r, func() {
				a.out.line("%s %s", a.did("Created", "create"), a.describe(r.Project))
				if r.ArchivedToo {
					a.err.line("An archived project is also named %s.", r.Project.Name)
				}
				a.next("Open it: qwe go %d", r.Project.Number)
			})
		}),
	}
}

// describe names a project and where it is.
func (a *app) describe(p workspace.Project) string {
	return clean(p.Name) + "  " + a.out.dim(a.out.path(p.Path))
}

// next suggests a command. In a dry run there is nothing to continue from.
func (a *app) next(format string, args ...any) {
	if !a.dryRun {
		a.out.line(format, args...)
	}
}
