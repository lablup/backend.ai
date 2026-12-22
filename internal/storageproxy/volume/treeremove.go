package volume

import (
	"context"
	"os"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// removal is the recursive deletion of a directory. It goes depth first with a stack of frames, one
// for each directory from the deleted one down, and holds only the deepest Tree.maxOpen of them
// open, so the descriptors do not grow with the depth. A closed directory is opened again from its
// parent, name by name, and each one is checked to be the directory it was: a directory that was
// moved or replaced ends the deletion, so it never goes on somewhere else.
type removal struct {
	t *Tree
	// base holds the deleted directory. The caller closes it.
	base   *os.File
	frames []*frame
	open   int
}

// frame is a directory of a removal.
type frame struct {
	name string
	dev  uint64
	ino  uint64
	// dir is nil while the frame is closed.
	dir *os.File
	// subdirs are the subdirectories found and not yet removed.
	subdirs []string
	// stalls counts the times in a row the deletion made no progress in the directory: a batch of
	// which nothing could be removed or gone into, or a directory that read as empty and could not be
	// removed.
	stalls int
}

// Close closes the directory of the frame. It does nothing for a closed one.
func (f *frame) Close() error {
	if f.dir == nil {
		return nil
	}
	err := f.dir.Close()
	f.dir = nil
	return err
}

// drop closes the directory of the frame i.
func (r *removal) drop(i int) {
	f := r.frames[i]
	if f.dir == nil {
		return
	}
	defer func() { _ = f.Close() }()
	r.open--
}

// Close closes every directory the removal holds.
func (r *removal) Close() error {
	for i := range r.frames {
		r.drop(i)
	}
	return nil
}

func (t *Tree) removeAll(ctx context.Context, at location) error {
	r := &removal{t: t, base: at.dir}
	defer func() { _ = r.Close() }()
	if err := r.push(r.base, at.name); err != nil {
		return fileError(errcode.Purge, err)
	}
	for len(r.frames) > 0 {
		if err := ctx.Err(); err != nil {
			return fileError(errcode.Purge, err)
		}
		if t.onStep != nil {
			t.onStep(len(r.frames), r.open)
		}
		if err := r.step(ctx); err != nil {
			return err
		}
	}
	return nil
}

// push opens the directory name of parent as the next frame and closes the frame that falls out of
// the open ones.
func (r *removal) push(parent *os.File, name string) error {
	dir, err := openDirAt(parent, name)
	if err != nil {
		return err
	}
	f := &frame{name: name, dir: dir}
	r.frames = append(r.frames, f)
	r.open++
	var st unix.Stat_t
	if err := unix.Fstat(int(dir.Fd()), &st); err != nil {
		return err
	}
	f.dev, f.ino = uint64(st.Dev), uint64(st.Ino)
	if f.dev != r.frames[0].dev {
		return unix.EXDEV
	}
	if i := len(r.frames) - 1 - r.t.maxOpen; i >= 0 {
		r.drop(i)
	}
	return nil
}

// reopen opens the frame i again, from the nearest open frame above it or from the base.
func (r *removal) reopen(ctx context.Context, i int) error {
	if r.frames[i].dir != nil {
		return nil
	}
	from := i - 1
	for from >= 0 && r.frames[from].dir == nil {
		from--
	}
	parent := r.base
	if from >= 0 {
		parent = r.frames[from].dir
	}
	for j := from + 1; j <= i; j++ {
		if err := ctx.Err(); err != nil {
			return fileError(errcode.Purge, err)
		}
		f := r.frames[j]
		dir, err := openDirAt(parent, f.name)
		if err != nil {
			return fileError(errcode.Purge, err)
		}
		f.dir = dir
		r.open++
		var st unix.Stat_t
		if err := unix.Fstat(int(dir.Fd()), &st); err != nil {
			return fileError(errcode.Purge, err)
		}
		if uint64(st.Dev) != f.dev || uint64(st.Ino) != f.ino {
			return conflict(errcode.Purge, "a directory changed while it was deleted")
		}
		if k := j - r.t.maxOpen; k >= 0 {
			r.drop(k)
		}
		parent = dir
	}
	return nil
}

// step does one thing with the deepest directory: goes into a subdirectory, removes the files of a
// batch of its entries, or removes it when it is empty.
func (r *removal) step(ctx context.Context) error {
	i := len(r.frames) - 1
	if err := r.reopen(ctx, i); err != nil {
		return err
	}
	f := r.frames[i]
	if n := len(f.subdirs); n > 0 {
		name := f.subdirs[n-1]
		f.subdirs = f.subdirs[:n-1]
		// A subdirectory that is gone or is no directory any more is seen by the next read.
		if err := r.push(f.dir, name); err != nil && !isNotExist(err) && !isNotDirectory(err) {
			return fileError(errcode.Purge, err)
		}
		return nil
	}
	names, err := readBatch(f.dir)
	if err != nil {
		return fileError(errcode.Purge, err)
	}
	if len(names) == 0 {
		return r.pop(ctx)
	}
	progress := false
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return fileError(errcode.Purge, err)
		}
		progressed, err := r.removeFile(f, name)
		if err != nil {
			return fileError(errcode.Purge, err)
		}
		progress = progress || progressed
	}
	if progress {
		f.stalls = 0
		return nil
	}
	if f.stalls++; f.stalls >= defaultMaxStallRounds {
		return conflict(errcode.Purge, "the entries of a directory cannot be removed")
	}
	return nil
}

// readBatch reads the first names of the directory through a handle of its own, so each read starts
// at the beginning.
func readBatch(dir *os.File) ([]string, error) {
	d, err := openDirAt(dir, ".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = d.Close() }()
	names, err := d.Readdirnames(removeBatch)
	if err != nil && !isEOF(err) {
		return nil, err
	}
	return names, nil
}

// removeFile removes the entry name of the frame if it is not a directory, else records it. It
// reports false for an entry that is gone.
func (r *removal) removeFile(f *frame, name string) (bool, error) {
	st, err := r.t.statEntry(f.dir, name)
	if err == nil {
		if isDirStat(st) {
			f.subdirs = append(f.subdirs, name)
			return true, nil
		}
		err = unlinkAt(f.dir, name)
	}
	if err != nil {
		if isNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// pop removes the deepest directory, which read as empty. One that got an entry since stays and is
// read again.
func (r *removal) pop(ctx context.Context) error {
	i := len(r.frames) - 1
	f := r.frames[i]
	r.drop(i)
	parent := r.base
	if i > 0 {
		if err := r.reopen(ctx, i-1); err != nil {
			return err
		}
		parent = r.frames[i-1].dir
	}
	if err := unix.Unlinkat(int(parent.Fd()), f.name, unix.AT_REMOVEDIR); err != nil && !isNotExist(err) {
		f.stalls++
		if !isNotEmpty(err) || f.stalls >= defaultMaxStallRounds {
			return fileError(errcode.Purge, err)
		}
		return nil
	}
	r.frames = r.frames[:i]
	return nil
}
