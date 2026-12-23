package volume

import (
	"context"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// The error domains of the file requests of the clients. SpaceErrorDomain is a full volume or quota.
const (
	FileErrorDomain  errcode.ErrorDomain = "storage-proxy-file"
	SpaceErrorDomain errcode.ErrorDomain = "storage-proxy-space"
)

const (
	// listBatch is how many entries of a directory a listing reads at once.
	listBatch = 1024
	// defaultMaxOpenDirs is the number of directories a deletion or a walk holds open when
	// TreeSpec.MaxOpenDirs is 0.
	defaultMaxOpenDirs = 32
)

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
// `.` for the root, and pass domain/vfolder.ValidFilePath. Every directory of a path is opened from
// its parent with openat and O_NOFOLLOW, so no operation follows a link or leaves the vfolder,
// whatever changes while it runs.
type Tree struct {
	root *os.File
	// gid is the group of a directory the tree makes. Nil leaves it.
	gid     *int
	maxOpen int
	// exclusive renames an entry unless the new one exists. Tests replace it.
	exclusive func(from, to entryRef) error
	// unlinkSource removes the old name of a file renamed by a link. statEntry reads an entry for the
	// check of that name and for a recursive deletion. Tests replace them.
	unlinkSource func(dir *os.File, name string) error
	statEntry    func(dir *os.File, name string) (unix.Stat_t, error)
	// onStep is called by a deletion and a walk before each step with the depth it is at and the
	// number of directories it holds open. Tests set it.
	onStep func(depth, open int)
}

// TreeSpec names the vfolder a Tree opens.
type TreeSpec struct {
	// VolumeRoot is the path of the volume root.
	VolumeRoot string
	Scope      storageproxy.QuotaScope
	VFolder    entity.VFolderID
	// RelativePath is the folder of the vfolder relative to the volume root. Empty means
	// `<kind>/<scope id>/<vfolder id>`.
	RelativePath string
	// DataGID is the group of a directory the tree makes. Nil leaves it.
	DataGID *int
	// MaxOpenDirs is the most directories below the start a deletion or a walk holds open. Zero
	// means 32.
	MaxOpenDirs int
}

// openFlags are the flags of openBeneath.
type openFlags struct {
	open int
	// crossMount lets the entry be on another file system than its directory.
	crossMount bool
}

// openAt opens the entry name of dir without following a link. It never blocks: a FIFO or a device
// opens at once, so a caller that opens a file checks its type on the result.
func openAt(dir *os.File, name string, flags openFlags) (*os.File, error) {
	flags.open |= unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
	for {
		fd, err := openBeneath(int(dir.Fd()), name, flags)
		if err == nil {
			return os.NewFile(uintptr(fd), name), nil
		}
		if !isInterrupted(err) {
			return nil, err
		}
	}
}

// openDirAt opens the directory name of dir, on the file system of dir.
func openDirAt(dir *os.File, name string) (*os.File, error) {
	return openAt(dir, name, openFlags{open: unix.O_RDONLY | unix.O_DIRECTORY})
}

func statAt(dir *os.File, name string) (unix.Stat_t, error) {
	var st unix.Stat_t
	err := unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW)
	return st, err
}

func unlinkAt(dir *os.File, name string) error {
	return unix.Unlinkat(int(dir.Fd()), name, 0)
}

func isDirStat(st unix.Stat_t) bool { return uint32(st.Mode)&unix.S_IFMT == unix.S_IFDIR }

