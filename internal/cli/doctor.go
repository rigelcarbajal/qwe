package cli

import (
	"context"
	"runtime"

	"github.com/rigelcarbajal/qwe/internal/integrate"
	"github.com/rigelcarbajal/qwe/internal/workspace"
)

func doctorCmd() command {
	return command{
		name:     "doctor",
		short:    "find and fix problems",
		examples: []string{"qwe doctor", "qwe doctor --dry-run", "qwe doctor --yes"},
		flags:    run(doctor),
	}
}

// outdated is a file qwe installed that no longer matches this version.
type outdated struct {
	problem workspace.Problem
	update  func() error
}

func doctor(ctx context.Context, a *app, _ []string) error {
	problems, err := a.ws.Diagnose()
	if err != nil {
		return err
	}
	old := a.outdated()
	for _, o := range old {
		problems = append(problems, o.problem)
	}
	fixable := 0
	for _, p := range problems {
		if p.Fix != "" {
			fixable++
		}
	}
	r := struct {
		Problems []workspace.Problem `json:"problems"`
		Fixed    int                 `json:"fixed"`
	}{Problems: problems}
	if !a.json {
		a.printProblems(problems)
	}
	if fixable > 0 && !a.dryRun {
		// Without a terminal the report still has to reach the caller.
		if a.json && !a.yes {
			return a.result(r, nil)
		}
		ok, err := a.confirm(ctx, "Fix "+count(fixable, "problem")+"?")
		if err != nil || !ok {
			return err
		}
		if _, err := a.ws.Repair(ctx); err != nil {
			return err
		}
		for _, o := range old {
			if err := o.update(); err != nil {
				return err
			}
		}
		r.Fixed = fixable
	}
	return a.result(r, func() {
		if r.Fixed > 0 {
			a.out.line("Fixed %s", count(r.Fixed, "problem"))
		}
	})
}

func (a *app) printProblems(problems []workspace.Problem) {
	if len(problems) == 0 {
		a.out.line("No problems found.")
	}
	for _, p := range problems {
		a.out.line("%s", clean(p.Detail))
		if p.Fix != "" {
			a.out.line("  Fix: %s", clean(p.Fix))
		} else {
			a.out.line("  %s", clean(p.Hint))
		}
	}
}

func (a *app) outdated() []outdated {
	var found []outdated
	for _, s := range integrate.Shells(a.ws.Home, runtime.GOOS, a.Getenv) {
		if s.Present() && !s.Installed() {
			found = append(found, outdated{
				workspace.Problem{Detail: "the shell integration is outdated: " + s.File, Fix: "update it"},
				s.Install,
			})
		}
	}
	for _, file := range integrate.SkillFiles(a.ws.Home) {
		if installed, current := integrate.SkillState(file, a.Skill); installed && !current {
			found = append(found, outdated{
				workspace.Problem{Detail: "the agent skill is outdated: " + file, Fix: "update it"},
				func() error { return integrate.InstallSkill(file, a.Skill) },
			})
		}
	}
	return found
}
