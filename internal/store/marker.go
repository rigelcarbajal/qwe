package store

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MarkerFile is the file that makes a folder a tracked project.
const MarkerFile = ".qwe"

// MaxNumber is the highest project number qwe accepts.
const MaxNumber = 999_999_999

// Marker identifies a project. The folder name is the project name.
type Marker struct {
	ID      string    `json:"id"`
	Number  int       `json:"number"`
	Created time.Time `json:"created"`
}

// NewID returns a random project ID.
func NewID() string { return rand.Text() }

// Valid reports whether the marker can be trusted. IDs become file names, so
// anything NewID could not have produced is rejected.
func (m Marker) Valid() bool {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	return len(m.ID) == 26 && strings.Trim(m.ID, alphabet) == "" && m.Number > 0 && m.Number <= MaxNumber
}

// ReadMarker reads the marker of the project in dir. The error is
// fs.ErrNotExist when dir is not tracked and ErrInvalid when it is damaged.
func ReadMarker(dir string) (Marker, error) {
	path := filepath.Join(dir, MarkerFile)
	var m Marker
	if err := readJSON(path, &m); err != nil {
		return Marker{}, err
	}
	if !m.Valid() {
		return Marker{}, fmt.Errorf("%s: %w", path, ErrInvalid)
	}
	return m, nil
}

// WriteMarker creates or replaces the marker of the project in dir.
func WriteMarker(dir string, m Marker) error {
	data, err := encode(m)
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, MarkerFile), data, 0o644); err != nil {
		return fmt.Errorf("write marker: %w", err)
	}
	return nil
}

// RemoveMarker stops tracking the project in dir.
func RemoveMarker(dir string) error {
	return os.Remove(filepath.Join(dir, MarkerFile))
}
