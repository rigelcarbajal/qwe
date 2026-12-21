package transfer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRenameNeverReplaces(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	// Plain rename would silently replace an empty folder.
	if err := errors.Join(os.Mkdir(src, 0o700), os.Mkdir(dst, 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := Rename(src, dst); !errors.Is(err, fs.ErrExist) {
		t.Errorf("err = %v, want fs.ErrExist", err)
	}
}

func TestCopyRefusesSpecialFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := errors.Join(os.Mkdir(src, 0o700), syscall.Mkfifo(filepath.Join(src, "pipe"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := Copy(t.Context(), src, filepath.Join(dir, "dst"), func(int64) {}); err == nil {
		t.Error("a named pipe was skipped silently")
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()
	a, b := t.TempDir(), t.TempDir()
	put := func(dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(a, "x", "one")
	put(b, "x", "two")
	if err := compare(t.Context(), a, b, func(int64) {}); !errors.Is(err, ErrChanged) {
		t.Errorf("different content: %v", err)
	}
	put(b, "x", "one")
	if err := compare(t.Context(), a, b, func(int64) {}); err != nil {
		t.Errorf("equal trees: %v", err)
	}
	put(b, "extra", "")
	if err := compare(t.Context(), a, b, func(int64) {}); !errors.Is(err, ErrChanged) {
		t.Errorf("extra file: %v", err)
	}
}

func TestRemoveKeepsLinkTargets(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), t.TempDir()
	victim := filepath.Join(dir, "victim")
	if err := errors.Join(
		os.MkdirAll(filepath.Join(victim, "locked", "sub"), 0o700),
		os.WriteFile(filepath.Join(outside, "keep"), nil, 0o600),
		os.Symlink(outside, filepath.Join(victim, "link")),
		os.Chmod(filepath.Join(victim, "locked"), 0),
	); err != nil {
		t.Fatal(err)
	}
	if err := Remove(victim); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, "keep")); err != nil {
		t.Error("removing followed a symlink:", err)
	}
}
