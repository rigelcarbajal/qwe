package workspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/rigelcarbajal/qwe/internal/store"
)

// Skipped is something an operation left alone, and why.
type Skipped struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// SpaceAdded is the result of AddSpace.
type SpaceAdded struct {
	Space   *Space    `json:"space"`
	New     bool      `json:"new"`
	Tracked []Project `json:"tracked"`
	Skipped []Skipped `json:"skipped"`
}

// AddSpace registers a folder as a space. With all, it also tracks the folders
// inside. Repeating it is safe.
func (w *Workspace) AddSpace(ctx context.Context, folder, name string, all bool) (SpaceAdded, error) {
	var r SpaceAdded
	err := w.change(ctx, func(st *state) error {
		path := w.abs(folder)
		if r.Space = st.registered(path); r.Space == nil {
			r.New = true
			if name == "" {
				name = filepath.Base(path)
			}
			var err error
			if r.Space, err = st.register(path, name); err != nil {
				return err
			}
		} else if name != "" && name != r.Space.Name {
			return fail(ErrConflict, "", "%s is already the space %s", path, r.Space.Name)
		}
		if !r.Space.Available {
			return unavailable(r.Space)
		}
		if !all {
			return nil
		}
		return st.trackAll(ctx, &r)
	})
	return r, err
}

// registered returns the space at path, or nil.
func (st *state) registered(path string) *Space {
	for _, s := range st.spaces {
		if samePath(resolve(s.Path), resolve(path)) {
			return s
		}
	}
	return nil
}

// register adds a space to the configuration and creates its folder.
func (st *state) register(path, name string) (*Space, error) {
	if within(path, st.Home) {
		return nil, fail(ErrUsage, "Use a folder inside it, such as ~/projects", "%s cannot be a space: it holds your home folder", path)
	}
	if err := checkName(name); err != nil {
		return nil, err
	}
	for _, s := range st.spaces {
		if s.Name == name {
			return nil, fail(ErrConflict, "Choose another name with --name", "the space %s already exists: %s", name, s.Path)
		}
		if within(s.Path, path) || within(path, s.Path) {
			return nil, fail(ErrConflict, "", "spaces cannot be nested, and %s overlaps the space %s", path, s.Name)
		}
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !st.DryRun {
			err = os.MkdirAll(path, 0o755) //nolint:gosec // Same as mkdir.
		} else {
			err = nil
		}
	case err == nil && !info.IsDir():
		err = fail(ErrUsage, "", "%s is not a folder", path)
	}
	if err != nil {
		return nil, err
	}
	entry := store.Space{Name: name, Path: path}
	space, err := scan(entry)
	if err != nil {
		return nil, err
	}
	// In a dry run the folder may not exist yet.
	space.Available = space.Available || st.DryRun
	if len(st.spaces) == 0 {
		st.cfg.Default, space.Default = name, true
	}
	st.cfg.Spaces = append(st.cfg.Spaces, entry)
	st.spaces = append(st.spaces, &space)
	st.raiseLastNumber()
	return &space, st.save()
}

func (st *state) trackAll(ctx context.Context, r *SpaceAdded) error {
	number, err := st.takeNumbers(len(r.Space.Untracked))
	if err != nil {
		return err
	}
	untracked := r.Space.Untracked
	r.Space.Untracked = nil
	for _, name := range untracked {
		if err := ctx.Err(); err != nil {
			return err
		}
		m := store.Marker{ID: store.NewID(), Number: number, Created: now()}
		if err := st.trackInPlace(r.Space, name, m); err != nil {
			r.Space.Untracked = append(r.Space.Untracked, name)
			r.Skipped = append(r.Skipped, Skipped{Name: name, Reason: err.Error()})
			continue
		}
		number++
		p := active(r.Space, name, m)
		r.Tracked = append(r.Tracked, p)
		r.Space.Projects = append(r.Space.Projects, p)
	}
	return nil
}

func (st *state) trackInPlace(s *Space, name string, m store.Marker) error {
	if err := checkName(name); err != nil {
		return err
	}
	if slices.Contains(s.broken, filepath.Join(s.join(name), store.MarkerFile)) {
		return fail(ErrConflict, "", "it has a damaged .qwe file")
	}
	if st.DryRun {
		return nil
	}
	return store.WriteMarker(s.join(name), m)
}

// SetDefault chooses the default space.
func (w *Workspace) SetDefault(ctx context.Context, name string) (*Space, error) {
	var space *Space
	err := w.change(ctx, func(st *state) (err error) {
		if space, err = st.space(name); err != nil {
			return err
		}
		st.cfg.Default, space.Default = space.Name, true
		return st.save()
	})
	return space, err
}

// UntrackSpace forgets a space and deletes nothing.
func (w *Workspace) UntrackSpace(ctx context.Context, name string) (*Space, error) {
	var space *Space
	err := w.change(ctx, func(st *state) (err error) {
		if space, err = st.space(name); err != nil {
			return err
		}
		st.raiseLastNumber()
		st.cfg.Spaces = slices.DeleteFunc(st.cfg.Spaces, func(s store.Space) bool { return s.Name == space.Name })
		if space.Default {
			st.cfg.Default = ""
		}
		return st.save()
	})
	return space, err
}

// Forget deletes the configuration, the last step of uninstalling.
func (w *Workspace) Forget() error { return store.RemoveConfig(w.ConfigDir) }

// Unmark removes the markers of every active project.
func (w *Workspace) Unmark(ctx context.Context) error {
	return w.change(ctx, func(st *state) error {
		var errs []error
		for p := range st.projects() {
			if p.State == Active && !w.DryRun {
				errs = append(errs, store.RemoveMarker(p.Path))
			}
		}
		return errors.Join(errs...)
	})
}
