// Package transfer moves, copies and removes folder trees without following
// symlinks and without replacing anything.
package transfer

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

// chunk is how much is copied between checks for cancellation.
const chunk = 16 << 20

// ErrChanged reports that a tree and its copy differ, usually because
// something wrote to the original meanwhile.
var ErrChanged = errors.New("files changed while they were being copied")

// Rename moves a folder within a disk. It fails if dst exists, except when only
// letter case changes on a case-insensitive disk.
func Rename(src, dst string) error {
	if Taken(src, dst) {
		return &fs.PathError{Op: "rename", Path: dst, Err: fs.ErrExist}
	}
	return os.Rename(src, dst)
}

// Taken reports whether dst exists and is not src itself.
func Taken(src, dst string) bool {
	to, err := os.Lstat(dst)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	from, err := os.Lstat(src)
	return err != nil || !os.SameFile(from, to)
}

// CrossDisk reports whether a rename failed because the paths are on
// different disks.
func CrossDisk(err error) bool { return errors.Is(err, syscall.EXDEV) }

// Copy copies the tree at src to dst, which must not exist, and compares both.
// On error the caller removes what is left at dst. The callback receives the
// bytes processed, twice the size of the tree in total.
func Copy(ctx context.Context, src, dst string, progress func(int64)) error {
	type folder struct {
		path string
		info fs.FileInfo
	}
	var folders []folder
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err = cmp.Or(err, ctx.Err()); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		to, err := rebase(src, dst, path)
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			folders = append(folders, folder{to, info})
			return os.Mkdir(to, 0o700) //nolint:gosec // The destination is a private work folder.
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, to) //nolint:gosec // The destination is a private work folder.
		case info.Mode().IsRegular():
			return copyFile(ctx, path, to, info, progress)
		default:
			return fmt.Errorf("%s is a special file and cannot be copied", path)
		}
	})
	if err != nil {
		return err
	}
	// Children first: a folder may be read-only, and filling it changes its date.
	for _, f := range slices.Backward(folders) {
		if err := errors.Join(
			os.Chtimes(f.path, f.info.ModTime(), f.info.ModTime()),
			os.Chmod(f.path, f.info.Mode().Perm()),
		); err != nil {
			return err
		}
	}
	if err := compare(ctx, src, dst, progress); err != nil {
		return err
	}
	return Sync(dst)
}

func copyFile(ctx context.Context, src, dst string, info fs.FileInfo, progress func(int64)) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Copying between files lets the kernel do the work.
		n, err := io.CopyN(out, in, chunk)
		progress(n)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	return errors.Join(
		out.Chmod(info.Mode().Perm()),
		os.Chtimes(dst, info.ModTime(), info.ModTime()),
	)
}

// compare checks that both trees hold the same files, links and content.
func compare(ctx context.Context, a, b string, progress func(int64)) error {
	count := func(root string, visit func(path string, d fs.DirEntry) error) (n int, err error) {
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err = cmp.Or(err, ctx.Err()); err != nil {
				return err
			}
			n++
			return visit(path, d)
		})
		return n, err
	}
	inA, err := count(a, func(path string, _ fs.DirEntry) error {
		other, err := rebase(a, b, path)
		if err != nil {
			return err
		}
		return same(ctx, path, other, progress)
	})
	if err != nil {
		return err
	}
	inB, err := count(b, func(string, fs.DirEntry) error { return nil })
	if err == nil && inA != inB {
		err = ErrChanged
	}
	return err
}

func same(ctx context.Context, a, b string, progress func(int64)) error {
	infoA, errA := os.Lstat(a)
	infoB, errB := os.Lstat(b)
	if err := errors.Join(errA, errB); err != nil {
		return err
	}
	changed := fmt.Errorf("%s: %w", a, ErrChanged)
	if infoA.Mode().Type() != infoB.Mode().Type() {
		return changed
	}
	switch {
	case infoA.Mode()&fs.ModeSymlink != 0:
		toA, errA := os.Readlink(a)
		toB, errB := os.Readlink(b)
		if err := errors.Join(errA, errB); err != nil {
			return err
		}
		if toA != toB {
			return changed
		}
	case infoA.Mode().IsRegular():
		if infoA.Size() != infoB.Size() {
			return changed
		}
		equal, err := sameContent(ctx, a, b, progress)
		if err != nil {
			return err
		}
		if !equal {
			return changed
		}
	}
	return nil
}

func sameContent(ctx context.Context, a, b string, progress func(int64)) (bool, error) {
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()
	bufA, bufB := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		n, errA := io.ReadFull(fa, bufA)
		m, errB := io.ReadFull(fb, bufB)
		progress(int64(n))
		if !bytes.Equal(bufA[:n], bufB[:m]) {
			return false, nil
		}
		if ended(errA) && ended(errB) {
			return true, nil
		}
		if err := errors.Join(errA, errB); err != nil {
			return false, err
		}
	}
}

func ended(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// Sync flushes a finished tree to disk. One system-wide sync is far cheaper
// than syncing every file.
func Sync(dir string) error {
	syscall.Sync()
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	// Some filesystems cannot sync a folder; the call above covered them.
	_ = d.Sync()
	return d.Close()
}

// Remove deletes a tree, read-only folders included.
func Remove(dir string) error {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Mode().Perm()&0o700 == 0o700 {
			return err
		}
		// WalkDir reads a folder after visiting it, so this also makes it readable.
		return os.Chmod(path, 0o700) //nolint:gosec // The folder is about to be deleted.
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.RemoveAll(dir)
}

func rebase(from, to, path string) (string, error) {
	rel, err := filepath.Rel(from, path)
	return filepath.Join(to, rel), err
}

// Save writes a stream to a new private file, flushes it to disk and returns
// its SHA-256 checksum.
func Save(file string, content io.Reader) (sum string, err error) {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hash), content); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), f.Sync()
}
