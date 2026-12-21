package cli

import (
	"context"
)

func untrackCmd() command {
	return command{
		name: "untrack", args: "<project>", min: 1, max: 1,
		short:    "stop managing a project; its folder stays",
		examples: []string{"qwe untrack api"},
		flags: run(func(ctx context.Context, a *app, args []string) error {
			p, err := a.ws.Untrack(ctx, args[0])
			if err != nil {
				return err
			}
			return a.result(p, func() {
				a.out.line("%s %s", a.did("Untracked", "untrack"), clean(p.Name))
				a.out.line("Its folder stays at %s", a.out.path(p.Path))
			})
		}),
	}
}
