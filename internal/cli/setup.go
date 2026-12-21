package cli

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/integrate"
	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func setupCmd() command {
	return command{
		name:     "setup",
		short:    "add shell integration, the first space and the agent skill",
		examples: []string{"qwe setup", "qwe setup --yes"},
		flags:    run(setup),
	}
}

type setupResult struct {
	Shell  *integrate.Shell `json:"shell"`
	Space  *workspace.Space `json:"space"`
	Skills []string         `json:"skills"`
}

func setup(ctx context.Context, a *app, _ []string) error {
	if !a.yes && !a.dryRun && !a.interactive() {
		return needsYes()
	}
	var r setupResult
	var err error
	if r.Shell, err = a.setupShell(); err != nil {
		return err
	}
	if r.Space, err = a.setupSpace(ctx); err != nil {
		return err
	}
	if r.Skills, err = a.setupSkill(ctx); err != nil {
		return err
	}
	if _, err := exec.LookPath("qwe"); err != nil {
		a.warn("qwe is not in your PATH, so the shell cannot find it")
	}
	return a.result(r, func() {
		if r.Shell != nil {
			a.out.line("%s the shell integration  %s", a.did("Added", "add"), a.out.dim(a.out.path(r.Shell.File)))
			a.next("Open a new terminal to use it.")
		}
		if r.Space != nil {
			a.out.line("%s the space %s  %s", a.did("Added", "add"), clean(r.Space.Name), a.out.dim(a.out.path(r.Space.Path)))
		}
		for _, file := range r.Skills {
			a.out.line("%s the agent skill  %s", a.did("Installed", "install"), a.out.dim(a.out.path(file)))
		}
		if r.Shell == nil && r.Space == nil && len(r.Skills) == 0 {
			a.out.line("Everything is set up.")
		}
	})
}

// shell returns the user's shell, or nil if qwe does not support it.
func (a *app) shell() *integrate.Shell {
	name := filepath.Base(a.Getenv("SHELL"))
	for _, s := range integrate.Shells(a.ws.Home, runtime.GOOS, a.Getenv) {
		if s.Name == name {
			return &s
		}
	}
	return nil
}

func (a *app) setupShell() (*integrate.Shell, error) {
	s := a.shell()
	if s == nil {
		a.warn("the shell %q is not supported, so qwe go will only print the path", a.Getenv("SHELL"))
		return nil, nil //nolint:nilnil // No shell and no error: nothing to report as added.
	}
	if s.Installed() {
		return nil, nil //nolint:nilnil // Already in place.
	}
	if a.dryRun {
		return s, nil
	}
	return s, s.Install()
}

func (a *app) setupSpace(ctx context.Context) (*workspace.Space, error) {
	spaces, err := a.ws.List()
	if err != nil || len(spaces) > 0 {
		return nil, err
	}
	folder := filepath.Join(a.ws.Home, "projects")
	if !a.yes && !a.dryRun {
		answer, err := a.ask(ctx, "Folder for your projects ["+a.err.path(folder)+"]:")
		if err != nil {
			return nil, err
		}
		if rest, ok := strings.CutPrefix(answer, "~/"); ok {
			answer = filepath.Join(a.ws.Home, rest)
		}
		if answer != "" {
			folder = answer
		}
	}
	r, err := a.ws.AddSpace(ctx, folder, "", false)
	return r.Space, err
}

// setupSkill installs the skill for every agent that lacks the current one.
func (a *app) setupSkill(ctx context.Context) ([]string, error) {
	var missing []string
	for _, file := range integrate.SkillFiles(a.ws.Home) {
		if _, current := integrate.SkillState(file, a.Skill); !current {
			missing = append(missing, file)
		}
	}
	if len(missing) == 0 || a.dryRun {
		return missing, nil
	}
	ok, err := a.confirm(ctx, "Teach your AI agents to use qwe? This adds a skill file to "+count(len(missing), "folder")+".")
	if err != nil || !ok {
		return nil, err
	}
	for _, file := range missing {
		if err := integrate.InstallSkill(file, a.Skill); err != nil {
			return nil, err
		}
	}
	return missing, nil
}

// offerSetup ends an import on a new computer.
func (a *app) offerSetup(ctx context.Context) error {
	s := a.shell()
	if s == nil || s.Installed() || a.dryRun || a.json {
		return nil
	}
	if !a.interactive() || a.yes {
		a.err.line("Finish with: qwe setup")
		return nil
	}
	ok, err := a.confirm(ctx, "Set up the shell integration now?")
	if err != nil || !ok {
		return err
	}
	return setup(ctx, a, nil)
}
