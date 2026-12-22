package volume

import (
	"context"
	"fmt"
	"os"
	"path"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// walkBatch is how many names of a directory a walk holds at once.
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
	// Step is called before each step of the walk, also one that visits nothing. Nil does nothing.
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
// again from its parent, name by name, and each one is checked to be the directory it was. A frame
// keeps the last name it took, so a directory is read in the order of the bytes of its names and no
// name is taken twice.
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
	// pending are the names read and not yet taken, after the last name taken, and more reports
	// that the directory has names after them.
	pending []string
	after   string
	more    bool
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

// drop closes the directory of the frame i and forgets the names it read.
func (w *walk) drop(i int) {
	f := w.frames[i]
	if f.dir == nil {
		return
	}
	defer func() { _ = f.Close() }()
	f.pending, f.more = nil, true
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
// end of ctx fail the walk. The memory and the open descriptors of a walk do not grow with the
// size of the tree.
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
	f.dir, f.more = dir, true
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
	if len(f.pending) == 0 && f.more {
		if err := w.read(ctx, f); err != nil {
			return err
		}
	}
	if len(f.pending) == 0 {
		w.drop(i)
		w.frames = w.frames[:i]
		return nil
	}
	name := f.pending[0]
	f.pending, f.after = f.pending[1:], name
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

// read reads the next names of the frame through a handle of its own, so each read starts at the
// beginning of the directory.
func (w *walk) read(ctx context.Context, f *walkFrame) error {
	d, err := openDirAt(f.dir, ".")
	if err != nil {
		// A directory that was removed has no more names.
		f.more = false
		return w.skipGone(err, f.path)
	}
	defer func() { _ = d.Close() }()
	names, more, err := pageNames(ctx, d, ListInput{After: f.after, Limit: walkBatch})
	if err != nil {
		f.more = false
		return w.skipGone(err, f.path)
	}
	f.pending, f.more = names, more
	return nil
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
