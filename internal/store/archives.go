package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	archiveDir = ".qwe-archive"
	archiveExt = ".tar.gz"
	metaExt    = ".json"
)

// Meta describes an archived project.
type Meta struct {
	Marker
	Name     string    `json:"name"`
	Archived time.Time `json:"archived"`
	Modified time.Time `json:"modified"`
	Size     int64     `json:"size"`
	Packed   int64     `json:"packed"`
	SHA256   string    `json:"sha256"`
	// Imported archives come from outside, so restoring one is not trusted.
	Imported bool `json:"imported,omitzero"`
}

// Archives is what a space's archive folder contains.
type Archives struct {
	Metas []Meta
	// Broken lists files that do not form a complete archive.
	Broken []string
}

// ArchivePath returns where the archive with the given ID lives in a space.
func ArchivePath(space, id string) string {
	return filepath.Join(space, archiveDir, id+archiveExt)
}

func metaPath(space, id string) string {
	return filepath.Join(space, archiveDir, id+metaExt)
}

// ListArchives reads the metadata of every archive in a space.
func ListArchives(space string) (Archives, error) {
	dir := filepath.Join(space, archiveDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return Archives{}, nil
	}
	if err != nil {
		return Archives{}, err
	}
	files := make(map[string]bool, len(entries))
	for _, e := range entries {
		files[e.Name()] = true
	}
	var a Archives
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if id, ok := strings.CutSuffix(e.Name(), archiveExt); ok && !files[id+metaExt] {
			a.Broken = append(a.Broken, path)
		}
		id, ok := strings.CutSuffix(e.Name(), metaExt)
		if !ok {
			continue
		}
		var m Meta
		err := readJSON(path, &m)
		if err != nil && !errors.Is(err, ErrInvalid) {
			return Archives{}, err
		}
		if err != nil || !m.Valid() || m.ID != id || !files[id+archiveExt] {
			a.Broken = append(a.Broken, path)
			continue
		}
		a.Metas = append(a.Metas, m)
	}
	return a, nil
}

// MakeArchiveDir creates the archive folder of a space. It is private because
// archives may hold secrets.
func MakeArchiveDir(space string) error {
	err := os.Mkdir(filepath.Join(space, archiveDir), 0o700)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	return err
}

// WriteMeta creates or replaces the metadata of an archive.
func WriteMeta(space string, m Meta) error {
	data, err := encode(m)
	if err != nil {
		return err
	}
	if err := writeAtomic(metaPath(space, m.ID), data, 0o600); err != nil {
		return fmt.Errorf("write archive metadata: %w", err)
	}
	return nil
}

// RemoveArchive deletes an archive, then its metadata. Interrupted in between,
// it leaves metadata without an archive, which holds no user data.
func RemoveArchive(space, id string) error {
	if err := os.Remove(ArchivePath(space, id)); err != nil {
		return fmt.Errorf("remove archive: %w", err)
	}
	if err := os.Remove(metaPath(space, id)); err != nil {
		return fmt.Errorf("remove archive metadata: %w", err)
	}
	// Only succeeds when it was the last archive.
	_ = os.Remove(filepath.Join(space, archiveDir))
	return nil
}

// ReidentifyArchive gives an archive a new ID and number.
func ReidentifyArchive(space string, m Meta, id string, number int) error {
	old := m.ID
	m.ID, m.Number = id, number
	if err := WriteMeta(space, m); err != nil {
		return err
	}
	if err := os.Rename(ArchivePath(space, old), ArchivePath(space, id)); err != nil {
		return errors.Join(err, os.Remove(metaPath(space, id)))
	}
	return os.Remove(metaPath(space, old))
}
