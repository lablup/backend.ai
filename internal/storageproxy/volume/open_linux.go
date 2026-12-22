package volume

import "golang.org/x/sys/unix"

// utimeNow is the nanoseconds of a time that utimensat sets to the current one.
const utimeNow = unix.UTIME_NOW

// openBeneath opens the entry name of the directory dirfd. It uses openat2, which keeps the
// lookup below the directory and, unless crossMount, on its file system; a kernel or a sandbox
// without openat2 gets openat.
func openBeneath(dirfd int, name string, flags openFlags) (int, error) {
	how := unix.OpenHow{Flags: uint64(flags.open), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS}
	if !flags.crossMount {
		how.Resolve |= unix.RESOLVE_NO_XDEV
	}
	fd, err := unix.Openat2(dirfd, name, &how)
	// ENOSYS is an old kernel and EPERM a seccomp filter.
	if err == unix.ENOSYS || err == unix.EPERM {
		return unix.Openat(dirfd, name, flags.open, 0)
	}
	return fd, err
}
