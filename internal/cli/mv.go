package cli

import "context"

func mvCmd() command {
	return command{
		name: "mv", args: "<project> <destination>", min: 2, max: 2,
		short:    "move or rename a project",
		examples: []string{"qwe mv api personal/", "qwe mv api new-name", "qwe mv api personal/new-name"},
		flags: run(func(ctx context.Context, a *app, args []string) error {
			done := a.showProgress("Moving")
			r, err := a.ws.Move(ctx, args[0], args[1])
			done()
			if err != nil {
				return err
			}
			return a.result(r, func() {
				if r.Unchanged {
					a.out.line("Nothing to change: %s", a.describe(r.Project))
					return
				}
				from, to := r.From, r.Project
				a.out.line("%s %s to %s", a.did("Moved", "move"),
					clean(from.Space+"/"+from.Name), clean(to.Space+"/"+to.Name))
				a.next("Undo: qwe mv %d %s", to.Number, clean(from.Space+"/"+from.Name))
			})
		}),
	}
}
