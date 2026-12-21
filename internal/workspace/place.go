package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rigelcarbajal/qwe/internal/store"
	"github.com/rigelcarbajal/qwe/internal/transfer"
)

// stagePrefix names the hidden folders where work happens before it is
// complete. They never hold the only copy of anything.
const stagePrefix = ".qwe-tmp-"

// stage creates a work folder on the disk of a space.
func stage(s *Space) (dir string, discard func() error, err error) {
	dir, err = os.MkdirTemp(s.Path, stagePrefix)
	return dir, func() error { return transfer.Remove(dir) }, err
}

// discardOriginal deletes a folder that has a verified copy elsewhere. It is
// first moved out of sight, so an interruption never leaves half a project.
func discardOriginal(s *Space, path string) (err error) {
	dir, discard, err := stage(s)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, discard()) }()
	return os.Rename(path, filepath.Join(dir, "original"))
}

// checkFree fails if something other than src is already at the destination.
func checkFree(src string, s *Space, name, hint string) error {
	if transfer.Taken(src, s.join(name)) {
		return fail(ErrConflict, hint, "%s/%s already exists", s.Name, name)
	}
	return nil
}

// copyInto copies the folder src into a space and gives the copy its marker
// before it becomes visible.
func (w *Workspace) copyInto(ctx context.Context, src string, s *Space, name string, m store.Marker) (err error) {
	size, _, err := measure(ctx, src)
	if err != nil {
		return err
	}
	dir, discard, err := stage(s)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, discard()) }()
	tmp := filepath.Join(dir, name)
	if err := transfer.Copy(ctx, src, tmp, w.track(name, 2*size)); err != nil {
		return err
	}
	if err := store.WriteMarker(tmp, m); err != nil {
		return err
	}
	return transfer.Rename(tmp, s.join(name))
}

// moveInto moves the folder src into a space, across disks if needed. The
// caller deletes src when copied is true.
func (w *Workspace) moveInto(ctx context.Context, src string, s *Space, name string, m store.Marker) (copied bool, err error) {
	err = transfer.Rename(src, s.join(name))
	if !transfer.CrossDisk(err) {
		return false, err
	}
	return true, w.copyInto(ctx, src, s, name, m)
}

func leftover(done string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s, but the original could not be deleted completely: %w", done, err)
}
