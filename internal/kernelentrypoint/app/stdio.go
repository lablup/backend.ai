package app

import (
	"fmt"
	"os"
	"syscall"
)

// ownStdio changes the owner of the files to the user, as fixStdioPermissions of runc does: the
// runtime makes the pipes of a container owned by root with mode 0600, so the user could not open
// /dev/stderr. The group stays. It leaves /dev/null and a file whose owner cannot be changed.
func ownStdio(uid int, files ...*os.File) error {
	var null syscall.Stat_t
	if err := syscall.Stat(os.DevNull, &null); err != nil {
		return fmt.Errorf("stat %s: %w", os.DevNull, err)
	}
	for _, file := range files {
		info, err := file.Stat()
		if err != nil {
			return err
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return fmt.Errorf("no owner of %s", file.Name())
		}
		if int(stat.Uid) == uid || stat.Rdev == null.Rdev {
			continue
		}
		// EINVAL: the group has no mapping in the user namespace. EPERM: the owner has none.
		// EROFS: the file system is read-only.
		switch err := syscall.Fchown(int(file.Fd()), uid, int(stat.Gid)); err {
		case nil, syscall.EINVAL, syscall.EPERM, syscall.EROFS:
		default:
			return &os.PathError{Op: "chown", Path: file.Name(), Err: err}
		}
	}
	return nil
}
