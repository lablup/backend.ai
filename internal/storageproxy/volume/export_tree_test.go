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

// SortedNames is sortedNames.
func SortedNames(names []string) []string { return sortedNames(names) }

// FileError is fileError.
func FileError(op errcode.Operation, err error) error { return fileError(op, err) }
