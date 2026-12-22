package volume

import "golang.org/x/sys/unix"

// renameExclusive renames the entry from to the entry to unless to exists.
func renameExclusive(from, to entryRef) error {
	return unix.Renameat2(from.fd, from.name, to.fd, to.name, unix.RENAME_NOREPLACE)
}
