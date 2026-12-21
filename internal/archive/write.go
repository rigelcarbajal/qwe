// Package archive compresses, reads, verifies and extracts projects. Anything
// it reads is treated as hostile.
package archive

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"
)

// ErrChanged reports a tree that was modified while it was being archived.
var ErrChanged = errors.New("files changed while they were being archived")

// Writer writes a .tar.gz file.
type Writer struct {
	gz  *gzip.Writer
	tar *tar.Writer
}

// NewWriter returns a Writer that compresses into w.
func NewWriter(w io.Writer) *Writer {
	gz := gzip.NewWriter(w)
	return &Writer{gz: gz, tar: tar.NewWriter(gz)}
}

// Close finishes the archive. It does not close the underlying writer.
func (w *Writer) Close() error {
	return errors.Join(w.tar.Close(), w.gz.Close())
}

// AddFile adds one private file with the given content.
func (w *Writer) AddFile(ctx context.Context, name string, size int64, content io.Reader) error {
	header := &tar.Header{Name: name, Mode: 0o600, Size: size, ModTime: time.Now(), Typeflag: tar.TypeReg}
	if err := w.tar.WriteHeader(header); err != nil {
		return err
	}
	_, err := io.Copy(w.tar, &reader{ctx: ctx, r: content})
	return err
}

// AddTree adds the folder dir under the name prefix. Folders whose path
// makes skip return true are left out; skip may be nil. The callback receives the bytes
// processed.
func (w *Writer) AddTree(ctx context.Context, dir, prefix string, skip func(folder string) bool, progress func(int64)) error {
	return filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() && file != dir && skip != nil && skip(file) {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		return w.add(ctx, file, path.Join(prefix, filepath.ToSlash(rel)), d, progress)
	})
}

func (w *Writer) add(ctx context.Context, file, name string, d fs.DirEntry, progress func(int64)) error {
	info, err := d.Info()
	if err != nil {
		return err
	}
	var target string
	switch {
	case info.IsDir():
		name += "/"
	case info.Mode()&fs.ModeSymlink != 0:
		if target, err = os.Readlink(file); err != nil {
			return err
		}
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is a special file and cannot be archived", file)
	}
	header, err := tar.FileInfoHeader(info, target)
	if err != nil {
		return err
	}
	// The owner is private and meaningless on another computer. PAX keeps exact
	// dates and any file name.
	header.Name, header.Format = name, tar.FormatPAX
	header.Uid, header.Gid, header.Uname, header.Gname = 0, 0, "", ""
	header.AccessTime, header.ChangeTime = time.Time{}, time.Time{}
	if err := w.tar.WriteHeader(header); err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	return w.addContent(ctx, file, info, progress)
}

func (w *Writer) addContent(ctx context.Context, file string, info fs.FileInfo, progress func(int64)) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.CopyN(w.tar, &reader{ctx: ctx, r: f, progress: progress}, info.Size()); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%s: %w", file, ErrChanged)
		}
		return err
	}
	after, err := f.Stat()
	if err != nil {
		return err
	}
	if after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return fmt.Errorf("%s: %w", file, ErrChanged)
	}
	return nil
}

// reader stops when ctx is canceled and reports the bytes read.
type reader struct {
	ctx      context.Context
	r        io.Reader
	progress func(int64)
}

func (r *reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p)
	if r.progress != nil {
		r.progress(int64(n))
	}
	return n, err
}
