package workspace

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rigelcarbajal/qwe/internal/store"
	"github.com/rigelcarbajal/qwe/internal/transfer"
)

// Problem is something Diagnose found.
type Problem struct {
	Detail string `json:"detail"`
	// Fix says what Repair will do. Without it, Hint says what the user can do.
	Fix  string `json:"fix,omitempty"`
	Hint string `json:"hint,omitempty"`

	repair func() error
}

// Diagnose looks for problems and changes nothing.
func (w *Workspace) Diagnose() ([]Problem, error) {
	st, err := w.read()
	if err != nil {
		return nil, err
	}
	return st.diagnose()
}

// Repair fixes every problem that has a fix and returns them.
func (w *Workspace) Repair(ctx context.Context) ([]Problem, error) {
	var fixed []Problem
	err := w.change(ctx, func(st *state) error {
		found, err := st.diagnose()
		if err != nil {
			return err
		}
		for _, p := range found {
			if p.repair == nil {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if !w.DryRun {
				if err := p.repair(); err != nil {
					return fmt.Errorf("%s: %w", p.Detail, err)
				}
			}
			fixed = append(fixed, p)
		}
		return nil
	})
	return fixed, err
}

func (st *state) diagnose() ([]Problem, error) {
	var found []Problem
	for _, s := range st.spaces {
		if !s.Available {
			found = append(found, Problem{
				Detail: fmt.Sprintf("the space %s is unavailable: %s", s.Name, s.Path),
				Hint:   "Connect its disk, or forget it: qwe space untrack " + s.Name,
			})
			continue
		}
		for _, file := range s.broken {
			found = append(found, Problem{Detail: "damaged or incomplete file: " + file, Hint: "Check it, then delete it by hand"})
		}
		leftovers, err := leftovers(s)
		if err != nil {
			return nil, err
		}
		found = append(found, leftovers...)
	}
	return append(found, st.duplicates()...), nil
}

// leftovers finds the work folders of interrupted commands.
func leftovers(s *Space) ([]Problem, error) {
	entries, err := os.ReadDir(s.Path)
	if err != nil {
		return nil, err
	}
	var found []Problem
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), stagePrefix) {
			continue
		}
		dir := filepath.Join(s.Path, e.Name())
		found = append(found, Problem{
			Detail: "an interrupted command left " + dir,
			Fix:    "delete it",
			repair: func() error { return transfer.Remove(dir) },
		})
	}
	return found, nil
}

// duplicates finds projects that share an ID, because a folder was copied by
// hand, or a number, because two computers were merged. The oldest keeps it.
func (st *state) duplicates() []Problem {
	projects := slices.SortedStableFunc(st.projects(), func(a, b Project) int {
		return cmp.Or(
			cmp.Compare(a.State, b.State),
			a.Created.Compare(b.Created),
			markerDate(a).Compare(markerDate(b)),
			cmp.Compare(len(a.Name), len(b.Name)),
		)
	})
	var found []Problem
	ids, numbers := map[string]Project{}, map[int]Project{}
	for _, p := range projects {
		twin, sameID := ids[p.ID]
		if sameID && twin.State == Active && p.State == Archived {
			found = append(found, Problem{
				Detail: fmt.Sprintf("%s/%s is both active and archived", p.Space, p.Name),
				Hint:   fmt.Sprintf("If the archived copy is not needed: qwe rm %d", p.Number),
			})
			continue
		}
		what := "ID"
		if !sameID {
			if twin, what = numbers[p.Number], "number"; twin.ID == "" {
				ids[p.ID], numbers[p.Number] = p, p
				continue
			}
		}
		id := p.ID
		if sameID {
			id = store.NewID()
		}
		found = append(found, Problem{
			Detail: fmt.Sprintf("%s/%s has the same %s as %s/%s", p.Space, p.Name, what, twin.Space, twin.Name),
			Fix:    fmt.Sprintf("give %s/%s its own", p.Space, p.Name),
			repair: func() error { return st.reidentify(p, id) },
		})
	}
	return found
}

func markerDate(p Project) (t time.Time) {
	path := p.Path
	if p.State == Active {
		path = filepath.Join(path, store.MarkerFile)
	}
	if info, err := os.Lstat(path); err == nil {
		t = info.ModTime()
	}
	return t
}

func (st *state) reidentify(p Project, id string) error {
	number, err := st.takeNumbers(1)
	if err != nil {
		return err
	}
	if p.State == Active {
		return store.WriteMarker(p.Path, store.Marker{ID: id, Number: number, Created: p.Created})
	}
	space, err := st.space(p.Space)
	if err != nil {
		return err
	}
	if id == p.ID {
		p.meta.Number = number
		return store.WriteMeta(space.Path, p.meta)
	}
	return store.ReidentifyArchive(space.Path, p.meta, id, number)
}
