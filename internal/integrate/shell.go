// Package integrate manages the files qwe adds to other tools: the shell
// function behind "qwe go" and the agent skill.
package integrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/store"
)

const (
	blockStart = "# >>> qwe >>>"
	blockEnd   = "# <<< qwe <<<"
)

// A program cannot change the folder of the shell that runs it, so "qwe go"
// prints a path and this function goes there. Other output passes through.
const posixFunction = `qwe() {
  if [ "${1-}" != go ]; then
    command qwe "$@"
    return
  fi
  local out
  out="$(command qwe "$@")" || return
  if [ -d "$out" ]; then
    builtin cd -- "$out"
  elif [ -n "$out" ]; then
    printf '%s\n' "$out"
  fi
}
`

const fishFunction = `function qwe --description 'Organize project folders'
  if test "$argv[1]" != go
    command qwe $argv
    return
  end
  set -l out (command qwe $argv)
  or return
  if test -d "$out"
    builtin cd -- "$out"
  else if test -n "$out"
    printf '%s\n' $out
  end
end
`

// Shell is a shell startup file that can hold the function.
type Shell struct {
	Name string `json:"name"`
	File string `json:"file"`
}

// Shells returns the supported shells and the file each one reads.
func Shells(home, goos string, getenv func(string) string) []Shell {
	bash := filepath.Join(home, ".bashrc")
	if goos == "darwin" {
		bash = bashLogin(home)
	}
	zsh := getenv("ZDOTDIR")
	if zsh == "" {
		zsh = home
	}
	config := getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	return []Shell{
		{Name: "bash", File: bash},
		{Name: "zsh", File: filepath.Join(zsh, ".zshrc")},
		{Name: "fish", File: filepath.Join(config, "fish", "conf.d", "qwe.fish")},
	}
}

// bashLogin picks the file macOS terminals read: the first that exists hides
// the others, so creating a new one could disable the user's own.
func bashLogin(home string) string {
	for _, name := range []string{".bash_profile", ".bash_login", ".profile"} {
		if path := filepath.Join(home, name); exists(path) {
			return path
		}
	}
	return filepath.Join(home, ".bash_profile")
}

func (s Shell) block() string {
	body := posixFunction
	if s.Name == "fish" {
		body = fishFunction
	}
	return blockStart + "\n" + body + blockEnd + "\n"
}

// Installed reports whether the current version of the function is in place.
func (s Shell) Installed() bool {
	data, err := os.ReadFile(s.File)
	return err == nil && strings.Contains(string(data), s.block())
}

// Present reports whether any version of the function is in place.
func (s Shell) Present() bool {
	data, err := os.ReadFile(s.File)
	return err == nil && strings.Contains(string(data), blockStart)
}

// Install adds the function or updates it, and keeps the rest of the file.
func (s Shell) Install() error {
	before, after, err := s.split()
	if err != nil {
		return err
	}
	if before != "" && !strings.HasSuffix(before, "\n") {
		before += "\n"
	}
	// Remove takes this blank line out again.
	if before != "" && !s.Present() {
		before += "\n"
	}
	if err := os.MkdirAll(filepath.Dir(s.File), 0o755); err != nil { //nolint:gosec // Same as the shell does.
		return err
	}
	return store.WriteFile(s.File, []byte(before+s.block()+after), 0o644)
}

// Remove takes the function out. A file left empty is deleted.
func (s Shell) Remove() error {
	if !s.Present() {
		return nil
	}
	before, after, err := s.split()
	if err != nil {
		return err
	}
	if strings.HasSuffix(before, "\n\n") {
		before = before[:len(before)-1]
	}
	if before+after == "" {
		return os.Remove(s.File)
	}
	return store.WriteFile(s.File, []byte(before+after), 0o644)
}

// split returns the file without the block qwe manages.
func (s Shell) split() (before, after string, err error) {
	data, err := os.ReadFile(s.File)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	before, rest, found := strings.Cut(string(data), blockStart+"\n")
	if !found {
		return before, "", nil
	}
	_, after, found = strings.Cut(rest, blockEnd+"\n")
	if !found {
		return "", "", fmt.Errorf("%s: the qwe block has no end line %q; fix it by hand", s.File, blockEnd)
	}
	return before, after, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
