package workspace

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/archive"
	"github.com/rigelcarbajal/qwe/internal/store"
)

// ExportOptions says what to export and where.
type ExportOptions struct {
	// Items are project references and spaces such as "work/".
	Items  []string
	All    bool
	Folder string
	// Slim leaves out folders that can be regenerated.
	Slim bool
}

// Exported is the result of Export.
type Exported struct {
	File     string    `json:"file"`
	Size     int64     `json:"size,omitzero"`
	Projects []Project `json:"projects"`
	// Omitted lists folders left out by Slim.
	Omitted []string `json:"omitted"`
	// NotIncluded lists untracked folders, loose files and unavailable spaces.
	NotIncluded []Skipped `json:"not_included"`
}

// selection is what an export holds.
type selection struct {
	manifest manifest
	projects []Project
	left     []Skipped
	total    int64
}

// Export saves projects to one compressed file and changes nothing else.
func (w *Workspace) Export(ctx context.Context, opts ExportOptions) (Exported, error) {
	var r Exported
	err := w.change(ctx, func(st *state) error {
		folder := w.abs(opts.Folder)
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			return fail(ErrNotFound, "", "the folder %s does not exist", folder)
		}
		sel, err := st.choose(ctx, opts)
		if err != nil {
			return err
		}
		r.Projects, r.NotIncluded = sel.projects, sel.left
		for _, p := range sel.projects {
			if p.State == Active && within(p.Path, folder) {
				return fail(ErrUsage, "Choose another folder with -o", "%s is inside %s, which is being exported", folder, p.Name)
			}
		}
		r.File = freeName(folder, "qwe-export-"+sel.manifest.Created.Local().Format("2006-01-02"))
		if w.DryRun {
			return nil
		}
		r.Size, r.Omitted, err = w.writeExport(ctx, sel, r.File, opts.Slim)
		return err
	})
	return r, err
}

// freeName finds a file name that is not in use.
func freeName(folder, base string) string {
	path := filepath.Join(folder, base+".tar.gz")
	for i := 2; exists(path); i++ {
		path = filepath.Join(folder, fmt.Sprintf("%s-%d.tar.gz", base, i))
	}
	return path
}

func (st *state) choose(ctx context.Context, opts ExportOptions) (selection, error) {
	sel := selection{manifest: manifest{
		Format: manifestFormat, Version: manifestVersion, Created: now(), Default: st.cfg.Default,
	}}
	items := opts.Items
	if opts.All {
		items = nil
		for _, s := range st.spaces {
			if !s.Available {
				sel.left = append(sel.left, Skipped{Name: s.Name + "/", Reason: "the space is unavailable"})
				continue
			}
			items = append(items, s.Name+"/")
		}
	}
	for _, item := range items {
		if name, ok := strings.CutSuffix(item, "/"); ok {
			space, err := st.space(name)
			if err != nil {
				return sel, err
			}
			if !space.Available {
				return sel, unavailable(space)
			}
			sel.left = append(sel.left, leftOut(space)...)
			sel.projects = append(sel.projects, space.Projects...)
			if err := sel.addSpace(st, name); err != nil {
				return sel, err
			}
			continue
		}
		p, err := st.find(item, Active)
		if errors.Is(err, ErrNotFound) {
			if archived, other := st.find(item, Archived); other == nil {
				p, err = archived, nil
			}
		}
		if err != nil {
			return sel, err
		}
		sel.projects = append(sel.projects, p)
	}
	return sel, sel.describe(ctx, st)
}

