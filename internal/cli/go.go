package cli

import (
	"context"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func goCmd() command {
	return command{
		name: "go", args: "[project]", max: 1,
		short:    "jump to a project",
		examples: []string{"qwe go api", "qwe go 3", "qwe go work/"},
		flags:    run(jump),
	}
}

func jump(ctx context.Context, a *app, args []string) error {
	var path string
	var err error
	if len(args) == 1 {
		path, err = a.ws.Locate(args[0])
	} else {
		path, err = a.pickProject(ctx)
	}
	if err != nil || path == "" {
		return err
	}
	if err := a.result(map[string]string{"path": path}, func() { a.out.line("%s", path) }); err != nil {
		return err
	}
	// The shell function reads stdout, so a terminal there means it is missing.
	if a.out.tty && !a.json {
		a.err.line("%s", a.err.dim("To jump there, add the shell integration: qwe setup"))
	}
	return nil
}

func (a *app) pickProject(ctx context.Context) (string, error) {
	spaces, err := a.ws.List()
	if err != nil {
		return "", err
	}
	var projects []workspace.Project
	for _, s := range spaces {
		projects = append(projects, activeOnly(s.Projects)...)
	}
	if len(projects) == 0 {
		return "", &workspace.Error{Kind: workspace.ErrNotFound, Msg: "no projects yet", Hint: "Create one: qwe new <name>"}
	}
	if !a.interactive() {
		return "", usage("Use: qwe go <project>", "a project is needed when there is no terminal")
	}
	return a.pick(ctx, projects)
}
