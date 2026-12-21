package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/archive"
	"github.com/rigelcarbajal/qwe/internal/store"
	"github.com/rigelcarbajal/qwe/internal/transfer"
)

// Packed is the result of Archive.
type Packed struct {
	Project Project `json:"project"`
	// Before is the size of the folder. Project.Size is the archive's.
	Before int64 `json:"size_before"`
}

// Archive compresses a project, verifies the result and removes the folder.
func (w *Workspace) Archive(ctx context.Context, ref string) (Packed, error) {
	var r Packed
	err := w.change(ctx, func(st *state) error {
		p, err := st.find(ref, Active)
		if err != nil {
			return err
		}
		space, err := st.space(p.Space)
		if err != nil {
			return err
		}
		final := store.ArchivePath(space.Path, p.ID)
		if exists(final) {
			return fail(ErrConflict, "If the archived copy is not needed, run: qwe rm "+ref, "%s already has an archived copy", p.Name)
		}
		size, modified, err := measure(ctx, p.Path)
		if err != nil {
			return err
		}
		r = Packed{Project: p, Before: size}
		r.Project.Path, r.Project.State, r.Project.Modified = final, Archived, modified
		if w.DryRun {
			return nil
		}
		meta := store.Meta{
			ID:       p.ID,
			Number:   p.Number,
			Created:  p.Created,
			Name:     p.Name,
			Archived: now(),
			Modified: modified,
			Size:     size,
		}
		if meta.Packed, err = w.pack(ctx, space, p, meta); err != nil {
			return err
		}
		r.Project.Size = meta.Packed
		return leftover(p.Name+" was archived", discardOriginal(space, p.Path))
	})
	return r, err
}

// pack puts a verified archive of p in its space and returns its size.
func (w *Workspace) pack(ctx context.Context, s *Space, p Project, meta store.Meta) (packed int64, err error) {
	dir, discard, err := stage(s)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, discard()) }()

	file := filepath.Join(dir, "archive.tar.gz")
	progress := w.track(p.Name, 2*meta.Size)
	if err := writeArchive(file, func(out *archive.Writer) error {
		return out.AddTree(ctx, p.Path, p.Name, nil, progress)
	}); err != nil {
		return 0, err
	}
	if meta.SHA256, err = archive.Verify(ctx, file, p.Path, p.Name, progress); err != nil {
		return 0, err
	}
	info, err := os.Stat(file)
	if err != nil {
		return 0, err
	}
	meta.Packed = info.Size()
	return meta.Packed, storeArchive(s, file, meta)
}

// writeArchive creates a private .tar.gz file and flushes it to disk.
func writeArchive(file string, fill func(*archive.Writer) error) (err error) {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	out := archive.NewWriter(f)
	if err := fill(out); err != nil {
		return err
	}
	return errors.Join(out.Close(), f.Sync())
}

// storeArchive moves a finished archive into its place in a space.
func storeArchive(s *Space, file string, meta store.Meta) error {
	if err := store.MakeArchiveDir(s.Path); err != nil {
		return err
	}
	final := store.ArchivePath(s.Path, meta.ID)
	if err := transfer.Rename(file, final); err != nil {
		return err
	}
	if err := store.WriteMeta(s.Path, meta); err != nil {
		return errors.Join(err, os.Remove(final))
	}
	return nil
}

// Restored is the result of Restore.
type Restored struct {
	Project Project `json:"project"`
	// SkippedLinks lists symlinks left out because they point outside an
	// imported project.
	SkippedLinks []string `json:"skipped_links"`
}

