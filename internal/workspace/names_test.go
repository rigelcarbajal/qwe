package workspace

import (
	"errors"
	"testing"
)

func TestCheckName(t *testing.T) {
	t.Parallel()
	for name, valid := range map[string]bool{
		"api": true, "my project": true, "diseño": true, "設計": true, "v2.0": true, "2024-notes": true,
		"": false, ".": false, "..": false, ".git": false, "-rf": false, "a/b": false, "2024": false,
		"a\nb": false, "a\x1b[0m": false, "bad\xff": false,
	} {
		if err := checkName(name); (err == nil) != valid || (err != nil && !errors.Is(err, ErrUsage)) {
			t.Errorf("checkName(%q) = %v, want valid = %v", name, err, valid)
		}
	}
}

func TestExportedSpaceFolder(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"work": "/home/me/work", "code/work": "/home/me/code/work", "": "/home/me/name", ".": "/home/me/name",
		"/etc": "/home/me/name", "../other": "/home/me/name", "a/../../b": "/home/me/name",
		".ssh": "/home/me/name", "a/.config": "/home/me/name", "library/LaunchAgents": "/home/me/name",
	} {
		if got := (manifestSpace{Name: "name", Path: path}).folder("/home/me"); got != want {
			t.Errorf("folder for %q = %q, want %q", path, got, want)
		}
	}
}