// OpenTree opens the folder of a vfolder of a volume. A quota scope may be a file system of its
// own, so the way to the vfolder crosses mounts; nothing below it does. No link on the way is
// followed, and a RelativePath that is not a path inside the volume is invalid input. Close the
// result.
func OpenTree(s TreeSpec) (*Tree, error) {
	folder := s.RelativePath
	if folder == "" {
		folder = folderPath(s.Scope, s.VFolder)
	} else if storageproxy.ValidateRelativePath(folder) != nil {
		return nil, invalidPath(errcode.Read, "the folder of the vfolder is not a path inside the volume")
	}
	vol, err := os.Open(s.VolumeRoot)
	if err != nil {
		return nil, fileError(errcode.Read, err)
	}
	defer func() { _ = vol.Close() }()
	cur, err := openDirAt(vol, ".")
	if err != nil {
		return nil, fileError(errcode.Read, err)
	}
	for name := range strings.SplitSeq(folder, "/") {
		if cur, err = step(cur, name, openFlags{open: unix.O_RDONLY | unix.O_DIRECTORY, crossMount: true}); err != nil {
			return nil, fileError(errcode.Read, err)
		}
	}
	maxOpen := s.MaxOpenDirs
	if maxOpen <= 0 {
		maxOpen = defaultMaxOpenDirs
	}
	return &Tree{
		root: cur, gid: s.DataGID, maxOpen: maxOpen,
		exclusive: renameExclusive, unlinkSource: unlinkAt, statEntry: statAt,
	}, nil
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
	case isCanceled(err):
		// The client is gone or the server stops: not a failure of the server, so not a 5xx.
		return conflict(op, "the request was cancelled before the operation ended").Wrap(err)
	case isNotExist(err):
		return errcode.NewSystem(FileErrorDomain, op, errcode.NotFound).WithMsg(vfolder.PathMissingMessage).Wrap(err)
	case isNotDirectory(err):
		return invalidPath(op, "the path is not a directory or goes through a symbolic link")
	case isPermission(err):
		return errcode.NewSystem(FileErrorDomain, op, errcode.Forbidden).
			WithMsg(storageproxy.CodePermissionDenied + ": the permission of the files does not allow the operation").Wrap(err)
	case isNoSpace(err):
		// errcode has no kind for 507, so a full volume or quota is a conflict of its own domain.
		return errcode.NewSystem(SpaceErrorDomain, op, errcode.Conflict).
			WithMsg("insufficient_storage: the volume or the quota is full").Wrap(err)
	case isNotEmpty(err):
		return conflict(op, "the directory is not empty").Wrap(err)
	case isNameTooLong(err):
		return invalidPath(op, "a name of the path is too long")
	case isCrossDevice(err), isBusy(err):
		return conflict(op, "the path is in use or on another file system").Wrap(err)
	}
	return errcode.NewSystem(FileErrorDomain, op, errcode.Internal).Wrap(err)
}

// step opens the child name of dir and closes dir.
func step(dir *os.File, name string, flags openFlags) (*os.File, error) {
	defer func() { _ = dir.Close() }()
	return openAt(dir, name, flags)
}

// descend opens the directory p below the vfolder root, one name at a time. Close the result.
func (t *Tree) descend(p string, op errcode.Operation) (*os.File, error) {
	cur, err := openDirAt(t.root, ".")
	if err != nil {
		return nil, fileError(op, err)
	}
	if p == "." {
		return cur, nil
	}
	for name := range strings.SplitSeq(p, "/") {
		if cur, err = step(cur, name, openFlags{open: unix.O_RDONLY | unix.O_DIRECTORY}); err != nil {
			return nil, fileError(op, err)
		}
	}
	return cur, nil
}

// location is where an entry is: the directory that holds it and its name in it.
type location struct {
	dir  *os.File
	name string
}

// locate opens the directory that holds p, which is not the root. Close the directory.
func (t *Tree) locate(p string, op errcode.Operation) (location, error) {
	if p == "." {
		return location{}, invalidPath(op, "the root of the vfolder cannot be changed")
	}
	dir, err := t.descend(path.Dir(p), op)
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

// ListPage is a part of a listing.
type ListPage struct {
	Entries []Entry
	// Next is the last name of the page when there are more names, to start the next page after.
	// Empty at the end. An entry that is gone before it is read is not in Entries and still counts.
	Next string
}

// List returns at most Limit entries of the directory in the order of the bytes of their names. It
// stops reading when ctx ends.
func (t *Tree) List(ctx context.Context, in ListInput) (ListPage, error) {
	dir, err := t.descend(in.Dir, errcode.Search)
	if err != nil {
		return ListPage{}, err
	}
	defer func() { _ = dir.Close() }()
	names, more, err := pageNames(ctx, dir, in)
	if err != nil {
		return ListPage{}, fileError(errcode.Search, err)
	}
	page := ListPage{Entries: make([]Entry, 0, len(names))}
	if more && len(names) > 0 {
		page.Next = names[len(names)-1]
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return ListPage{}, fileError(errcode.Search, err)
		}
		st, err := t.statEntry(dir, name)
		if err != nil {
			if isNotExist(err) {
				continue
			}
			return ListPage{}, fileError(errcode.Search, err)
		}
		page.Entries = append(page.Entries, entryOf(name, st))
	}
	return page, nil
}

