package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/archive"
	"github.com/rigelcarbajal/qwe/internal/store"
	"github.com/rigelcarbajal/qwe/internal/transfer"
)

// Imported is the result of Import.
type Imported struct {
	Projects []ImportedProject `json:"projects"`
	// NewSpaces lists the spaces it had to create.
	NewSpaces []*Space `json:"new_spaces"`
	// Conflicts counts projects left out because their name was not available.
	Conflicts int `json:"conflicts"`
}

// ImportedProject is the outcome for one project.
type ImportedProject struct {
	Project Project `json:"project"`
	// Skipped says why the project was left out. It is empty if it came in.
	Skipped string `json:"skipped,omitempty"`
	// OldNumber is set when the number was already in use.
	OldNumber int `json:"old_number,omitzero"`
	// SkippedLinks lists symlinks left out because they point outside.
	SkippedLinks []string `json:"skipped_links"`

	meta store.Meta
}

// Import brings in a file made by Export, or any .zip or .tar.gz of a project.
// It reads the file twice: the first pass proves that all of it is complete
// and safe before the second one writes anything.
func (w *Workspace) Import(ctx context.Context, file, dest string) (Imported, error) {
	var r Imported
	err := w.change(ctx, func(st *state) error {
		file = w.abs(file)
		info, err := os.Stat(file)
		if err != nil {
			return fail(ErrNotFound, "", "%s does not exist", file)
		}
		progress := w.track(filepath.Base(file), 2*info.Size())
		c, err := inspect(ctx, file, progress)
		if errors.Is(err, archive.ErrFormat) {
			return fail(ErrUsage, "", "%s is not a .zip or .tar.gz file", file)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		im := &importer{state: st, ctx: ctx, file: file, progress: progress, result: &r}
		if c.manifest == nil {
			return im.plain(c, dest)
		}
		return im.export(c.manifest, dest)
	})
	return r, err
}

// contents is what the first pass learns about a file.
type contents struct {
	manifest *manifest
	// top is the only top-level folder, or empty if there are several items.
	top string
}

// isJunk reports the folder that macOS adds to the .zip files it makes.
func isJunk(name string) bool {
	top, _, _ := strings.Cut(name, "/")
	return top == "__MACOSX"
}

func inspect(ctx context.Context, file string, progress func(int64)) (c contents, err error) {
	r, err := archive.Open(ctx, file, progress)
	if err != nil {
		return c, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	single := true
	missing := map[string]bool{}
	for first := true; ; first = false {
		e, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return c, err
		}
		if first && e.Name == manifestFile && e.Size <= maxManifest {
			data, err := io.ReadAll(e.Body)
			if err != nil {
				return c, err
			}
			if c.manifest = parseManifest(data); c.manifest == nil {
				continue
			}
			if missing, err = c.manifest.entries(); err != nil {
				return c, err
			}
			continue
		}
		if c.manifest != nil {
			project := projectEntry(e.Name)
			if _, ok := missing[project]; !ok {
				return c, fmt.Errorf("%w: unexpected entry %q", archive.ErrUnsafe, e.Name)
			}
			missing[project] = false
		}
		top, _, nested := strings.Cut(e.Name, "/")
		if !isJunk(e.Name) && e.Name != "." {
			single = single && (nested || e.Mode.IsDir()) && (c.top == "" || c.top == top)
			c.top = top
		}
		if _, err := io.Copy(io.Discard, e.Body); err != nil {
			return c, err
		}
	}
	if !single {
		c.top = ""
	}
	for project, absent := range missing {
		if absent {
			return c, fmt.Errorf("%w: %s is missing", archive.ErrDamaged, project)
		}
	}
	return c, nil
}

type importer struct {
	*state
	ctx      context.Context
	file     string
	progress func(int64)
	result   *Imported
}

// plain imports an ordinary archive as one new project.
func (im *importer) plain(c contents, dest string) error {
	name := c.top
	if name == "" {
		name = filepath.Base(im.file)
		for _, ext := range []string{".zip", ".tgz", ".tar.gz"} {
			name = strings.TrimSuffix(name, ext)
		}
	}
	space, name, err := im.destination(dest, im.fallback(), name)
	if err != nil {
		return err
	}
	hint := "Choose another name: qwe import <file> " + space.Name + "/<name>"
	if err := checkFree("", space, name, hint); err != nil {
		return err
	}
	m, err := im.newMarker()
	if err != nil {
		return err
	}
	p := ImportedProject{Project: active(space, name, m)}
	if !im.DryRun {
		if p.SkippedLinks, err = im.unpackPlain(c.top, space, name, m); err != nil {
			return err
		}
	}
	im.result.Projects = append(im.result.Projects, p)
	return nil
}

func (im *importer) unpackPlain(top string, s *Space, name string, m store.Marker) (skipped []string, err error) {
	dir, discard, err := stage(s)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, discard()) }()
	r, err := archive.Open(im.ctx, im.file, im.progress)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	folder := filepath.Join(dir, name)
	if skipped, err = extract(r, folder, top, true); err != nil {
		return nil, err
	}
	return skipped, publish(folder, s, name, m)
}

