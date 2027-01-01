// Package vfoldermount reads what decides how a user mounts a vfolder, in the transaction of the
// caller: whether the user owns the personal project of the vfolder, the mount policy of the
// user, the default mount permission and whether a storage policy lets the user mount it in a
// session. It also holds the one storage policy check of an operation on a volume
// (VolumeAllows), which a file token uses too.
//
// The values are decided by domain/vfolder.CheckMount, which the caller calls: the package
// decides no permission and records no audit entry.
package vfoldermount