// pageNames reads the directory in batches and keeps the first Limit names after After, so the
// memory of a listing does not grow with the directory.
func pageNames(ctx context.Context, dir *os.File, in ListInput) ([]string, bool, error) {
	var names []string
	more := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		batch, err := dir.Readdirnames(listBatch)
		for _, name := range batch {
			if in.After == "" || name > in.After {
				names = append(names, name)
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

func entryOf(name string, st unix.Stat_t) Entry {
	mode := uint32(st.Mode)
	// Stat_t of golang.org/x/sys/unix names the field Mtim on darwin too; Mtimespec is the name in the standard syscall package.
	sec, nsec := st.Mtim.Unix()
	e := Entry{Name: name, Type: EntryOther, Size: st.Size, ModTime: time.Unix(sec, nsec).UTC(), Mode: mode & 0o7777}
	switch mode & unix.S_IFMT {
	case unix.S_IFDIR:
		e.Type = EntryDirectory
	case unix.S_IFREG:
		e.Type = EntryFile
	case unix.S_IFLNK:
		e.Type = EntrySymlink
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
	if err := unix.Mkdirat(int(at.dir.Fd()), at.name, 0o700); err != nil {
		if isExist(err) {
			return conflict(errcode.Create, "the path exists")
		}
		return fileError(errcode.Create, err)
	}
	if err := t.setDirectory(at); err != nil {
		_ = unix.Unlinkat(int(at.dir.Fd()), at.name, unix.AT_REMOVEDIR)
		return err
	}
	return nil
}

// setDirectory sets the group and the mode of a new directory through its own handle, which the
// umask does not change and a link swapped in does not redirect.
func (t *Tree) setDirectory(at location) error {
	dir, err := openDirAt(at.dir, at.name)
	if err != nil {
		return fileError(errcode.Create, err)
	}
	defer func() { _ = dir.Close() }()
	if t.gid != nil {
		if err := dir.Chown(-1, *t.gid); err != nil {
			return fileError(errcode.Create, err)
		}
	}
	if err := dir.Chmod(folderMode); err != nil {
		return fileError(errcode.Create, err)
	}
	return nil
}

// Delete removes the entry p. A link is removed, not followed. A directory that is not empty is
// removed only when recursive; what was removed before a failure or the end of ctx stays removed,
// and nothing is renamed.
func (t *Tree) Delete(ctx context.Context, p string, recursive bool) error {
	at, err := t.locate(p, errcode.Purge)
	if err != nil {
		return err
	}
	defer func() { _ = at.dir.Close() }()
	st, err := statAt(at.dir, at.name)
	if err != nil {
		return fileError(errcode.Purge, err)
	}
	flags := 0
	if isDirStat(st) {
		if recursive {
			return t.removeAll(ctx, at)
		}
		flags = unix.AT_REMOVEDIR
	}
	if err := unix.Unlinkat(int(at.dir.Fd()), at.name, flags); err != nil {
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
	a := entryRef{fd: int(src.dir.Fd()), name: src.name}
	b := entryRef{fd: int(dst.dir.Fd()), name: dst.name}
	err = t.exclusive(a, b)
	if err != nil && isNotSupported(err) {
		err = t.renameWithoutFlag(src, dst)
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

// renameWithoutFlag renames where the file system has no rename that replaces nothing, as NFS. A
// regular file is linked to the new name, which fails when it exists, and then unlinked. When the
// unlink fails, the new name is removed only if the old one still names the file: a server may
// have removed it and answered with an error, and the new name is then all there is. A
// directory, another kind of entry and a file that cannot be linked are checked and then renamed,
// which replaces what is made at the new path in between.
func (t *Tree) renameWithoutFlag(src, dst location) error {
	a, b := int(src.dir.Fd()), int(dst.dir.Fd())
	st, err := statAt(src.dir, src.name)
	if err != nil {
		return err
	}
	if uint32(st.Mode)&unix.S_IFMT == unix.S_IFREG {
		err := unix.Linkat(a, src.name, b, dst.name, 0)
		if err == nil {
			err := t.unlinkSource(src.dir, src.name)
			if err == nil || isNotExist(err) {
				return nil
			}
			if now, serr := t.statEntry(src.dir, src.name); serr == nil && now.Dev == st.Dev && now.Ino == st.Ino {
				_ = unix.Unlinkat(b, dst.name, 0)
			}
			return err
		}
		if !isLinkRefused(err) {
			return err
		}
	}
	if _, err := statAt(dst.dir, dst.name); err == nil {
		return unix.EEXIST
	}
	return unix.Renameat(a, src.name, b, dst.name)
}