// export imports the projects of a file made by Export.
func (im *importer) export(m *manifest, dest string) error {
	if m.Version != manifestVersion {
		return fail(ErrUsage, "Update qwe, then try again", "%s was made by a newer version of qwe", im.file)
	}
	if err := im.plan(m, dest); err != nil {
		return err
	}
	if im.DryRun {
		return nil
	}
	if err := im.save(); err != nil {
		return err
	}
	return im.unpackAll(m)
}

// plan decides the space, name and number of every project.
func (im *importer) plan(m *manifest, dest string) error {
	known, used := map[string]bool{}, map[int]bool{}
	for p := range im.projects() {
		known[p.ID], used[p.Number] = true, true
	}
	im.raiseLastNumber()
	for _, mp := range m.Projects {
		if mp.Meta.Number > 0 && mp.Meta.Number <= store.MaxNumber/2 {
			im.cfg.LastNumber = max(im.cfg.LastNumber, mp.Meta.Number)
		} else {
			used[mp.Meta.Number] = true
		}
	}
	spaces, err := im.targets(m, dest)
	if err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, mp := range m.Projects {
		space := spaces[mp.Space]
		p := ImportedProject{meta: mp.Meta}
		switch place := space.join(mp.Meta.Name); {
		case known[mp.Meta.ID]:
			p.Skipped = "already here"
		case checkName(mp.Meta.Name) != nil:
			p.Skipped = checkName(mp.Meta.Name).Error()
			im.result.Conflicts++
		case mp.State == Active && (taken[place] || exists(place)):
			p.Skipped = "the name is taken"
			im.result.Conflicts++
		default:
			taken[place] = mp.State == Active || taken[place]
			if used[mp.Meta.Number] {
				p.OldNumber = mp.Meta.Number
				im.cfg.LastNumber++
				p.meta.Number = im.cfg.LastNumber
			}
			used[p.meta.Number] = true
		}
		known[mp.Meta.ID] = true
		p.Project = active(space, p.meta.Name, p.meta.Marker)
		if mp.State == Archived {
			p.Project.State = Archived
			p.Project.Path = store.ArchivePath(space.Path, p.meta.ID)
		}
		im.result.Projects = append(im.result.Projects, p)
	}
	return nil
}

// targets maps the spaces of an export to spaces of this computer, creating the
// missing ones.
func (im *importer) targets(m *manifest, dest string) (map[string]*Space, error) {
	targets := map[string]*Space{}
	if dest != "" {
		name, ok := strings.CutSuffix(dest, "/")
		if !ok {
			return nil, fail(ErrUsage, "For a space, add a slash: qwe import <file> "+dest+"/", "an export can only go into a space")
		}
		space, err := im.space(name)
		if err != nil {
			return nil, err
		}
		if !space.Available {
			return nil, unavailable(space)
		}
		for _, s := range m.Spaces {
			targets[s.Name] = space
		}
		return targets, nil
	}
	fresh := len(im.spaces) == 0
	for _, s := range m.Spaces {
		space, err := im.space(s.Name)
		if err != nil {
			space = im.registered(s.folder(im.Home))
		}
		if space == nil {
			if space, err = im.register(s.folder(im.Home), s.Name); err != nil {
				return nil, err
			}
			im.result.NewSpaces = append(im.result.NewSpaces, space)
		}
		if !space.Available {
			return nil, unavailable(space)
		}
		targets[s.Name] = space
	}
	if space := targets[m.Default]; fresh && space != nil {
		for _, s := range im.spaces {
			s.Default = s == space
		}
		im.cfg.Default = space.Name
	}
	return targets, nil
}

