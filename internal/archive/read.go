package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

var (
	// ErrFormat reports a file that is neither .tar.gz nor .zip.
	ErrFormat = errors.New("not a .tar.gz or .zip file")
	// ErrUnsafe reports an archive that tries to write outside its folder or
	// holds something other than files, folders and links.
	ErrUnsafe = errors.New("unsafe archive")
	// ErrDamaged reports an archive that is incomplete or corrupt.
	ErrDamaged = errors.New("the archive is damaged")
)

const maxTarget = 4096

// Entry is one item of an archive. Type bits of Mode tell files, folders and
// symlinks apart.
type Entry struct {
	// Name is relative, clean and never leaves the archive.
	Name    string
	Mode    fs.FileMode
	ModTime time.Time
	Size    int64
	// Target is where a symlink points.
	Target string
	// HardLink is the name of an earlier file with the same content.
	HardLink string
	// Body is the content of a file, valid until the next entry.
	Body io.Reader
}

// Reader reads a .tar.gz or .zip file from start to end.
type Reader struct {
	ctx  context.Context
	file *os.File
	hash hash.Hash

	gz  *gzip.Reader
	tar *tar.Reader

	zip  []*zip.File
	body io.Closer
}

// Open detects the format of a file and starts reading it. The callback
// receives the compressed bytes read and may be nil.
func Open(ctx context.Context, name string, progress func(int64)) (r *Reader, err error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, f.Close())
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrFormat
	}
	magic := make([]byte, 4)
	n, err := f.ReadAt(magic, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	magic = magic[:n]
	r = &Reader{ctx: ctx, file: f, hash: sha256.New()}
	switch {
	case bytes.HasPrefix(magic, []byte{0x1f, 0x8b}):
		in := io.TeeReader(&reader{ctx: ctx, r: f, progress: progress}, r.hash)
		if r.gz, err = gzip.NewReader(in); err != nil {
			return nil, damaged(err)
		}
		r.tar = tar.NewReader(r.gz)
	case bytes.HasPrefix(magic, []byte("PK")):
		z, err := zip.NewReader(f, info.Size())
		if err != nil {
			return nil, damaged(err)
		}
		r.zip = z.File
	default:
		return nil, ErrFormat
	}
	return r, nil
}

// Close stops reading.
func (r *Reader) Close() error {
	if r.body != nil {
		return errors.Join(r.body.Close(), r.file.Close())
	}
	return r.file.Close()
}

// SHA256 returns the checksum of a .tar.gz file, once Next returned io.EOF.
func (r *Reader) SHA256() string { return hex.EncodeToString(r.hash.Sum(nil)) }

// Next returns the next entry, or io.EOF after the last one. Reaching io.EOF
// means the checksums inside the archive were correct.
func (r *Reader) Next() (*Entry, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	if r.tar == nil {
		return r.nextZip()
	}
	return r.nextTar()
}

func (r *Reader) nextTar() (*Entry, error) {
	for {
		h, err := r.tar.Next()
		if errors.Is(err, io.EOF) {
			// The gzip checksum comes after the end of the tar data.
			if _, err := io.Copy(io.Discard, r.gz); err != nil {
				return nil, damaged(err)
			}
			return nil, io.EOF
		}
		if err != nil {
			return nil, damaged(err)
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name, err := cleanName(h.Name)
		if err != nil {
			return nil, err
		}
		e := &Entry{Name: name, Mode: h.FileInfo().Mode().Perm(), ModTime: h.ModTime, Size: h.Size, Body: body{r.tar}}
		switch h.Typeflag {
		case tar.TypeReg, tar.TypeGNUSparse:
		case tar.TypeDir:
			e.Mode |= fs.ModeDir
		case tar.TypeSymlink:
			e.Mode |= fs.ModeSymlink
			e.Target = h.Linkname
		case tar.TypeLink:
			if e.HardLink, err = cleanName(h.Linkname); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("%w: %q is a special file", ErrUnsafe, h.Name)
		}
		return e, nil
	}
}

func (r *Reader) nextZip() (*Entry, error) {
	if r.body != nil {
		if err := r.body.Close(); err != nil {
			return nil, damaged(err)
		}
		r.body = nil
	}
	if len(r.zip) == 0 {
		return nil, io.EOF
	}
	f := r.zip[0]
	r.zip = r.zip[1:]
	name, err := cleanName(f.Name)
	if err != nil {
		return nil, err
	}
	content, err := f.Open()
	if err != nil {
		return nil, damaged(err)
	}
	r.body = content
	mode := f.Mode()
	e := &Entry{
		Name: name, Mode: mode.Type() | mode.Perm(), ModTime: f.Modified,
		Size: f.FileInfo().Size(), Body: body{&reader{ctx: r.ctx, r: content}},
	}
	switch mode.Type() {
	case 0, fs.ModeDir:
	case fs.ModeSymlink:
		target, err := io.ReadAll(io.LimitReader(e.Body, maxTarget+1))
		if err != nil {
			return nil, err
		}
		e.Target = string(target)
	default:
		return nil, fmt.Errorf("%w: %q is a special file", ErrUnsafe, f.Name)
	}
	return e, nil
}

// cleanName rejects names that would be written outside the destination.
func cleanName(name string) (string, error) {
	if name == "" || path.IsAbs(name) || strings.ContainsRune(name, 0) ||
		slices.Contains(strings.Split(name, "/"), "..") {
		return "", fmt.Errorf("%w: %q leaves the destination", ErrUnsafe, name)
	}
	return path.Clean(name), nil
}

// body marks read errors as damage, so they are not taken for disk errors.
type body struct{ r io.Reader }

func (b body) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = damaged(err)
	}
	return n, err
}

func damaged(err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrDamaged, err)
}
