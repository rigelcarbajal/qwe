package cli

import (
	"context"
)

func archiveCmd() command {
	return command{
		name: "archive", args: "<project>", min: 1, max: 1,
		short:    "compress and hide a project",
		examples: []string{"qwe archive api", "qwe archive 5 --dry-run"},
		flags: run(func(ctx context.Context, a *app, args []string) error {
			done := a.showProgress("Archiving")
			r, err := a.ws.Archive(ctx, args[0])
			done()
			if err != nil {
				return err
			}
			return a.result(r, func() {
				if a.dryRun {
					a.out.line("Would archive %s  %s", clean(r.Project.Name), formatSize(r.Before))
					return
				}
				a.out.line("Archived %s  %s to %s", clean(r.Project.Name), formatSize(r.Before), formatSize(r.Project.Size))
				a.out.line("Undo: qwe restore %s", args[0])
			})
		}),
	}
}
