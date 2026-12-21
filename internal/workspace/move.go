package workspace

import (
	"context"

	"github.com/rigelcarbajal/qwe/internal/store"
)

// Moved is the result of Move.
type Moved struct {
	Project Project `json:"project"`
	// From is the project before the change.
	From Project `json:"from"`
	// Unchanged is true when it was already there.
	Unchanged bool `json:"unchanged"`
}

// Move moves or renames a project. It keeps its number.
func (w *Workspace) Move(ctx context.Context, ref, dest string) (Moved, error) {
	var r Moved
	err := w.change(ctx, func(st *state) error {
		p, err := st.find(ref, Active)
		if err != nil {
			return err
		}
		from, err := st.space(p.Space)
		if err != nil {
			return err
		}
		to, name, err := st.destination(dest, from, p.Name)
		if err != nil {
			return err
		}
		m := store.Marker{ID: p.ID, Number: p.Number, Created: p.Created}
		r = Moved{Project: active(to, name, m), From: p}
		if r.Project.Path == p.Path {
			r.Unchanged = true
			return nil
		}
		if err := checkFree(p.Path, to, name, "Choose another name: qwe mv "+ref+" "+to.Name+"/<name>"); err != nil {
			return err
		}
		if w.DryRun {
			return nil
		}
		copied, err := w.moveInto(ctx, p.Path, to, name, m)
		if err != nil || !copied {
			return err
		}
		return leftover(name+" was moved", discardOriginal(from, p.Path))
	})
	return r, err
}

// Untrack stops managing a project and leaves its folder alone.
func (w *Workspace) Untrack(ctx context.Context, ref string) (Project, error) {
	var p Project
	err := w.change(ctx, func(st *state) (err error) {
		if p, err = st.find(ref, Active); err != nil {
			return err
		}
		// The number stays retired even if the configuration never saw it.
		st.raiseLastNumber()
		if err := st.save(); err != nil || w.DryRun {
			return err
		}
		return store.RemoveMarker(p.Path)
	})
	return p, err
}
