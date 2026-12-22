package volume

import (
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

// FileError is fileError.
func FileError(op errcode.Operation, err error) error { return fileError(op, err) }
