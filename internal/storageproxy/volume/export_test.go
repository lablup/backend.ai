package volume

import "os"

// SetBeforeCopy sets the function a clone calls with the path of each entry of the source, after
// lstat and before the entry is opened.
func (v *VFS) SetBeforeCopy(f func(path string)) { v.hook = f }

// SetBeforeDetach sets the function a purge calls with the path of a directory it found, before it
// moves the directory.
func (v *VFS) SetBeforeDetach(f func(path string)) { v.beforeDetach = f }

// SetBeforeRead sets the function a purge calls with the path of a directory before each read of it.
func (v *VFS) SetBeforeRead(f func(dir string)) { v.beforeRead = f }

// OnSync runs f before each sync of a file of the staging directory.
func (u *Uploads) OnSync(f func()) {
	sync := u.sync
	u.sync = func(file *os.File) error {
		f()
		return sync(file)
	}
}

// SetBeforeSweepLock sets the function a sweep calls with an expired upload before it locks it.
func (v *VFS) SetBeforeSweepLock(f func(upload string)) { v.beforeSweepLock = f }
