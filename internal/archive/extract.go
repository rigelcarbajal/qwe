package archive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Extractor writes entries into a folder and cannot write anywhere else.
type Extractor struct {
	root *os.Root
	// strict leaves out symlinks that point outside the folder.
	strict  bool
	folders map[string]*Entry
	links   []*Entry
	skipped []string
}

// NewExtractor returns an Extractor into dir, an empty folder. Use strict for
// archives that were not made on this computer.
func NewExtractor(dir string, strict bool) (*Extractor, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Extractor{root: root, strict: strict, folders: map[string]*Entry{".": nil}}, nil
}

// Close releases the folder.
func (x *Extractor) Close() error { return x.root.Close() }

// Add writes one entry. Symlinks wait until Finish, so that no file is ever
// written through one.
func (x *Extractor) Add(e *Entry) error {
	if e.Mode.IsDir() {
		if err := x.mkdir(e.Name); err != nil {
			return err
		}
		x.folders[e.Name] = e
		return nil
	}
	if err := x.mkdir(path.Dir(e.Name)); err != nil {
		return err
	}
	if e.Mode&fs.ModeSymlink != 0 {
		if x.strict && leaves(e.Name, e.Target) {
			x.skipped = append(x.skipped, e.Name)
			return nil
		}
		x.links = append(x.links, e)
		return nil
	}
	if e.HardLink != "" {
		return x.root.Link(e.HardLink, e.Name)
	}
	return x.write(e)
}

func (x *Extractor) write(e *Entry) (err error) {
	f, err := x.root.OpenFile(e.Name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, err := io.Copy(f, e.Body); err != nil {
		return err
	}
	if err := f.Chmod(x.perm(e, 0o644)); err != nil {
		return err
	}
	return x.root.Chtimes(e.Name, e.ModTime, e.ModTime)
}

// Finish creates the symlinks and sets folder permissions and dates. It returns
// the symlinks it left out.
func (x *Extractor) Finish() (skipped []string, err error) {
	for _, link := range x.links {
		if err := x.root.Symlink(link.Target, link.Name); err != nil {
			return nil, err
		}
	}
	names := make([]string, 0, len(x.folders))
	for name := range x.folders {
		names = append(names, name)
	}
	slices.Sort(names)
	// Children first: a folder may be read-only, and filling it changes its date.
	for _, name := range slices.Backward(names) {
		e := x.folders[name]
		if e == nil {
			if err := x.root.Chmod(name, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		if err := errors.Join(
			x.root.Chtimes(name, e.ModTime, e.ModTime),
			x.root.Chmod(name, x.perm(e, 0o755)),
		); err != nil {
			return nil, err
		}
	}
	return x.skipped, nil
}

func (x *Extractor) mkdir(name string) error {
	if _, ok := x.folders[name]; ok {
		return nil
	}
	if err := x.mkdir(path.Dir(name)); err != nil {
		return err
	}
	if err := x.root.Mkdir(name, 0o700); err != nil {
		return err
	}
	x.folders[name] = nil
	return nil
}

// perm returns the permissions for an entry. Outside archives never create
// world-writable files, and some have no permissions at all.
func (x *Extractor) perm(e *Entry, fallback fs.FileMode) fs.FileMode {
	perm := e.Mode.Perm()
	if !x.strict {
		return perm
	}
	if perm == 0 {
		return fallback
	}
	return perm &^ 0o002
}

// leaves reports whether a symlink may point outside the archive. A ".." after
// a name is refused because that name could itself be a symlink.
func leaves(name, target string) bool {
	if target == "" || len(target) > maxTarget || path.IsAbs(target) {
		return true
	}
	rest := target
	for strings.HasPrefix(rest, "../") {
		rest = strings.TrimLeft(rest[3:], "/")
	}
	if rest != ".." && slices.Contains(strings.Split(rest, "/"), "..") {
		return true
	}
	return !filepath.IsLocal(path.Join(path.Dir(name), target))
}

// Verify checks that the .tar.gz file holds exactly the tree at dir under the
// name prefix, and returns its checksum.
func Verify(ctx context.Context, file, dir, prefix string, progress func(int64)) (sum string, err error) {
	r, err := Open(ctx, file, nil)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	archived := 0
	for {
		e, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(prefix, e.Name)
		if err != nil {
			return "", err
		}
		if err := matches(filepath.Join(dir, rel), e, progress); err != nil {
			return "", err
		}
		archived++
	}
	onDisk := 0
	err = filepath.WalkDir(dir, func(_ string, _ fs.DirEntry, err error) error {
		onDisk++
		return errors.Join(err, ctx.Err())
	})
	if err != nil {
		return "", err
	}
	if onDisk != archived {
		return "", ErrChanged
	}
	return r.SHA256(), nil
}

func matches(file string, e *Entry, progress func(int64)) error {
	changed := fmt.Errorf("%s: %w", file, ErrChanged)
	info, err := os.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return changed
	}
	if err != nil {
		return err
	}
	if info.Mode().Type() != e.Mode.Type() || info.Mode().Perm() != e.Mode.Perm() {
		return changed
	}
	switch {
	case info.IsDir():
		return nil
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(file)
		if err == nil && target != e.Target {
			err = changed
		}
		return err
	}
	if info.Size() != e.Size {
		return changed
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	equal, err := sameContent(f, e.Body, progress)
	if err == nil && !equal {
		err = changed
	}
	return err
}

func sameContent(a, b io.Reader, progress func(int64)) (bool, error) {
	bufA, bufB := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, errA := io.ReadFull(a, bufA)
		m, errB := io.ReadFull(b, bufB)
		progress(int64(n))
		if string(bufA[:n]) != string(bufB[:m]) {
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

// ended reports a normal end of input. Damage also wraps io.ErrUnexpectedEOF.
func ended(err error) bool {
	return !errors.Is(err, ErrDamaged) && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF))
}
