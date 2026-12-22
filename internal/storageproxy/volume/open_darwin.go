package volume

import "golang.org/x/sys/unix"

// utimeNow is the nanoseconds of a time that utimensat sets to the current one: UTIME_NOW of
// <sys/stat.h>, which golang.org/x/sys/unix does not define for darwin.
const utimeNow = -1

// openBeneath opens the entry name of the directory dirfd with openat.
func openBeneath(dirfd int, name string, flags openFlags) (int, error) {
	return unix.Openat(dirfd, name, flags.open, 0)
}
