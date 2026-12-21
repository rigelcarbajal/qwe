package cli

import (
	"context"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func importCmd() command {
	return command{
		name: "import", args: "<file> [space/]", min: 1, max: 2,
		short:    "bring in an export, or a .zip or .tar.gz of a project",
		examples: []string{"qwe import qwe-export-2026-12-21.tar.gz", "qwe import app.zip work/"},
		flags: run(func(ctx context.Context, a *app, args []string) error {
			dest := ""
			if len(args) == 2 {
				dest = args[1]
			}
			done := a.showProgress("Importing")
			r, err := a.ws.Import(ctx, args[0], dest)
			done()
			if err != nil {
				return err
			}
			if err := a.printImport(r); err != nil {
				return err
			}
			if err := a.offerSetup(ctx); err != nil {
				return err
			}
			if r.Conflicts > 0 {
				return &workspace.Error{
					Kind: workspace.ErrConflict, Msg: count(r.Conflicts, "project") + " could not be imported",
					Hint: "Rename what is in the way, then import again",
				}
			}
			return nil
		}),
	}
}

func (a *app) printImport(r workspace.Imported) error {
	for _, p := range r.Projects {
		a.warnLinks(p.Project.Name, p.SkippedLinks)
	}
	return a.result(r, func() {
		for _, s := range r.NewSpaces {
			a.out.line("%s the space %s  %s", a.did("Created", "create"), clean(s.Name), a.out.dim(a.out.path(s.Path)))
		}
		imported := 0
		for _, p := range r.Projects {
			name := clean(p.Project.Space + "/" + p.Project.Name)
			switch {
			case p.Skipped != "":
				a.out.line("Skipped %s: %s", name, clean(p.Skipped))
				continue
			case p.OldNumber != 0:
				a.out.line("%s is now number %d; %d was in use", name, p.Project.Number, p.OldNumber)
			}
			imported++
		}
		a.out.line("%s %s", a.did("Imported", "import"), count(imported, "project"))
	})
}
