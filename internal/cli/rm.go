package cli

import (
	"context"
	"strconv"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func rmCmd() command {
	return command{
		name: "rm", args: "<project>", min: 1, max: 1,
		short:    "permanently delete an archived project",
		examples: []string{"qwe rm api", "qwe rm 5 --dry-run"},
		flags:    run(remove),
	}
}

func remove(ctx context.Context, a *app, args []string) error {
	p, err := a.ws.Find(args[0], workspace.Archived)
	if err != nil {
		return err
	}
	if !a.dryRun && !a.yes {
		if !a.interactive() {
			return needsYes()
		}
		a.err.line("Permanently delete %s (archived, %s)? This cannot be undone.", clean(p.Name), formatSize(p.Size))
		answer, err := a.ask(ctx, "Type the project name to confirm:")
		if err != nil {
			return err
		}
		if answer != p.Name {
			return usage("", "the name does not match, so nothing was deleted")
		}
	}
	// Names may repeat; the number is what the user just confirmed.
	if p, err = a.ws.Delete(ctx, strconv.Itoa(p.Number)); err != nil {
		return err
	}
	return a.result(p, func() {
		a.out.line("%s %s  %s", a.did("Deleted", "permanently delete"), clean(p.Name), formatSize(p.Size))
	})
}
