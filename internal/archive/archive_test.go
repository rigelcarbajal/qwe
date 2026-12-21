package archive

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLeaves(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, target string
		want         bool
	}{
		{"link", "file", false},
		{"link", "dir/file", false},
		{"dir/link", "../file", false},
		{"a/b/link", "../..", false},
		{"link", "", true},
		{"link", "..", true},
		{"link", "/etc/passwd", true},
		{"dir/link", "../../file", true},
		{"link", "dir/../file", true},
		{"dir/link", "..//..//x", true},
		{"link", strings.Repeat("a", maxTarget+1), true},
	}
	for _, tt := range tests {
		t.Run(tt.name+" to "+tt.target[:min(len(tt.target), 12)], func(t *testing.T) {
			t.Parallel()
			if got := leaves(tt.name, tt.target); got != tt.want {
				t.Errorf("leaves(%q, %q) = %v", tt.name, tt.target, got)
			}
		})
	}
}

func write(t *testing.T, file, dir string) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWriter(f)
	if err := errors.Join(w.AddTree(t.Context(), dir, "app", nil, func(int64) {}), w.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
}

func TestVerify(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(dir string) error
	}{
		{"content", func(dir string) error { return os.WriteFile(filepath.Join(dir, "a"), []byte("two"), 0o600) }},
		{"size", func(dir string) error { return os.WriteFile(filepath.Join(dir, "a"), []byte("longer"), 0o600) }},
		{"mode", func(dir string) error { return os.Chmod(filepath.Join(dir, "a"), 0o700) }},
		{"new file", func(dir string) error { return os.WriteFile(filepath.Join(dir, "b"), nil, 0o600) }},
		{"deleted file", func(dir string) error { return os.Remove(filepath.Join(dir, "a")) }},
		{"link target", func(dir string) error {
			return errors.Join(os.Remove(filepath.Join(dir, "l")), os.Symlink("b", filepath.Join(dir, "l")))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir, file := t.TempDir(), filepath.Join(t.TempDir(), "a.tar.gz")
			if err := errors.Join(
				os.WriteFile(filepath.Join(dir, "a"), []byte("one"), 0o600), os.Symlink("a", filepath.Join(dir, "l")),
			); err != nil {
				t.Fatal(err)
			}
			write(t, file, dir)
			if _, err := Verify(t.Context(), file, dir, "app", func(int64) {}); err != nil {
				t.Fatalf("unchanged tree: %v", err)
			}
			if err := tt.change(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := Verify(t.Context(), file, dir, "app", func(int64) {}); !errors.Is(err, ErrChanged) {
				t.Errorf("err = %v, want ErrChanged", err)
			}
		})
	}
}

// FuzzExtract checks that no input can write outside the destination.
func FuzzExtract(f *testing.F) {
	dir := f.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("one"), 0o600); err != nil {
		f.Fatal(err)
	}
	seed := filepath.Join(f.TempDir(), "seed")
	out, err := os.Create(seed)
	if err != nil {
		f.Fatal(err)
	}
	w := NewWriter(out)
	if err := errors.Join(w.AddTree(f.Context(), dir, "app", nil, func(int64) {}), w.Close(), out.Close()); err != nil {
		f.Fatal(err)
	}
	data, err := os.ReadFile(seed)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Add([]byte("PK\x05\x06" + strings.Repeat("\x00", 18)))
	f.Fuzz(func(t *testing.T, data []byte) {
		base := t.TempDir()
		file, dest := filepath.Join(base, "in"), filepath.Join(base, "dest")
		if err := errors.Join(os.WriteFile(file, data, 0o600), os.Mkdir(dest, 0o700)); err != nil {
			t.Fatal(err)
		}
		r, err := Open(t.Context(), file, nil)
		if err != nil {
			return
		}
		defer r.Close()
		x, err := NewExtractor(dest, true)
		if err != nil {
			t.Fatal(err)
		}
		defer x.Close()
		for {
			e, err := r.Next()
			if errors.Is(err, io.EOF) {
				_, _ = x.Finish()
				break
			}
			if err != nil || x.Add(e) != nil {
				break
			}
		}
		if entries, err := os.ReadDir(base); err != nil || len(entries) != 2 {
			t.Errorf("wrote outside the destination: %v, %v", entries, err)
		}
	})
}
