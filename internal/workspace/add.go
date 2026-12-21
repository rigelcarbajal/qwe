package workspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rigelcarbajal/qwe/internal/store"
	"github.com/rigelcarbajal/qwe/internal/transfer"
)

// Added is the result of Add.
type Added struct {
	Project Project `json:"project"`
	// Already is true when the folder was tracked before.
	Already bool `json:"already_tracked"`
	// From is where the folder was, if it was moved or copied.
	From string `json:"from,omitempty"`
}

// Add tracks a folder. One outside every space is moved into a space first, or
// copied if keep is true.
func (w *Workspace) Add(ctx context.Context, folder, dest string, keep bool) (Added, error) {
	var a Added
	err := w.change(ctx, func(st *state) error {
		src, err := w.source(folder)
		if err != nil {
			return err
		}
		home := st.holding(src)
		marker, err := store.ReadMarker(src)
		if errors.Is(err, store.ErrInvalid) {
			return fail(ErrConflict, "Delete that file, then try again", "%s has a damaged .qwe file", src)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err == nil && home != nil && !keep {
			a = Added{Project: active(home, filepath.Base(src), marker), Already: true}
			return nil
		}
		inPlace := home != nil && !keep && dest == ""
		space, name := home, filepath.Base(src)
		if !inPlace {
			if err := st.movable(src, home != nil || keep); err != nil {
				return err
			}
			if space == nil {
				space = st.fallback()
			}
			if space, name, err = st.destination(dest, space, name); err != nil {
				return err
			}
			if err := checkFree("", space, name, "Choose another name: qwe add "+folder+" "+space.Name+"/<name>"); err != nil {
				return err
			}
			a.From = src
		}
		if err := checkName(name); err != nil {
			return err
		}
		if marker, err = st.newMarker(); err != nil {
			return err
		}
		a.Project = active(space, name, marker)
		switch {
		case w.DryRun:
			return nil
		case inPlace:
			return store.WriteMarker(src, marker)
		case keep:
			return w.copyInto(ctx, src, space, name, marker)
		}
		return w.adopt(ctx, src, space, name, marker)
	})
	return a, err
}

// adopt moves an untracked folder into a space.
func (w *Workspace) adopt(ctx context.Context, src string, s *Space, name string, m store.Marker) error {
	if err := store.WriteMarker(src, m); err != nil {
		return err
	}
	copied, err := w.moveInto(ctx, src, s, name, m)
	if err != nil {
		return errors.Join(err, store.RemoveMarker(src))
	}
	if copied {
		return leftover(name+" was added", transfer.Remove(src))
	}
	return nil
}

// source checks that the user pointed to a real folder and resolves the path
// that leads to it.
func (w *Workspace) source(folder string) (string, error) {
	path := w.abs(folder)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fail(ErrNotFound, "", "%s does not exist", path)
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fail(ErrUsage, "To bring in a .zip or .tar.gz file, run: qwe import <file>", "%s is not a folder", path)
	}
	return filepath.Join(resolve(filepath.Dir(path)), filepath.Base(path)), nil
}

// holding returns the space that has path directly inside, or nil.
func (st *state) holding(path string) *Space {
	for _, s := range st.spaces {
		if s.Available && samePath(resolve(s.Path), filepath.Dir(path)) {
			return s
		}
	}
	return nil
}

// movable refuses folders that hold more than a project. Set inside when the
// folder may already be inside a space.
func (st *state) movable(src string, inside bool) error {
	switch {
	case src == filepath.Dir(src):
		return fail(ErrUsage, "", "a disk root cannot be a project")
	case within(src, st.Home):
		return fail(ErrUsage, "", "%s contains your home folder", src)
	case within(src, st.ConfigDir):
		return fail(ErrUsage, "", "%s contains the qwe configuration", src)
	}
	for _, s := range st.spaces {
		if within(src, s.Path) {
			return fail(ErrUsage, "", "%s contains the space %s", src, s.Name)
		}
		if !inside && within(s.Path, src) {
			return fail(ErrUsage, "Copy it instead: qwe add <folder> --copy",
				"%s is inside a project or folder of the space %s", src, s.Name)
		}
	}
	return nil
}
