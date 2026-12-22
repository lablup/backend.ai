package volume

import (
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
)

// FileErrorDomain is the error domain of the file requests of the clients.
const FileErrorDomain errcode.ErrorDomain = "storage-proxy-file"

// listBatch is how many entries of a directory a listing reads at once.
const listBatch = 1024

// EntryType is the type of an entry of a directory.
type EntryType string

// The entry types.
const (
	EntryFile      EntryType = "file"
	EntryDirectory EntryType = "directory"
	EntrySymlink   EntryType = "symlink"
	EntryOther     EntryType = "other"
)

// Entry is an entry of a directory as lstat reports it.
type Entry struct {
	Name    string
	Type    EntryType
	Size    int64
	ModTime time.Time
	// Mode is the permission bits with setuid (04000), setgid (02000) and sticky (01000).
	Mode uint32
}

// Tree is the files of one vfolder. Its paths are relative to the vfolder root, `/` separated, with
// `.` for the root, and pass domain/vfolder.ValidFilePath. Every directory of a path is opened from its parent without
// following a link, so no operation leaves the vfolder, whatever changes while it runs.
type Tree struct {
	root *os.Root
	// gid is the group of a directory the tree makes. Nil leaves it.
	gid *int
}

// TreeSpec names the vfolder a Tree opens.
type TreeSpec struct {
	// VolumeRoot is the path of the volume root.
	VolumeRoot string
	Scope      storageproxy.QuotaScope
	VFolder    entity.VFolderID
	// DataGID is the group of a directory the tree makes. Nil leaves it.
	DataGID *int
}

// OpenTree opens the vfolder `<kind>/<scope id>/<vfolder id>` of a volume. Close the result.
func OpenTree(s TreeSpec) (*Tree, error) {
	vol, err := os.OpenRoot(s.VolumeRoot)
	if err != nil {
		return nil, fileError(errcode.Read, err)
	}
	defer func() { _ = vol.Close() }()
	r, err := descend(vol, folderPath(s.Scope, s.VFolder), errcode.Read)
	if err != nil {
		return nil, err
	}
	return &Tree{root: r, gid: s.DataGID}, nil
}

// Close releases the vfolder root.
func (t *Tree) Close() error { return t.root.Close() }

func invalidPath(op errcode.Operation, msg string) error {
	return errcode.NewSystem(FileErrorDomain, op, errcode.InvalidInput).WithMsg(msg)
}

func conflict(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewSystem(FileErrorDomain, op, errcode.Conflict).WithMsg(msg)
}

// fileError is the error of a file system call that failed.
func fileError(op errcode.Operation, err error) error {
	switch {
	case isNotExist(err):
		return errcode.NewSystem(FileErrorDomain, op, errcode.NotFound).WithMsg("the path does not exist").Wrap(err)
	case isPermission(err):
		return errcode.NewSystem(FileErrorDomain, op, errcode.Forbidden).
			WithMsg(storageproxy.CodePermissionDenied + ": the permission of the files does not allow the operation").Wrap(err)
	case isNotEmpty(err):
		return conflict(op, "the directory is not empty").Wrap(err)
	case isNameTooLong(err):
		return invalidPath(op, "a name of the path is too long")
	case isCrossDevice(err), isBusy(err):
		return conflict(op, "the path is in use or on another file system").Wrap(err)
	}
	return errcode.NewSystem(FileErrorDomain, op, errcode.Internal).Wrap(err)
}

// openChild opens the directory name of dir. A link and a file are refused.
func openChild(dir *os.Root, name string, op errcode.Operation) (*os.Root, error) {
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, fileError(op, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, invalidPath(op, "a symbolic link is not followed")
	}
	if !info.IsDir() {
		return nil, invalidPath(op, "the path is not a directory")
	}
	sub, err := dir.OpenRoot(name)
	if err != nil {
		return nil, fileError(op, err)
	}
	same := false
	defer func() {
		if !same {
			_ = sub.Close()
		}
	}()
	// os.Root follows a link that stays inside it: check that the opened directory is the one
	// lstat read, so a link swapped in between is refused.
	opened, err := sub.Stat(".")
	if err != nil {
		return nil, fileError(op, err)
	}
	if !os.SameFile(info, opened) {
		return nil, conflict(op, "the path changed while it was opened")
	}
	same = true
	return sub, nil
}

// step opens the child name of dir and closes dir.
func step(dir *os.Root, name string, op errcode.Operation) (*os.Root, error) {
	defer func() { _ = dir.Close() }()
	return openChild(dir, name, op)
}

// descend opens the directory p below root, one name at a time. Close the result.
func descend(root *os.Root, p string, op errcode.Operation) (*os.Root, error) {
	cur, err := root.OpenRoot(".")
	if err != nil {
		return nil, fileError(op, err)
	}
	if p == "." {
		return cur, nil
	}
	for name := range strings.SplitSeq(p, "/") {
		if cur, err = step(cur, name, op); err != nil {
			return nil, err
		}
	}
	return cur, nil
}

// location is where an entry is: the directory that holds it and its name in it.
type location struct {
	dir  *os.Root
	name string
}

// locate opens the directory that holds p, which is not the root. Close the directory.
func (t *Tree) locate(p string, op errcode.Operation) (location, error) {
	if p == "." {
		return location{}, invalidPath(op, "the root of the vfolder cannot be changed")
	}
	dir, err := descend(t.root, path.Dir(p), op)
	if err != nil {
		return location{}, err
	}
	return location{dir: dir, name: path.Base(p)}, nil
}

// ListInput is the input of a listing.
type ListInput struct {
	Dir string
	// After is the name the listing starts after. Empty starts at the first name.
	After string
	// Limit is the most entries the listing returns.
	Limit int
}

