package cli

import (
	"context"
	"flag"
)

func restoreCmd() command {
	return command{
		name: "restore", args: "<project>", min: 1, max: 1,
		short:    "bring an archived project back",
		examples: []string{"qwe restore api", "qwe restore api --as api-old"},
		flags: func(fs *flag.FlagSet) runner {
			as := fs.String("as", "", "restore it under another `name`")
			return func(ctx context.Context, a *app, args []string) error {
				done := a.showProgress("Restoring")
				r, err := a.ws.Restore(ctx, args[0], *as)
				done()
				if err != nil {
					return err
				}
				a.warnLinks(r.Project.Name, r.SkippedLinks)
				return a.result(r, func() {
					a.out.line("%s %s", a.did("Restored", "restore"), a.describe(r.Project))
				})
			}
		},
	}
}

func (a *app) warnLinks(project string, links []string) {
	for _, link := range links {
		a.warn("left out a link that points outside the project: %s", clean(project+"/"+link))
	}
}
