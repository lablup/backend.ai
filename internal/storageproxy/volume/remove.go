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
	detachedDir = ".purge-"
)

// removeTree removes the directory name and everything below it, however deep. It holds the root
// of the tree and the directory it reads (os.Root opens the components of a longer path one at a
// time, so one more descriptor is open for an instant). A link is removed, not followed. A name
// that does not exist is not an error.
//
// A pass reads a directory to the end, removes the entries that are not directories and picks a
// subdirectory. The subdirectory is moved to a name of its own directly below the root of the
// tree, so every path the pass opens is at most two components long however deep the tree is, and
// the work grows with the depth, not with its square. The emptied directories are removed on the
// way back. What a concurrent writer adds, or a listing misses, is found by the next pass, and the
// pass that finds nothing removes the tree.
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
	for {
		sub, err := clearDir(ctx, r, ".")
		if err != nil {
			return err
		}
		if sub != "" {
			if err := v.drain(ctx, r, sub); err != nil {
				return err
			}
			continue
		}
		switch err := v.root.Remove(name); {
		case err == nil, isNotExist(err):
			return nil
		case isNotEmpty(err):
		default:
			return internalFailure("remove "+name, err)
		}
	}
}

// drain removes the directory sub of the tree r, and what is below it, except what appears while it
// works.
func (v *VFS) drain(ctx context.Context, r *os.Root, sub string) error {
	stack := []string{sub}
	cur := sub
	for {
		next, err := clearDir(ctx, r, cur)
		if err != nil {
			return err
		}
		if next == "" {
			break
		}
		moved, err := v.detach(r, path.Join(cur, next))
		if err != nil {
			return err
		}
		if moved != "" {
			stack = append(stack, moved)
			cur = moved
		}
	}
	for i := len(stack) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.Remove(stack[i]); err != nil && !isNotExist(err) && !isNotEmpty(err) {
			return internalFailure("remove "+stack[i], err)
		}
	}
	return nil
}

// detach moves the directory p to a name directly below the root of the tree and returns the new
// name. When it cannot move the directory it returns p, and then the directory is emptied in
// place. It returns "" for an entry that is gone or is not a directory any more: what replaced the
// directory is removed, not followed.
func (v *VFS) detach(r *os.Root, p string) (string, error) {
	if v.beforeDetach != nil {
		v.beforeDetach(p)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", internalFailure("name a directory", err)
	}
	to := detachedDir + id.String()
	if err := r.Rename(p, to); err != nil {
		if isNotExist(err) {
			return "", nil
		}
		to = p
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
		return "", nil
	}
	return to, nil
}

// clearDir reads the directory dir of r to the end, removes the entries that are not directories
// and returns the name of one subdirectory, or "" when there is none. A directory that is gone has
// none. It stops with the error of ctx between two batches.
func clearDir(ctx context.Context, r *os.Root, dir string) (string, error) {
	d, err := r.Open(dir)
	if err != nil {
		if isNotExist(err) {
			return "", nil
		}
		return "", internalFailure("open "+dir, err)
	}
	defer func() { _ = d.Close() }()
	sub := ""
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		entries, err := d.ReadDir(removeBatch)
		for _, e := range entries {
			if e.IsDir() {
				if sub == "" {
					sub = e.Name()
				}
				continue
			}
			if err := r.Remove(path.Join(dir, e.Name())); err != nil && !isNotExist(err) {
				return "", internalFailure("remove "+path.Join(dir, e.Name()), err)
			}
		}
		switch {
		case err == nil:
		case isEOF(err):
			return sub, nil
		default:
			return "", internalFailure("read "+dir, err)
		}
	}
}
