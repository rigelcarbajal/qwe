package integrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallAndRemove(t *testing.T) {
	t.Parallel()
	for _, before := range []string{"", "alias a=b\n", "alias a=b", "alias a=b\n\n"} {
		t.Run(before, func(t *testing.T) {
			t.Parallel()
			s := Shell{Name: "zsh", File: filepath.Join(t.TempDir(), ".zshrc")}
			if before != "" {
				if err := os.WriteFile(s.File, []byte(before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := s.Install(); err != nil {
					t.Fatal(err)
				}
			}
			data, err := os.ReadFile(s.File)
			if err != nil || !s.Installed() || strings.Count(string(data), blockStart) != 1 {
				t.Fatalf("after installing twice: %q, %v", data, err)
			}
			if err := os.WriteFile(s.File, append(data, "export X=1\n"...), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := s.Remove(); err != nil {
				t.Fatal(err)
			}
			data, err = os.ReadFile(s.File)
			if err != nil {
				t.Fatal(err)
			}
			want := before
			if want != "" && !strings.HasSuffix(want, "\n") {
				want += "\n"
			}
			if want += "export X=1\n"; string(data) != want {
				t.Errorf("after removing: %q, want %q", data, want)
			}
		})
	}
}

func TestBrokenBlockIsNotTouched(t *testing.T) {
	t.Parallel()
	s := Shell{Name: "bash", File: filepath.Join(t.TempDir(), ".bashrc")}
	content := blockStart + "\nqwe() {\nexport IMPORTANT=1\n"
	if err := os.WriteFile(s.File, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Install() == nil || s.Remove() == nil {
		t.Error("a block without an end was accepted")
	}
	if data, err := os.ReadFile(s.File); err != nil || string(data) != content {
		t.Errorf("file = %q, %v", data, err)
	}
}

func TestShellFiles(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".profile"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"ZDOTDIR": "/zsh", "XDG_CONFIG_HOME": "/config"}
	want := map[string][]string{
		"linux":  {home + "/.bashrc", "/zsh/.zshrc", "/config/fish/conf.d/qwe.fish"},
		"darwin": {home + "/.profile", "/zsh/.zshrc", "/config/fish/conf.d/qwe.fish"},
	}
	for goos, files := range want {
		for i, s := range Shells(home, goos, func(k string) string { return env[k] }) {
			if s.File != files[i] {
				t.Errorf("%s on %s = %s, want %s", s.Name, goos, s.File, files[i])
			}
		}
	}
}
