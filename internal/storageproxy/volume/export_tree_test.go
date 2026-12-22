package volume

import (
	"os"

	"golang.org/x/sys/unix"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// OnStep sets the function a deletion of the tree calls before each step.
func (t *Tree) OnStep(f func(depth, open int)) { t.onStep = f }

// WithoutExclusiveRename makes the tree rename as on a file system without a rename that replaces
// nothing.
func (t *Tree) WithoutExclusiveRename() {
	t.exclusive = func(entryRef, entryRef) error { return unix.EINVAL }
}

// FailUnlinkSource makes the unlink of the old name of a rename by a link return err, after
// removing the name when removed.
func (t *Tree) FailUnlinkSource(err error, removed bool) {
	t.unlinkSource = func(dir *os.File, name string) error {
		if removed {
			if uerr := unlinkAt(dir, name); uerr != nil {
				return uerr
			}
		}
		return err
	}
}

// FailStat makes the check of the old name after a failed unlink, and the read of every entry of
// a recursive deletion, return err.
func (t *Tree) FailStat(err error) {
	t.statEntry = func(*os.File, string) (unix.Stat_t, error) { return unix.Stat_t{}, err }
}

// StatAs makes every look at an entry report a regular file, as for an entry that is replaced
// after the look.
func (t *Tree) StatAs() {
	t.statEntry = func(*os.File, string) (unix.Stat_t, error) { return unix.Stat_t{Mode: unix.S_IFREG}, nil }
}

// Tree is the tree of the vfolder of the uploads.
func (u *Uploads) Tree() *Tree { return u.tree }

// FailSync makes every sync of the files of an upload return err.
func (u *Uploads) FailSync(err error) { u.sync = func(*os.File) error { return err } }

// FailWrite makes a write of an upload write half and return err.
func (u *Uploads) FailWrite(err error) {
	u.writeAt = func(f *os.File, b []byte, at int64) (int, error) {
		n, werr := f.WriteAt(b[:len(b)/2], at)
		if werr != nil {
			return n, werr
		}
		return n, err
	}
}

// FailTruncate makes every truncation of an upload return err.
func (u *Uploads) FailTruncate(err error) { u.truncate = func(*os.File, int64) error { return err } }

// FailUnlink makes every removal from the staging directory return err.
func (u *Uploads) FailUnlink(err error) { u.unlink = func(*os.File, string) error { return err } }

// SortedNames is sortedNames.
func SortedNames(names []string) []string { return sortedNames(names) }

// FileError is fileError.
func FileError(op errcode.Operation, err error) error { return fileError(op, err) }
