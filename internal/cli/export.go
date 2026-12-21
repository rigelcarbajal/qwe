package cli

import (
	"context"
	"flag"
	"math"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func exportCmd() command {
	return command{
		name: "export", args: "<item>... -o <folder>", max: math.MaxInt,
		short:    "save projects or spaces to one compressed file",
		examples: []string{"qwe export --all -o /Volumes/usb", "qwe export work/ blog -o ~/Desktop", "qwe export api --slim -o ."},
		flags: func(fs *flag.FlagSet) runner {
			var opts workspace.ExportOptions
			fs.StringVar(&opts.Folder, "o", "", "`folder` to save the file in")
			fs.BoolVar(&opts.All, "all", false, "export every space")
			fs.BoolVar(&opts.Slim, "slim", false, "leave out folders like node_modules")
			return func(ctx context.Context, a *app, args []string) error {
				opts.Items = args
				return a.export(ctx, opts)
			}
		},
	}
}

func (a *app) export(ctx context.Context, opts workspace.ExportOptions) error {
	switch {
	case opts.Folder == "":
		return usage("Example: qwe export --all -o ~/Desktop", "say where to save the file with -o <folder>")
	case opts.All == (len(opts.Items) > 0):
		return usage("Example: qwe export work/ blog -o ~/Desktop", "name what to export, or use --all")
	}
	preview := *a.ws
	preview.DryRun = true
	plan, err := preview.Export(ctx, opts)
	if err != nil {
		return err
	}
	for _, s := range plan.NotIncluded {
		a.warn("not included: %s (%s)", clean(s.Name), s.Reason)
	}
	r := plan
	if !a.dryRun {
		done := a.showProgress("Exporting")
		r, err = a.ws.Export(ctx, opts)
		done()
		if err != nil {
			return err
		}
	}
	return a.result(r, func() {
		if a.dryRun {
			a.out.line("Would export %s to %s", count(len(r.Projects), "project"), a.out.path(r.File))
			return
		}
		a.out.line("Exported %s  %s", count(len(r.Projects), "project"), formatSize(r.Size))
		a.out.line("%s", a.out.path(r.File))
		for _, folder := range r.Omitted {
			a.out.line("Left out: %s", a.out.path(folder))
		}
		a.err.line("The file is not encrypted and may contain secrets, such as .env files.")
	})
}
