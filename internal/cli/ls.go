package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func lsCmd() command {
	return command{
		name: "ls", args: "[space]", max: 1,
		short:    "list spaces and projects",
		examples: []string{"qwe ls", "qwe ls work -l", "qwe ls -a --json"},
		flags: func(fs *flag.FlagSet) runner {
			all := fs.Bool("a", false, "add archived projects and name untracked folders")
			long := fs.Bool("l", false, "add size, last change and creation date")
			return func(ctx context.Context, a *app, args []string) error {
				return a.list(ctx, args, *all, *long)
			}
		},
	}
}

func (a *app) list(ctx context.Context, args []string, all, long bool) error {
	spaces, err := a.ws.List()
	if err != nil {
		return err
	}
	if len(args) == 1 {
		if spaces, err = only(spaces, args[0]); err != nil {
			return err
		}
	}
	projects := 0
	for _, s := range spaces {
		if !all {
			s.Projects = activeOnly(s.Projects)
		}
		projects += len(s.Projects)
		if long {
			if err := workspace.Measure(ctx, s.Projects); err != nil {
				return err
			}
		}
	}
	return a.result(map[string]any{"spaces": spaces}, func() {
		if len(spaces) == 0 {
			a.out.line("No spaces yet. Start here: qwe setup")
			return
		}
		for i, s := range spaces {
			if i > 0 {
				a.out.line("")
			}
			a.printSpace(s, all, long)
		}
		if projects == 0 {
			a.out.line("")
			a.out.line("No projects yet. Create one: qwe new <name>")
		}
	})
}

func only(spaces []*workspace.Space, name string) ([]*workspace.Space, error) {
	name = strings.TrimSuffix(name, "/")
	for _, s := range spaces {
		if s.Name == name {
			return []*workspace.Space{s}, nil
		}
	}
	return nil, &workspace.Error{
		Kind: workspace.ErrNotFound, Msg: fmt.Sprintf("no space is named %q", name), Hint: "See your spaces: qwe space ls",
	}
}

func activeOnly(projects []workspace.Project) []workspace.Project {
	for i, p := range projects {
		if p.State != workspace.Active {
			return projects[:i]
		}
	}
	return projects
}

// spaceLine prints the heading of a space.
func (a *app) spaceLine(s *workspace.Space) {
	note := ""
	if s.Default {
		note += "  default"
	}
	if !s.Available {
		note += "  unavailable"
	}
	name, path := clean(s.Name), a.out.path(s.Path)
	if a.out.width > 0 {
		path = shorten(path, max(a.out.width-displayWidth(name)-len(note)-2, 4))
	}
	a.out.line("%s  %s%s", a.out.bold(name), a.out.dim(path), note)
}

func (a *app) printSpace(s *workspace.Space, all, long bool) {
	a.spaceLine(s)
	numbers, names := 4, 0
	for _, p := range s.Projects {
		numbers = max(numbers, len(fmt.Sprint(p.Number)))
		names = max(names, displayWidth(clean(p.Name)))
	}
	columns := 0
	if long {
		columns = a.fit(numbers + 2 + names)
	}
	for _, p := range s.Projects {
		number, name := padLeft(fmt.Sprint(p.Number), numbers), clean(p.Name)
		details := ""
		if columns > 0 {
			name = padRight(name, names)
			details = "  " + strings.Join([]string{
				padLeft(formatSize(p.Size), sizeWidth), formatDate(p.Modified), formatDate(p.Created),
			}[:columns], "  ")
		}
		if p.State == workspace.Archived {
			a.out.line("%s", a.out.dim(number+"  "+name+details+"  archived"))
			continue
		}
		a.out.line("%s  %s%s", a.out.green(number), name, a.out.dim(details))
	}
	switch {
	case all:
		for _, name := range s.Untracked {
			a.out.line("%s", a.out.dim(strings.Repeat(" ", numbers+2)+clean(name)+"  untracked"))
		}
	case len(s.Untracked) > 0:
		a.out.line("%s", a.out.dim(padLeft(fmt.Sprint(len(s.Untracked)), numbers)+" "+
			strings.TrimPrefix(count(len(s.Untracked), "untracked folder"), fmt.Sprint(len(s.Untracked))+" ")))
	}
}

const (
	sizeWidth = 6
	dateWidth = 10
)

// fit returns how many of size, modified and created have room next to a column
// of the given width. The last ones go first.
func (a *app) fit(used int) int {
	if a.out.width == 0 {
		return 3
	}
	columns := 0
	for _, width := range []int{sizeWidth, dateWidth, dateWidth} {
		if used += width + 2; used > a.out.width {
			break
		}
		columns++
	}
	return columns
}