// List returns at most Limit entries of the directory in the order of the bytes of their names,
// and whether there are more.
func (t *Tree) List(in ListInput) ([]Entry, bool, error) {
	dir, err := descend(t.root, in.Dir, errcode.Search)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = dir.Close() }()
	names, more, err := pageNames(dir, in)
	if err != nil {
		return nil, false, fileError(errcode.Search, err)
	}
	entries := make([]Entry, 0, len(names))
	for _, name := range names {
		info, err := dir.Lstat(name)
		if err != nil {
			if isNotExist(err) {
				continue
			}
			return nil, false, fileError(errcode.Search, err)
		}
		entries = append(entries, entryOf(info))
	}
	return entries, more, nil
}

// pageNames reads the directory in batches and keeps the first Limit names after After, so the
// memory of a listing does not grow with the directory.
func pageNames(dir *os.Root, in ListInput) ([]string, bool, error) {
	d, err := dir.Open(".")
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = d.Close() }()
	var names []string
	more := false
	for {
		batch, err := d.ReadDir(listBatch)
		for _, e := range batch {
			if in.After == "" || e.Name() > in.After {
				names = append(names, e.Name())
			}
		}
		slices.Sort(names)
		if len(names) > in.Limit {
			names, more = names[:in.Limit], true
		}
		if err != nil {
			if isEOF(err) {
				return names, more, nil
			}
			return nil, false, err
		}
	}
}

func entryOf(info fs.FileInfo) Entry {
	m := info.Mode()
	e := Entry{Name: info.Name(), Type: EntryOther, Size: info.Size(), ModTime: info.ModTime().UTC(), Mode: uint32(m.Perm())}
	switch {
	case m.IsDir():
		e.Type = EntryDirectory
	case m.IsRegular():
		e.Type = EntryFile
	case m&fs.ModeSymlink != 0:
		e.Type = EntrySymlink
	}
	if m&fs.ModeSetuid != 0 {
		e.Mode |= unix.S_ISUID
	}
	if m&fs.ModeSetgid != 0 {
		e.Mode |= unix.S_ISGID
	}
	if m&fs.ModeSticky != 0 {
		e.Mode |= unix.S_ISVTX
	}
	return e
}

// Mkdir makes the directory p, mode 2775 and the data group. Its parent exists and p does not.
func (t *Tree) Mkdir(p string) error {
	at, err := t.locate(p, errcode.Create)
	if err != nil {
		return err
	}
	defer func() { _ = at.dir.Close() }()
	if err := at.dir.Mkdir(at.name, 0o700); err != nil {
		if isExist(err) {
			return conflict(errcode.Create, "the path exists")
		}
		return fileError(errcode.Create, err)
	}
	if err := t.setDirectory(at); err != nil {
		_ = at.dir.Remove(at.name)
		return err
	}
	return nil
}

// setDirectory sets the group and the mode of a new directory through its own handle, which the
// umask does not change and a link swapped in does not redirect.
func (t *Tree) setDirectory(at location) error {
	dir, err := openChild(at.dir, at.name, errcode.Create)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	f, err := dir.Open(".")
	if err != nil {
		return fileError(errcode.Create, err)
	}
	defer func() { _ = f.Close() }()
	if t.gid != nil {
		if err := f.Chown(-1, *t.gid); err != nil {
			return fileError(errcode.Create, err)
		}
	}
	if err := f.Chmod(folderMode); err != nil {
		return fileError(errcode.Create, err)
	}
	return nil
}

// Delete removes the entry p. A link is removed, not followed. A directory that is not empty is
// removed only when recursive; what was removed before a failure stays removed.
func (t *Tree) Delete(p string, recursive bool) error {
	at, err := t.locate(p, errcode.Purge)
	if err != nil {
		return err
	}
	defer func() { _ = at.dir.Close() }()
	if _, err := at.dir.Lstat(at.name); err != nil {
		return fileError(errcode.Purge, err)
	}
	remove := at.dir.Remove
	if recursive {
		remove = at.dir.RemoveAll
	}
	if err := remove(at.name); err != nil {
		return fileError(errcode.Purge, err)
	}
	return nil
}

// entryRef is an entry of an open directory.
type entryRef struct {
	fd   int
	name string
}

// Rename renames or moves the entry from to the path to, which does not exist.
func (t *Tree) Rename(from, to string) error {
	src, err := t.locate(from, errcode.Update)
	if err != nil {
		return err
	}
	defer func() { _ = src.dir.Close() }()
	dst, err := t.locate(to, errcode.Update)
	if err != nil {
		return err
	}
	defer func() { _ = dst.dir.Close() }()
	srcDir, err := src.dir.Open(".")
	if err != nil {
		return fileError(errcode.Update, err)
	}
	defer func() { _ = srcDir.Close() }()
	dstDir, err := dst.dir.Open(".")
	if err != nil {
		return fileError(errcode.Update, err)
	}
	defer func() { _ = dstDir.Close() }()
	a := entryRef{fd: int(srcDir.Fd()), name: src.name}
	b := entryRef{fd: int(dstDir.Fd()), name: dst.name}
	err = renameExclusive(a, b)
	if err != nil && isNotSupported(err) {
		// The check and the rename are two steps here, so a path made in between is replaced.
		if _, lerr := dst.dir.Lstat(dst.name); lerr == nil {
			return conflict(errcode.Update, "the new path exists")
		}
		err = unix.Renameat(a.fd, a.name, b.fd, b.name)
	}
	switch {
	case err == nil:
		return nil
	case isExist(err):
		return conflict(errcode.Update, "the new path exists")
	case isInvalidArgument(err):
		return invalidPath(errcode.Update, "a directory cannot be moved into itself")
	}
	return fileError(errcode.Update, err)
}