// unpackAll is the second pass. Each project appears once it is complete.
func (im *importer) unpackAll(m *manifest) (err error) {
	r, err := archive.Open(im.ctx, im.file, im.progress)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	plans := make(map[string]*ImportedProject, len(m.Projects))
	for i, mp := range m.Projects {
		if p := &im.result.Projects[i]; p.Skipped == "" {
			plans[mp.entry()] = p
		}
	}
	var open *incoming
	defer func() {
		if open != nil {
			err = errors.Join(err, open.discard())
		}
	}()
	for {
		e, err := r.Next()
		last := errors.Is(err, io.EOF)
		if err != nil && !last {
			return err
		}
		if open != nil && (last || !open.holds(e.Name)) {
			if err := open.finish(); err != nil {
				return err
			}
			delete(plans, open.entry)
			open = nil
		}
		if last {
			break
		}
		if open == nil {
			key := projectEntry(e.Name)
			p := plans[key]
			if p == nil {
				continue
			}
			space, err := im.space(p.Project.Space)
			if err != nil {
				return err
			}
			if p.Project.State == Archived {
				if err := im.receiveArchive(space, p, e); err != nil {
					return err
				}
				delete(plans, key)
				continue
			}
			if open, err = receive(space, p, key); err != nil {
				return err
			}
		}
		if err := addEntry(open.x, e, open.entry); err != nil {
			return err
		}
	}
	return nil
}

// projectEntry returns the first two parts of a name: the entry of its project.
func projectEntry(name string) string {
	parts := strings.SplitN(name, "/", 3)
	return path.Join(parts[:min(len(parts), 2)]...)
}

// incoming is an active project being extracted.
type incoming struct {
	plan   *ImportedProject
	space  *Space
	entry  string
	folder string
	x      *archive.Extractor
	remove func() error
}

func receive(s *Space, p *ImportedProject, entry string) (*incoming, error) {
	dir, discard, err := stage(s)
	if err != nil {
		return nil, err
	}
	folder := filepath.Join(dir, p.Project.Name)
	x, err := newExtractor(folder, true)
	if err != nil {
		return nil, errors.Join(err, discard())
	}
	return &incoming{plan: p, space: s, entry: entry, folder: folder, x: x, remove: discard}, nil
}

func (in *incoming) holds(name string) bool {
	_, ok := below(in.entry, name)
	return ok
}

func (in *incoming) finish() error {
	skipped, err := in.x.Finish()
	if err != nil {
		return err
	}
	in.plan.SkippedLinks = skipped
	if err := publish(in.folder, in.space, in.plan.Project.Name, in.plan.meta.Marker); err != nil {
		return err
	}
	return in.discard()
}

func (in *incoming) discard() error { return errors.Join(in.x.Close(), in.remove()) }

// receiveArchive stores an archived project as it is, after checking it against
// its checksum.
func (im *importer) receiveArchive(s *Space, p *ImportedProject, e *archive.Entry) (err error) {
	dir, discard, err := stage(s)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, discard()) }()
	file := filepath.Join(dir, "archive.tar.gz")
	sum, err := transfer.Save(file, e.Body)
	if err != nil {
		return err
	}
	if sum != p.meta.SHA256 {
		return fmt.Errorf("%s: %w: wrong checksum", p.meta.Name, archive.ErrDamaged)
	}
	p.meta.Packed, p.meta.Imported = e.Size, true
	return storeArchive(s, file, p.meta)
}
