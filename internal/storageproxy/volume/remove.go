package volume

import (
	"context"
	"os"
	"path"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

const (
	// removeBatch is how many entries of a directory removeTree reads at once.
	removeBatch = 256
	// purgePrefix starts the name a purge gives a directory it moves directly below the root of the
	// tree it removes.
	purgePrefix = ".purge-"
)

// removeTree removes the directory name and everything below it, however deep and wide. It assumes
// that no directory inside the vfolder is a mount point: a directory that is on another file system
// or busy fails the purge as internal, where the purge first meets it. It holds the root of the tree
// and the directory it reads (os.Root opens the components of a longer path one at a time, so one
// more descriptor is open for an instant). A link is removed, not followed. A name that does not
// exist is not an error.
//
// The tree is removed in rounds. A round reads the root of the tree once, removes the entries that are
// not directories, and drains every directory it found, which includes the `.purge-*` directories an
// earlier round or an earlier purge left. To drain a directory, a pass reads it once, removes its
// entries that are not directories and moves each of its subdirectories to a name directly below the
// root of the tree, so every path a pass opens is at most two components long; the directory is then
// empty and is removed, and the moved subdirectories are drained the same way. A subdirectory that
// cannot be moved stays where it is and is drained after its parent is closed, then the parent is
// read once more and removed, so no directory is open while another is drained. Each entry is
// read, moved and removed once: the work is linear in the entries and the directories. What a concurrent
// writer adds, or a listing misses, is found by the next round, and the round that finds no directory
// removes the tree. Rounds in a row that remove nothing fail with CodePurgeStalled.
func (v *VFS) removeTree(ctx context.Context, name string) error {
	info, err := v.root.Lstat(name)
	if err != nil {
		if isNotExist(err) {
			return nil
		}
		return internalFailure("read "+name, err)
	}
	if !info.IsDir() {
		if err := v.root.Remove(name); err != nil && !isNotExist(err) {
			return internalFailure("remove "+name, err)
		}
		return nil
	}
	r, err := v.root.OpenRoot(name)
	if err != nil {
		return internalFailure("open "+name, err)
	}
	defer func() { _ = r.Close() }()
	opened, err := r.Stat(".")
	if err != nil {
		return internalFailure("read "+name, err)
	}
	if !os.SameFile(info, opened) {
		return Fail(storageproxy.CodeChanged, name+" changed while it was removed", nil)
	}
	s := stall{max: v.maxStall}
	for {
		var removed int
		found, err := v.sweep(ctx, r, sweepJob{dir: ".", removed: &removed})
		if err != nil {
			return err
		}
		dirs := found.dirs
		for _, d := range dirs {
			if err := v.drain(ctx, r, d, &removed); err != nil {
				return err
			}
		}
		if len(dirs) == 0 {
			switch err := v.root.Remove(name); {
			case err == nil, isNotExist(err):
				return nil
			case isNotEmpty(err):
			default:
				return removeFailure(name, err)
			}
		}
		if err := s.note(removed, name); err != nil {
			return err
		}
	}
}

// drain empties the directory top of the tree r, removes it, and does the same to the directories
// it moved out, one at a time. A path is at most two components long, except for a directory that
// could not be moved and is drained in place below its parent.
func (v *VFS) drain(ctx context.Context, r *os.Root, top string, removed *int) error {
	pending := []drainItem{{path: top}}
	for len(pending) > 0 {
		item := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if item.stuck {
			if gone, err := dropIfNotDir(r, item.path, removed); err != nil || gone {
				if err != nil {
					return err
				}
				continue
			}
		}
		found, err := v.sweep(ctx, r, sweepJob{dir: item.path, detach: true, removed: removed})
		if err != nil {
			return err
		}
		for _, p := range found.dirs {
			pending = append(pending, drainItem{path: p})
		}
		if len(found.stuck) > 0 && !item.retry {
			// The directory is read once more and removed after the ones that stayed in it. A directory
			// that is read for the second time leaves what it still cannot move to the next round.
			pending = append(pending, drainItem{path: item.path, retry: true})
			for _, p := range found.stuck {
				pending = append(pending, drainItem{path: p, stuck: true})
			}
			continue
		}
		switch err := r.Remove(item.path); {
		case err == nil:
			*removed++
		case isNotExist(err), isNotEmpty(err):
			// Gone, or it got an entry meanwhile: the next round finds what is left.
		default:
			return removeFailure(item.path, err)
		}
	}
	return nil
}

// dropIfNotDir removes p when it is not a directory any more and reports whether p is gone or was
// removed: a directory that was swapped for a link between the listing and now is not followed.
func dropIfNotDir(r *os.Root, p string, removed *int) (bool, error) {
	info, err := r.Lstat(p)
	switch {
	case err != nil && isNotExist(err):
		return true, nil
	case err != nil:
		return false, internalFailure("read "+p, err)
	case info.IsDir():
		return false, nil
	}
	if err := r.Remove(p); err != nil && !isNotExist(err) {
		return false, internalFailure("remove "+p, err)
	}
	*removed++
	return true, nil
}

// drainItem is a directory to drain. stuck marks a directory that could not be moved and is drained
// in place. retry marks a directory whose stuck subdirectories have been drained, so it is read once
// more and removed.
type drainItem struct {
	path  string
	stuck bool
	retry bool
}

// removeFailure is the Failure of a directory that cannot be removed. A busy directory is a mount
// point or in use, which a purge does not handle.
func removeFailure(p string, err error) error {
	if isBusy(err) {
		return mountPointFailure(p, err)
	}
	return internalFailure("remove "+p, err)
}

// mountPointFailure is the Failure of a directory on another file system or in use.
func mountPointFailure(p string, err error) error {
	return Fail(storageproxy.CodeInternal, p+" is busy or on another file system: a mount point inside a vfolder is not supported", err)
}

// sweepResult is the subdirectories a sweep found: the ones it moved (or, without detach, listed)
// and the ones that could not be moved.
type sweepResult struct {
	dirs  []string
	stuck []string
}

// sweepJob is a pass over the directory dir of the tree. With detach it moves every subdirectory to
// the root of the tree; without it, it only lists them. removed counts what the pass removes.
type sweepJob struct {
	dir     string
	detach  bool
	removed *int
}

// sweep reads the directory once to the end and removes its entries that are not directories. It
// returns the subdirectories: with detach, the new names of the ones it moved and the paths of the
// ones that could not be moved; without it, their names. A directory that is gone has none. It stops
// with the error of ctx between two batches. The directory is closed when sweep returns.
func (v *VFS) sweep(ctx context.Context, r *os.Root, j sweepJob) (sweepResult, error) {
	d, err := r.Open(j.dir)
	if err != nil {
		if isNotExist(err) {
			return sweepResult{}, nil
		}
		return sweepResult{}, internalFailure("open "+j.dir, err)
	}
	defer func() { _ = d.Close() }()
	var dirs, stuck []string
	for {
		if err := ctx.Err(); err != nil {
			return sweepResult{}, err
		}
		if v.beforeRead != nil {
			v.beforeRead(j.dir)
		}
		entries, err := d.ReadDir(removeBatch)
		for _, e := range entries {
			p := path.Join(j.dir, e.Name())
			switch {
			case !e.IsDir():
				if err := r.Remove(p); err == nil {
					*j.removed++
				} else if !isNotExist(err) {
					return sweepResult{}, internalFailure("remove "+p, err)
				}
			case !j.detach:
				dirs = append(dirs, e.Name())
			default:
				moved, err := v.detach(r, p, j.removed)
				if err != nil {
					return sweepResult{}, err
				}
				switch {
				case moved == p:
					stuck = append(stuck, p)
				case moved != "":
					dirs = append(dirs, moved)
				}
			}
		}
		switch {
		case err == nil:
		case isEOF(err):
			return sweepResult{dirs: dirs, stuck: stuck}, nil
		default:
			return sweepResult{}, internalFailure("read "+j.dir, err)
		}
	}
}

// detach moves the directory p to a name directly below the root of the tree and returns the new
// name. Moving a directory to another parent needs write permission on the directory itself, so a
// directory the process cannot write to (an empty one with mode 0555, for example) is refused with
// a permission error. Then detach returns p and the caller empties the directory in place. A move
// across file systems or of a busy directory (EXDEV, EBUSY) means a mount point and fails the
// purge before anything below it is removed. Any other failure of the move is an error. It returns "" for an
// entry that is gone, or that is not a directory any more: what replaced the directory is removed,
// not followed.
func (v *VFS) detach(r *os.Root, p string, removed *int) (string, error) {
	if v.beforeDetach != nil {
		v.beforeDetach(p)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", internalFailure("name a directory", err)
	}
	to := purgePrefix + id.String()
	if err := r.Rename(p, to); err != nil {
		if isNotExist(err) {
			return "", nil
		}
		switch {
		case isMountBoundary(err):
			return "", mountPointFailure(p, err)
		case !isCannotMove(err):
			return "", internalFailure("move "+p, err)
		}
		// The move was refused, so the directory stays where it is. The caller empties it there.
		return p, nil
	}
	info, err := r.Lstat(to)
	switch {
	case err != nil && isNotExist(err):
		return "", nil
	case err != nil:
		return "", internalFailure("read "+to, err)
	case !info.IsDir():
		if err := r.Remove(to); err != nil && !isNotExist(err) {
			return "", internalFailure("remove "+to, err)
		}
		*removed++
		return "", nil
	}
	return to, nil
}
