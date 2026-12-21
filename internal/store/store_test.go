package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadMarker(t *testing.T) {
	t.Parallel()
	id := strings.Repeat("A", 26)
	tests := []struct {
		name, content string
		want          error
	}{
		{"valid", `{"id":"` + id + `","number":1,"created":"2026-01-01T00:00:00Z"}`, nil},
		{"unknown field", `{"id":"` + id + `","number":1,"future":true}`, nil},
		{"empty", ``, ErrInvalid},
		{"path as ID", `{"id":"../../../../../../../etc/a","number":1}`, ErrInvalid},
		{"no number", `{"id":"` + id + `"}`, ErrInvalid},
		{"huge number", `{"id":"` + id + `","number":9999999999}`, ErrInvalid},
		{"huge file", strings.Repeat(" ", maxFileSize+1), ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, MarkerFile), []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadMarker(dir); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
	if _, err := ReadMarker(t.TempDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing marker: %v", err)
	}
	if id := NewID(); !(Marker{ID: id, Number: 1}).Valid() {
		t.Errorf("NewID returned %q, which is not valid", id)
	}
}

func TestWriteFileKeepsLinkAndMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target, link := filepath.Join(dir, "target"), filepath.Join(dir, "link")
	if err := errors.Join(os.WriteFile(target, []byte("old"), 0o640), os.Symlink(target, link)); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(link, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "new" {
		t.Errorf("target = %q, %v", data, err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v", err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("mode changed: %v", err)
	}
}

func TestConfigIsNeverReset(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if c, err := LoadConfig(dir); err != nil || len(c.Spaces) != 0 {
		t.Errorf("missing config = %+v, %v", c, err)
	}
	if err := os.WriteFile(filepath.Join(dir, configFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(dir); !errors.Is(err, ErrInvalid) {
		t.Errorf("damaged config: %v", err)
	}
}

func TestLock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	release, err := Lock(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		release func() error
		err     error
	}
	second := make(chan result, 1)
	go func() {
		release, err := Lock(t.Context(), dir)
		second <- result{release, err}
	}()
	select {
	case <-second:
		t.Fatal("two locks at once")
	case <-time.After(3 * lockPoll):
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	r := <-second
	if r.err != nil {
		t.Fatal(r.err)
	}
	if err := r.release(); err != nil {
		t.Fatal(err)
	}
}
