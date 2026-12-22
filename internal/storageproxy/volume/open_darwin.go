package volume

import "golang.org/x/sys/unix"

// openBeneath opens the entry name of the directory dirfd with openat.
func openBeneath(dirfd int, name string, flags openFlags) (int, error) {
	return unix.Openat(dirfd, name, flags.open, 0)
}
