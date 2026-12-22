package volume

import (
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// OpenedFile is a regular file of a vfolder, open for reading.
type OpenedFile struct {
	*os.File
	Size    int64
	ModTime time.Time
	Inode   uint64
}

// OpenFile opens the regular file p for reading. Any other kind of entry is invalid input: it is
// checked before the open, which does not block on a FIFO, and again on what was opened. Close the
// result.
func (t *Tree) OpenFile(p string) (OpenedFile, error) {
	if p == "." {
		return OpenedFile{}, notRegular()
	}
	at, err := t.locate(p, errcode.Read)
	if err != nil {
		return OpenedFile{}, err
	}
	defer func() { _ = at.dir.Close() }()
	// A device is not opened at all, since an open alone may act on it.
	st, err := t.statEntry(at.dir, at.name)
	if err != nil {
		return OpenedFile{}, fileError(errcode.Read, err)
	}
	if !isRegularStat(st) {
		return OpenedFile{}, notRegular()
	}
	return openRegular(at)
}

// openRegular opens the entry at and checks the type of what was opened, which another writer may
// have replaced since the last look.
func openRegular(at location) (OpenedFile, error) {
	f, err := openAt(at.dir, at.name, openFlags{open: unix.O_RDONLY})
	if err != nil {
		return OpenedFile{}, fileError(errcode.Read, err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = f.Close()
		}
	}()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return OpenedFile{}, fileError(errcode.Read, err)
	}
	if !isRegularStat(st) {
		return OpenedFile{}, notRegular()
	}
	keep = true
	sec, nsec := st.Mtim.Unix()
	return OpenedFile{File: f, Size: st.Size, ModTime: time.Unix(sec, nsec).UTC(), Inode: uint64(st.Ino)}, nil
}

func isRegularStat(st unix.Stat_t) bool { return uint32(st.Mode)&unix.S_IFMT == unix.S_IFREG }

func notRegular() error { return invalidPath(errcode.Read, "the path is not a regular file") }
