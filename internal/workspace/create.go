package workspace

import (
	"context"
	"errors"
	"os"

	"github.com/rigelcarbajal/qwe/internal/store"
)

// Created is the result of New.
type Created struct {
	Project Project `json:"project"`
	// ArchivedToo reports an archived project with the same name.
	ArchivedToo bool `json:"archived_with_same_name"`
}

// New creates an empty project from "name" or "space/name".
func (w *Workspace) New(ctx context.Context, arg string) (Created, error) {
	var c Created
	err := w.change(ctx, func(st *state) error {
		space, name, err := st.destination(arg, st.current(), "")
		if err != nil {
			return err
		}
		if err := checkFree("", space, name, ""); err != nil {
			return err
		}
		for _, p := range space.Projects {
			c.ArchivedToo = c.ArchivedToo || p.Name == name
		}
		m, err := st.newMarker()
		if err != nil {
			return err
		}
		c.Project = active(space, name, m)
		if w.DryRun {
			return nil
		}
		if err := os.Mkdir(c.Project.Path, 0o755); err != nil { //nolint:gosec // Same as mkdir.
			return err
		}
		if err := store.WriteMarker(c.Project.Path, m); err != nil {
			return errors.Join(err, os.Remove(c.Project.Path))
		}
		return nil
	})
	return c, err
}

func active(s *Space, name string, m store.Marker) Project {
	return Project{
		ID: m.ID, Number: m.Number, Name: name, Space: s.Name,
		Path: s.join(name), State: Active, Created: m.Created,
	}
}
