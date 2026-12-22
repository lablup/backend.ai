package volume

import (
	"context"
	"fmt"
	"os"
	"path"
	"slices"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// walkBatch is how many names of a directory a walk reads at once.
const walkBatch = 1024

// WalkEntry is a directory or a regular file a walk reached.
type WalkEntry struct {
	// Name is the path of the entry from the parent of the walked path, `/` separated, so it starts
	// with the name of the walked path. A walk of the root has names from the root.
	Name    string
	Dir     bool
	ModTime time.Time
	// File is the open regular file, which the walk closes after the visit. It is nil for a
	// directory.
	File *OpenedFile
}

// WalkInput is the input of a walk.
type WalkInput struct {
	// Path is the walked directory or regular file.
	Path string
	// Visit is called for every entry, a directory before its entries. Its error ends the walk and
	// is returned as it is.
	Visit func(WalkEntry) error
	// Read is called with the number of names of every batch a directory is read in, also of names
	// the walk leaves out. Its error ends the walk and is returned as it is, which bounds the names
	// the walk holds. Nil does nothing.
	Read func(names int) error
	// Step is called before each step of the walk and after each batch it reads, also when it visits
	// nothing. Nil does nothing.
	Step func()
}

// CheckSelection checks that p is a directory or a regular file that can be opened for reading. A
// link or another kind of entry is invalid input.
func (t *Tree) CheckSelection(p string) error {
	if p == "." {
		dir, err := t.descend(p, errcode.Read)
		if err != nil {
			return err
		}
		defer func() { _ = dir.Close() }()
		return nil
	}
	at, err := t.locate(p, errcode.Read)
	if err != nil {
		return err
	}
	defer func() { _ = at.dir.Close() }()
	st, err := t.statEntry(at.dir, at.name)
	switch {
	case err != nil:
		return fileError(errcode.Read, err)
	case isDirStat(st):
		dir, err := openDirAt(at.dir, at.name)
		if err != nil {
			return fileError(errcode.Read, err)
		}
		defer func() { _ = dir.Close() }()
		return nil
	case isRegularStat(st):
		f, err := openRegular(at)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		return nil
	}
	return invalidPath(errcode.Read, "the path is not a regular file or a directory")
}

// walk goes depth first through the directory Path with a stack of frames and holds only the
// deepest Tree.maxOpen of them open, as a recursive deletion does. A closed directory is opened
// again from its parent, name by name, and each one is checked to be the directory it was. A
// directory is read once, when the walk comes to it, and its frame keeps the names not yet taken in
// the order of their bytes, so the reads are linear in the names and no name is taken twice.
type walk struct {
	t  *Tree
	in WalkInput
	// base holds the walked entry.
	base   *os.File
	frames []*walkFrame
	open   int
}

type walkFrame struct {
	// name is the name in the parent, and path the Name of the entry: empty for the root.
	name string
	path string
	dev  uint64
	ino  uint64
	// dir is nil while the frame is closed.
	dir *os.File
	// pending are the names not yet taken, once the directory is listed.
	pending []string
	listed  bool
}

// Close closes the directory of the frame. It does nothing for a closed one.
func (f *walkFrame) Close() error {
	if f.dir == nil {
		return nil
	}
	err := f.dir.Close()
	f.dir = nil
	return err
}

// drop closes the directory of the frame i.
func (w *walk) drop(i int) {
	f := w.frames[i]
	if f.dir == nil {
		return
	}
	defer func() { _ = f.Close() }()
	w.open--
}

// Close closes every directory the walk holds.
func (w *walk) Close() error {
	for i := range w.frames {
		w.drop(i)
	}
	return nil
}

// Walk visits Path and what is below it. No link is followed, and a link or another kind of entry
// is left out. An entry that is gone, or has become another kind, before it is opened is left out.
// An entry that cannot be read, a directory that was replaced while the walk was below it and the
// end of ctx fail the walk. The open descriptors of a walk do not grow with the size of the tree,
// and its memory holds at most the names passed to WalkInput.Read.
func (t *Tree) Walk(ctx context.Context, in WalkInput) error {
	w := &walk{t: t, in: in, base: t.root}
	defer func() { _ = w.Close() }()
	name := "."
	if in.Path != "." {
		at, err := t.locate(in.Path, errcode.Read)
		if err != nil {
			return w.skipGone(err, in.Path)
		}
		defer func() { _ = at.dir.Close() }()
		w.base, name = at.dir, at.name
		st, err := t.statEntry(at.dir, at.name)
		if err != nil {
			return w.skipGone(err, in.Path)
		}
		if !isDirStat(st) {
			if !isRegularStat(st) {
				return nil
			}
			return w.file(at, path.Base(in.Path))
		}
	}
	entry := ""
	if in.Path != "." {
		entry = name
	}
	if err := w.enter(w.base, &walkFrame{name: name, path: entry}); err != nil {
		return err
	}
	for len(w.frames) > 0 {
		if err := ctx.Err(); err != nil {
			return fileError(errcode.Read, err)
		}
		if in.Step != nil {
			in.Step()
		}
		if t.onStep != nil {
			t.onStep(len(w.frames), w.open)
		}
		if err := w.step(ctx); err != nil {
			return err
		}
	}
	return nil
}

// skipGone is nil for an entry that is gone or has become another kind.
func (w *walk) skipGone(err error, p string) error {
	if isGone(err) {
		return nil
	}
	return fmt.Errorf("%q: %w", p, fileError(errcode.Read, err))
}

// isGone reports whether err says that an entry is not there any more, or is not the kind it was.
func isGone(err error) bool { return isNotExist(err) || isNotDirectory(err) }

// enter opens the directory of the frame in parent, pushes it and visits it. It does nothing for a
// directory that is gone.
func (w *walk) enter(parent *os.File, f *walkFrame) error {
	dir, err := openDirAt(parent, f.name)
	if err != nil {
		return w.skipGone(err, f.path)
	}
	f.dir = dir
	w.frames = append(w.frames, f)
	w.open++
	var st unix.Stat_t
	if err := unix.Fstat(int(dir.Fd()), &st); err != nil {
		return w.fail(f.path, err)
	}
	f.dev, f.ino = uint64(st.Dev), uint64(st.Ino)
	if f.dev != w.frames[0].dev {
		return w.fail(f.path, unix.EXDEV)
	}
	if i := len(w.frames) - 1 - w.t.maxOpen; i >= 0 {
		w.drop(i)
	}
	if f.path == "" {
		return nil
	}
	sec, nsec := st.Mtim.Unix()
	return w.in.Visit(WalkEntry{Name: f.path, Dir: true, ModTime: time.Unix(sec, nsec).UTC()})
}

func (w *walk) fail(p string, err error) error {
	return fmt.Errorf("%q: %w", p, fileError(errcode.Read, err))
}

// reopen opens the frame i again, from the nearest open frame above it or from the base. It
// removes the frames from one that is gone and reports false.
func (w *walk) reopen(ctx context.Context, i int) (bool, error) {
	if w.frames[i].dir != nil {
		return true, nil
	}
	from := i - 1
	for from >= 0 && w.frames[from].dir == nil {
		from--
	}
	parent := w.base
	if from >= 0 {
		parent = w.frames[from].dir
	}
	for j := from + 1; j <= i; j++ {
		if err := ctx.Err(); err != nil {
			return false, fileError(errcode.Read, err)
		}
		f := w.frames[j]
		dir, err := openDirAt(parent, f.name)
		if err != nil {
			if isGone(err) {
				w.frames = w.frames[:j]
				return false, nil
			}
			return false, w.fail(f.path, err)
		}
		f.dir = dir
		w.open++
		var st unix.Stat_t
		if err := unix.Fstat(int(dir.Fd()), &st); err != nil {
			return false, w.fail(f.path, err)
		}
		if uint64(st.Dev) != f.dev || uint64(st.Ino) != f.ino {
			return false, fmt.Errorf("%q: %w", f.path, conflict(errcode.Read, "a directory changed while it was read"))
		}
		if k := j - w.t.maxOpen; k >= 0 {
			w.drop(k)
		}
		parent = dir
	}
	return true, nil
}

// step takes the next name of the deepest directory, or leaves it when it has no more.
func (w *walk) step(ctx context.Context) error {
	i := len(w.frames) - 1
	ok, err := w.reopen(ctx, i)
	if err != nil || !ok {
		return err
	}
	f := w.frames[i]
	if !f.listed {
		if err := w.list(ctx, f); err != nil {
			return err
		}
	}
	if len(f.pending) == 0 {
		w.drop(i)
		w.frames = w.frames[:i]
		return nil
	}
	name := f.pending[0]
	f.pending = f.pending[1:]
	entry := name
	if f.path != "" {
		entry = f.path + "/" + name
	}
	st, err := w.t.statEntry(f.dir, name)
	switch {
	case err != nil:
		return w.skipGone(err, entry)
	case isDirStat(st):
		return w.enter(f.dir, &walkFrame{name: name, path: entry})
	case isRegularStat(st):
		return w.file(location{dir: f.dir, name: name}, entry)
	}
	return nil
}

// list reads all the names of the directory of the frame, whose handle has not been read.
func (w *walk) list(ctx context.Context, f *walkFrame) error {
	f.listed = true
	for {
		if err := ctx.Err(); err != nil {
			return fileError(errcode.Read, err)
		}
		names, err := f.dir.Readdirnames(walkBatch)
		if len(names) > 0 && w.in.Read != nil {
			if err := w.in.Read(len(names)); err != nil {
				return err
			}
		}
		f.pending = append(f.pending, names...)
		if w.in.Step != nil {
			w.in.Step()
		}
		if err != nil {
			f.pending = sortedNames(f.pending)
			// A directory that was removed has no more names.
			if isEOF(err) {
				return nil
			}
			return w.skipGone(err, f.path)
		}
	}
}

// sortedNames sorts the names read from a directory and drops a repeated one: a read may give a
// name twice when it is removed and made again while the directory is read.
func sortedNames(names []string) []string {
	slices.Sort(names)
	return slices.Compact(names)
}

// file visits the regular file at, which entry names. It opens it here, not with openRegular, to
// tell an entry that is gone from one that cannot be read.
func (w *walk) file(at location, entry string) error {
	f, err := openAt(at.dir, at.name, openFlags{open: unix.O_RDONLY})
	if err != nil {
		return w.skipGone(err, entry)
	}
	defer func() { _ = f.Close() }()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return w.fail(entry, err)
	}
	if !isRegularStat(st) {
		return nil
	}
	sec, nsec := st.Mtim.Unix()
	mod := time.Unix(sec, nsec).UTC()
	return w.in.Visit(WalkEntry{Name: entry, ModTime: mod, File: &OpenedFile{File: f, Size: st.Size, ModTime: mod, Inode: uint64(st.Ino)}})
}
