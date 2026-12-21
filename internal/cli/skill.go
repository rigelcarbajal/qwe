package cli

import (
	"context"
	"strings"
)

func skillCmd() command {
	return command{
		name:     "skill",
		short:    "print the agent skill",
		examples: []string{"qwe skill"},
		flags: run(func(_ context.Context, a *app, _ []string) error {
			return a.result(map[string]string{"skill": a.Skill}, func() { a.out.line("%s", strings.TrimSuffix(a.Skill, "\n")) })
		}),
	}
}
