package workspace

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/rigelcarbajal/qwe/internal/store"
)

// scan reads the markers directly inside a space. Symlinks are ignored.
func scan(s store.Space) (Space, error) {
	space := Space{Name: s.Name, Path: s.Path}
	entries, err := os.ReadDir(s.Path)
	if err != nil {
		// A disconnected disk is not a reason to fail or to forget the space.
		return space, nil //nolint:nilerr // Reported as unavailable.
	}
	space.Available = true
	for _, e := range entries {
		switch {
		case hidden(e.Name()):
			continue
		case !e.IsDir():
			space.files++
			continue
		}
		path := space.join(e.Name())
		m, err := store.ReadMarker(path)
		if err != nil {
			space.Untracked = append(space.Untracked, e.Name())
			if !errors.Is(err, fs.ErrNotExist) {
				space.broken = append(space.broken, filepath.Join(path, store.MarkerFile))
			}
			continue
		}
		space.Projects = append(space.Projects, Project{
			ID: m.ID, Number: m.Number, Name: e.Name(), Space: s.Name,
			Path: path, State: Active, Created: m.Created,
		})
	}
	archives, err := store.ListArchives(s.Path)
	if err != nil {
		return space, err
	}
	space.broken = append(space.broken, archives.Broken...)
	for _, m := range archives.Metas {
		space.Projects = append(space.Projects, Project{
			ID: m.ID, Number: m.Number, Name: m.Name, Space: s.Name,
			Path: store.ArchivePath(s.Path, m.ID), State: Archived, Created: m.Created,
			Size: m.Packed, Modified: m.Modified, meta: m,
		})
	}
	slices.SortFunc(space.Projects, func(a, b Project) int {
		return cmp.Or(cmp.Compare(a.State, b.State), cmp.Compare(a.Number, b.Number))
	})
	return space, nil
}

// projects iterates over every project of every available space.
func (st *state) projects() iter.Seq[Project] {
	return func(yield func(Project) bool) {
		for _, s := range st.spaces {
			for _, p := range s.Projects {
				if !yield(p) {
					return
				}
			}
		}
	}
}

// List returns every space with its projects, active ones first.
func (w *Workspace) List() ([]*Space, error) {
	st, err := w.read()
	if err != nil {
		return nil, err
	}
	return st.spaces, nil
}

// Measure fills in the size and last change of the active projects.
func Measure(ctx context.Context, projects []Project) error {
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	errs := make([]error, len(projects))
	for i := range projects {
		p := &projects[i]
		if p.State != Active {
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			p.Size, p.Modified, errs[i] = measure(ctx, p.Path)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// measure adds up the files in a tree and finds the latest change. The marker
// does not count: qwe wrote it, not the user.
func measure(ctx context.Context, dir string) (size int64, modified time.Time, err error) {
	marker := filepath.Join(dir, store.MarkerFile)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err := cmp.Or(err, ctx.Err()); err != nil {
			return err
		}
		if d.IsDir() || path == marker {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			size += info.Size()
		}
		if info.ModTime().After(modified) {
			modified = info.ModTime()
		}
		return nil
	})
	if err == nil && modified.IsZero() {
		var info fs.FileInfo
		if info, err = os.Stat(dir); err == nil {
			modified = info.ModTime()
		}
	}
	return size, modified.UTC(), err
}
