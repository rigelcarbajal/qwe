package cli

import (
	"context"
	"flag"
)

func addCmd() command {
	return command{
		name: "add", args: "<folder> [space/]", min: 1, max: 2,
		short:    "track an existing folder, moving it into a space if needed",
		examples: []string{"qwe add ~/work/api", "qwe add ./app personal/", "qwe add ./app work/api --copy"},
		flags: func(fs *flag.FlagSet) runner {
			keep := fs.Bool("copy", false, "copy the folder and leave the original")
			return func(ctx context.Context, a *app, args []string) error {
				dest := ""
				if len(args) == 2 {
					dest = args[1]
				}
				done := a.showProgress("Copying")
				r, err := a.ws.Add(ctx, args[0], dest, *keep)
				done()
				if err != nil {
					return err
				}
				return a.result(r, func() {
					switch {
					case r.Already:
						a.out.line("Already tracked: %s", a.describe(r.Project))
					case r.From == "":
						a.out.line("%s %s", a.did("Added", "add"), a.describe(r.Project))
					case *keep:
						a.out.line("%s %s", a.did("Copied", "copy"), a.describe(r.Project))
					default:
						a.out.line("%s %s", a.did("Moved and added", "move and add"), a.describe(r.Project))
						a.out.line("From: %s", a.out.path(r.From))
					}
				})
			}
		},
	}
}
