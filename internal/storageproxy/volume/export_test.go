package volume

// SetBeforeCopy sets the function a clone calls with the path of each entry of the source, after
// lstat and before the entry is opened.
func (v *VFS) SetBeforeCopy(f func(path string)) { v.hook = f }
