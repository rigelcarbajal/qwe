package cli

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/integrate"
	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func uninstallCmd() command {
	return command{
		name:     "uninstall",
		short:    "remove qwe; projects and archives stay",
		examples: []string{"qwe uninstall --dry-run", "qwe uninstall", "qwe uninstall --clean"},
		flags: func(fs *flag.FlagSet) runner {
			clean := fs.Bool("clean", false, "also remove the .qwe markers from active projects")
			return func(ctx context.Context, a *app, _ []string) error { return a.uninstall(ctx, *clean) }
		},
	}
}

func (a *app) uninstall(ctx context.Context, unmark bool) error {
	spaces, err := a.ws.List()
	if err != nil {
		return err
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	if program, err = filepath.EvalSymlinks(program); err != nil {
		return err
	}
	brew := strings.Contains(program, "/Cellar/")

	r := struct {
		Archives []workspace.Project `json:"archives_kept"`
		Files    []string            `json:"removed"`
		Next     string              `json:"next,omitempty"`
	}{}
	for _, s := range spaces {
		for _, p := range s.Projects {
			if p.State == workspace.Archived {
				r.Archives = append(r.Archives, p)
			}
		}
		if unmark && !s.Available {
			a.warn("the space %s is unavailable, so its markers stay", clean(s.Name))
		}
	}
	shells, skills := a.integrations()
	for _, s := range shells {
		r.Files = append(r.Files, s.File)
	}
	r.Files = append(append(r.Files, skills...), a.ws.ConfigDir)
	if brew {
		r.Next = "brew uninstall qwe"
	} else {
		r.Files = append(r.Files, program)
	}

	if !a.json {
		a.printUninstall(r.Archives, r.Files, unmark)
	}
	if !a.dryRun {
		ok, err := a.confirm(ctx, "Uninstall qwe?")
		if err != nil || !ok {
			return err
		}
		if err := a.removeAll(ctx, shells, skills, unmark); err != nil {
			return err
		}
		if !brew {
			if err := os.Remove(program); err != nil {
				return errors.Join(errors.New("everything else was removed, but not the program"), err)
			}
		}
	}
	return a.result(r, func() {
		a.next("Uninstalled qwe. Your projects are where they were.")
		if brew {
			a.out.line("Finish with: %s", r.Next)
		}
	})
}

func (a *app) integrations() (shells []integrate.Shell, skills []string) {
	for _, s := range integrate.Shells(a.ws.Home, runtime.GOOS, a.Getenv) {
		if s.Present() {
			shells = append(shells, s)
		}
	}
	for _, file := range integrate.SkillFiles(a.ws.Home) {
		if installed, _ := integrate.SkillState(file, a.Skill); installed {
			skills = append(skills, file)
		}
	}
	return shells, skills
}

func (a *app) printUninstall(archives []workspace.Project, files []string, unmark bool) {
	if len(archives) > 0 {
		a.out.line("Archived projects stay as .tar.gz files:")
		for _, p := range archives {
			a.out.line("  %s  %s", clean(p.Name), a.out.path(p.Path))
		}
		a.out.line("")
	}
	a.out.line("This removes qwe from:")
	for _, file := range files {
		a.out.line("  %s", a.out.path(file))
	}
	if unmark {
		a.out.line("  the .qwe file of every active project")
	}
	a.out.line("")
}

// removeAll keeps the configuration for last: without it, a repeated uninstall
// could not find the markers.
func (a *app) removeAll(ctx context.Context, shells []integrate.Shell, skills []string, unmark bool) error {
	if unmark {
		if err := a.ws.Unmark(ctx); err != nil {
			return err
		}
	}
	for _, s := range shells {
		if err := s.Remove(); err != nil {
			return err
		}
	}
	for _, file := range skills {
		if err := integrate.RemoveSkill(file); err != nil {
			return err
		}
	}
	return a.ws.Forget()
}