// Restore brings an archived project back, under another name if as is set.
func (w *Workspace) Restore(ctx context.Context, ref, as string) (Restored, error) {
	var r Restored
	err := w.change(ctx, func(st *state) error {
		p, err := st.find(ref, Archived)
		if err != nil {
			return err
		}
		space, err := st.space(p.Space)
		if err != nil {
			return err
		}
		name := p.Name
		if as != "" {
			name = as
		}
		if err := checkName(name); err != nil {
			return err
		}
		hint := "Restore it under another name: qwe restore " + ref + " --as <name>"
		if err := checkFree("", space, name, hint); err != nil {
			return err
		}
		r.Project = active(space, name, p.meta.Marker)
		if w.DryRun {
			return nil
		}
		if r.SkippedLinks, err = w.unpack(ctx, space, p, name); err != nil {
			return err
		}
		return store.RemoveArchive(space.Path, p.ID)
	})
	return r, err
}

// unpack extracts an archived project next to its final place, checks it and
// only then makes it visible.
func (w *Workspace) unpack(ctx context.Context, s *Space, p Project, name string) (skipped []string, err error) {
	dir, discard, err := stage(s)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, discard()) }()

	r, err := archive.Open(ctx, p.Path, w.track(p.Name, p.Size))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	folder := filepath.Join(dir, name)
	if skipped, err = extract(r, folder, p.Name, p.meta.Imported); err != nil {
		return nil, err
	}
	if r.SHA256() != p.meta.SHA256 {
		return nil, fmt.Errorf("%s: %w: wrong checksum", p.Path, archive.ErrDamaged)
	}
	return skipped, publish(folder, s, name, p.meta.Marker)
}

// extract writes every entry under the name prefix into a new folder.
func extract(r *archive.Reader, folder, prefix string, strict bool) (skipped []string, err error) {
	x, err := newExtractor(folder, strict)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, x.Close()) }()
	for {
		e, err := r.Next()
		if errors.Is(err, io.EOF) {
			return x.Finish()
		}
		if err != nil {
			return nil, err
		}
		if strict && isJunk(e.Name) {
			continue
		}
		if err := addEntry(x, e, prefix); err != nil {
			return nil, err
		}
	}
}

func newExtractor(folder string, strict bool) (*archive.Extractor, error) {
	if err := os.Mkdir(folder, 0o700); err != nil {
		return nil, err
	}
	return archive.NewExtractor(folder, strict)
}

// addEntry extracts an entry relative to prefix. qwe writes the marker itself,
// so the one in the archive is ignored.
func addEntry(x *archive.Extractor, e *archive.Entry, prefix string) error {
	var ok bool
	if e.Name, ok = below(prefix, e.Name); !ok {
		return fmt.Errorf("%w: unexpected entry %q", archive.ErrUnsafe, e.Name)
	}
	if e.Name == store.MarkerFile {
		return nil
	}
	if e.HardLink != "" {
		if e.HardLink, ok = below(prefix, e.HardLink); !ok {
			return fmt.Errorf("%w: unexpected link to %q", archive.ErrUnsafe, e.HardLink)
		}
	}
	return x.Add(e)
}

// below returns name relative to prefix. An empty prefix holds everything.
func below(prefix, name string) (string, bool) {
	if prefix == "" {
		return name, true
	}
	if name == prefix {
		return ".", true
	}
	rel, ok := strings.CutPrefix(name, prefix+"/")
	if !ok {
		return name, false
	}
	return rel, true
}

// publish makes an extracted folder a project of a space.
func publish(folder string, s *Space, name string, m store.Marker) error {
	if err := store.WriteMarker(folder, m); err != nil {
		return err
	}
	if err := transfer.Sync(folder); err != nil {
		return err
	}
	return transfer.Rename(folder, s.join(name))
}

// Delete permanently deletes an archived project.
func (w *Workspace) Delete(ctx context.Context, ref string) (Project, error) {
	var p Project
	err := w.change(ctx, func(st *state) (err error) {
		if p, err = st.find(ref, Archived); err != nil {
			return err
		}
		st.raiseLastNumber()
		if err := st.save(); err != nil || w.DryRun {
			return err
		}
		space, err := st.space(p.Space)
		if err != nil {
			return err
		}
		return store.RemoveArchive(space.Path, p.ID)
	})
	return p, err
}