// describe fills in the manifest from the chosen projects.
func (sel *selection) describe(ctx context.Context, st *state) error {
	seen := map[string]bool{}
	sel.projects = slices.DeleteFunc(sel.projects, func(p Project) bool {
		dup := seen[p.Path]
		seen[p.Path] = true
		return dup
	})
	ids := map[string]string{}
	for i := range sel.projects {
		p := &sel.projects[i]
		if other, ok := ids[p.ID]; ok {
			return fail(ErrConflict, "Run: qwe doctor", "%s and %s have the same ID", other, p.Path)
		}
		ids[p.ID] = p.Path
		if err := sel.addSpace(st, p.Space); err != nil {
			return err
		}
		meta := p.meta
		if p.State == Active {
			size, modified, err := measure(ctx, p.Path)
			if err != nil {
				return err
			}
			p.Size, p.Modified = size, modified
			meta = store.Meta{
				ID: p.ID, Number: p.Number, Created: p.Created,
				Name: p.Name, Size: size, Modified: modified,
			}
		}
		sel.total += p.Size
		sel.manifest.Projects = append(sel.manifest.Projects, manifestProject{Space: p.Space, State: p.State, Meta: meta})
	}
	return nil
}

func (sel *selection) addSpace(st *state, name string) error {
	if slices.ContainsFunc(sel.manifest.Spaces, func(s manifestSpace) bool { return s.Name == name }) {
		return nil
	}
	space, err := st.space(name)
	if err != nil {
		return err
	}
	sel.manifest.Spaces = append(sel.manifest.Spaces, manifestSpace{Name: name, Path: st.homeRelative(space.Path)})
	return nil
}

func leftOut(s *Space) []Skipped {
	var left []Skipped
	for _, name := range s.Untracked {
		left = append(left, Skipped{Name: s.Name + "/" + name, Reason: "untracked folder"})
	}
	if s.files > 0 {
		left = append(left, Skipped{Name: s.Name + "/", Reason: fmt.Sprintf("loose files: %d", s.files)})
	}
	return left
}

// writeExport writes to a temporary file and claims the final name only when
// the export is complete.
func (w *Workspace) writeExport(ctx context.Context, sel selection, file string, slim bool) (size int64, omitted []string, err error) {
	data, err := json.Marshal(sel.manifest)
	if err != nil {
		return 0, nil, err
	}
	tmp := filepath.Join(filepath.Dir(file), stagePrefix+store.NewID())
	defer func() {
		if rmErr := os.Remove(tmp); !errors.Is(rmErr, fs.ErrNotExist) {
			err = errors.Join(err, rmErr)
		}
	}()
	progress := w.track(filepath.Base(file), sel.total)
	err = writeArchive(tmp, func(out *archive.Writer) error {
		if err := out.AddFile(ctx, manifestFile, int64(len(data)), bytes.NewReader(data)); err != nil {
			return err
		}
		for i, p := range sel.projects {
			name := sel.manifest.Projects[i].entry()
			if p.State == Archived {
				if err := addArchive(ctx, out, name, p.Path, progress); err != nil {
					return err
				}
				continue
			}
			skip := func(folder string) bool {
				if !slim || !regenerable(filepath.Base(folder)) {
					return false
				}
				omitted = append(omitted, folder)
				return true
			}
			if err := out.AddTree(ctx, p.Path, name, skip, progress); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	info, err := os.Stat(tmp)
	if err != nil {
		return 0, nil, err
	}
	// Creating the name first makes sure it was free: rename alone would replace.
	claim, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, nil, err
	}
	if err := cmp.Or(claim.Close(), os.Rename(tmp, file)); err != nil {
		return 0, nil, errors.Join(err, os.Remove(file))
	}
	return info.Size(), omitted, nil
}

func addArchive(ctx context.Context, out *archive.Writer, name, file string, progress func(int64)) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := out.AddFile(ctx, name, info.Size(), f); err != nil {
		return err
	}
	progress(info.Size())
	return nil
}

// regenerable reports folders that a tool recreates on its own. Ambiguous names
// such as "build" or "target" are not here: they may hold real work.
func regenerable(name string) bool {
	switch name {
	case "node_modules", ".venv", "__pycache__", ".tox", ".mypy_cache", ".pytest_cache",
		".ruff_cache", ".gradle", ".next", ".nuxt", ".svelte-kit", ".turbo", ".parcel-cache":
		return true
	}
	return false
}
