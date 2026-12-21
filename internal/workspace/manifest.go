package workspace

import (
	"encoding/json/v2"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/rigelcarbajal/qwe/internal/archive"
	"github.com/rigelcarbajal/qwe/internal/store"
)

const (
	manifestFile    = "manifest.json"
	manifestFormat  = "qwe-export"
	manifestVersion = 1
	// maxManifest bounds what an import reads into memory.
	maxManifest = 64 << 20

	exportedProjects = "projects"
	exportedArchives = "archives"
)

// manifest is the first file of an export and describes the rest.
type manifest struct {
	Format   string            `json:"format"`
	Version  int               `json:"version"`
	Created  time.Time         `json:"created"`
	Default  string            `json:"default,omitempty"`
	Spaces   []manifestSpace   `json:"spaces"`
	Projects []manifestProject `json:"projects"`
}

type manifestSpace struct {
	Name string `json:"name"`
	// Path is relative to the home folder, or empty if it was outside.
	Path string `json:"path,omitempty"`
}

type manifestProject struct {
	Space string     `json:"space"`
	State State      `json:"state"`
	Meta  store.Meta `json:"meta"`
}

// entry is the name of the project inside the export.
func (p manifestProject) entry() string {
	if p.State == Archived {
		return path.Join(exportedArchives, p.Meta.ID+".tar.gz")
	}
	return path.Join(exportedProjects, p.Meta.ID)
}

// parseManifest returns nil when data is some other manifest.json, as web
// extensions have.
func parseManifest(data []byte) *manifest {
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil || m.Format != manifestFormat {
		return nil
	}
	return &m
}

// entries checks what the rest of the import relies on and returns the name of
// every project inside the export. Numbers are not checked: a project whose
// number cannot be used gets a new one.
func (m *manifest) entries() (map[string]bool, error) {
	spaces, ids, entries := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range m.Spaces {
		spaces[s.Name] = true
	}
	for _, p := range m.Projects {
		marker := store.Marker{ID: p.Meta.ID, Number: 1}
		if !spaces[p.Space] || ids[marker.ID] || !marker.Valid() || (p.State != Active && p.State != Archived) {
			return nil, fmt.Errorf("%w: its manifest is not consistent", archive.ErrUnsafe)
		}
		ids[marker.ID], entries[p.entry()] = true, true
	}
	return entries, nil
}

func (w *Workspace) homeRelative(dir string) string {
	rel, err := filepath.Rel(resolve(w.Home), resolve(dir))
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

// folder returns where an exported space belongs on this computer. An export
// may be hostile, so it cannot choose folders that hold settings: those that
// are hidden, and ~/Library on macOS.
func (s manifestSpace) folder(home string) string {
	rel := path.Clean(s.Path)
	parts := strings.Split(rel, "/")
	safe := s.Path != "" && filepath.IsLocal(rel) && !strings.EqualFold(parts[0], "Library")
	for _, part := range parts {
		safe = safe && checkPart(part)
	}
	if !safe {
		rel = s.Name
	}
	return filepath.Join(home, filepath.FromSlash(rel))
}

func checkPart(part string) bool {
	return part != "" && !hidden(part) && !strings.ContainsRune(part, 0)
}
