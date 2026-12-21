// Package workspace holds the rules of qwe: naming, lookup, the project
// lifecycle and conflicts.
package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rigelcarbajal/qwe/internal/store"
)

// Workspace is every space of one user.
type Workspace struct {
	Home      string
	ConfigDir string
	// Cwd decides the current space.
	Cwd string
	// DryRun makes every operation check and report, but change nothing.
	DryRun bool
	// Progress receives the advance of long operations.
	Progress func(name string, done, total int64)
}

// State tells active and archived projects apart.
type State string

// The states of a project.
const (
	Active   State = "active"
	Archived State = "archived"
)

// Project is a tracked folder or its archive.
type Project struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Name   string `json:"name"`
	Space  string `json:"space"`
	// Path is the project folder, or the archive file when archived.
	Path    string    `json:"path"`
	State   State     `json:"state"`
	Created time.Time `json:"created"`
	// Size and Modified are known for archived projects and after Measure.
	Size     int64     `json:"size,omitzero"`
	Modified time.Time `json:"modified,omitzero"`

	meta store.Meta
}

// Space is a registered folder and what it holds.
type Space struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Default   bool      `json:"default"`
	Available bool      `json:"available"`
	Projects  []Project `json:"projects"`
	Untracked []string  `json:"untracked"`

	files  int
	broken []string
}

func (s *Space) join(name string) string { return filepath.Join(s.Path, name) }

// state is the configuration and the disk at one moment.
type state struct {
	*Workspace
	cfg    store.Config
	spaces []*Space
}

func (w *Workspace) read() (*state, error) {
	cfg, err := store.LoadConfig(w.ConfigDir)
	if err != nil {
		return nil, err
	}
	st := &state{Workspace: w, cfg: cfg}
	for _, s := range cfg.Spaces {
		space, err := scan(s)
		if err != nil {
			return nil, err
		}
		space.Default = s.Name == cfg.Default
		st.spaces = append(st.spaces, &space)
	}
	return st, nil
}

// change runs fn on a fresh state while no other qwe command can make changes.
func (w *Workspace) change(ctx context.Context, fn func(*state) error) (err error) {
	if !w.DryRun {
		release, err := store.Lock(ctx, w.ConfigDir)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, release()) }()
	}
	st, err := w.read()
	if err != nil {
		return err
	}
	return fn(st)
}

func (st *state) save() error {
	if st.DryRun {
		return nil
	}
	return store.SaveConfig(st.ConfigDir, st.cfg)
}

// takeNumbers reserves n consecutive numbers and returns the first. They are
// saved before use, so an interrupted command never leads to a reused number.
func (st *state) takeNumbers(n int) (int, error) {
	st.raiseLastNumber()
	first := st.cfg.LastNumber + 1
	if first > store.MaxNumber-n {
		return 0, errors.New("no project numbers left")
	}
	st.cfg.LastNumber += n
	return first, st.save()
}

func (st *state) raiseLastNumber() {
	for p := range st.projects() {
		st.cfg.LastNumber = max(st.cfg.LastNumber, p.Number)
	}
}

func (st *state) newMarker() (store.Marker, error) {
	number, err := st.takeNumbers(1)
	return store.Marker{ID: store.NewID(), Number: number, Created: now()}, err
}

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }

// track returns a callback that adds up progress towards total.
func (w *Workspace) track(name string, total int64) func(int64) {
	var done int64
	return func(n int64) {
		done += n
		if w.Progress != nil {
			w.Progress(name, done, total)
		}
	}
}

// resolve follows symlinks so that two spellings of a path compare equal. The
// last parts of the path may not exist yet.
func resolve(path string) string {
	target, err := filepath.EvalSymlinks(path)
	if err == nil {
		return target
	}
	if parent := filepath.Dir(path); parent != path {
		return filepath.Join(resolve(parent), filepath.Base(path))
	}
	return path
}

// samePath asks the disk, because some ignore letter case or how accents are
// encoded. Both paths must be resolved.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	first, err := os.Lstat(a)
	if err != nil {
		return false
	}
	second, err := os.Lstat(b)
	return err == nil && os.SameFile(first, second)
}

// relative returns the path from dir to path, if path is dir or is inside it.
func relative(dir, path string) (string, bool) {
	dir, path = resolve(dir), resolve(path)
	for rel := "."; ; {
		if samePath(dir, path) {
			return rel, true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", false
		}
		rel, path = filepath.Join(filepath.Base(path), rel), parent
	}
}

func within(dir, path string) bool {
	_, ok := relative(dir, path)
	return ok
}

// sameName reports whether name leads to the file or folder at path, by the
// rules of its disk.
func sameName(path, name string) bool {
	return filepath.Base(name) == name && samePath(filepath.Join(filepath.Dir(path), name), path)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// abs makes a path the user typed absolute.
func (w *Workspace) abs(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(w.Cwd, path)
}

func hidden(name string) bool { return strings.HasPrefix(name, ".") }
