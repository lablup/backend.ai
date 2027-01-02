package sessionvalues

import "slices"

// Merge returns the values the profiles give, in their order: each value is that of the first
// profile that sets it, and a list is that of the first profile that has one. The
// supplementary gids are those of every profile, each once. The uid and the main gid both come
// from the first profile that sets the uid; with no uid anywhere, the gid comes from the first
// that sets it.
func Merge(profiles []Profile) Profile {
	var out Profile
	account := false
	for _, p := range profiles {
		if p.UID != nil && !account {
			out.UID, out.MainGID, account = p.UID, p.MainGID, true
		}
		out.UseSudo = firstSet(out.UseSudo, p.UseSudo)
		out.ClusterMode = firstSet(out.ClusterMode, p.ClusterMode)
		out.Interpolation = firstSet(out.Interpolation, p.Interpolation)
		out.ImageID = firstSet(out.ImageID, p.ImageID)
		out.Shmem = firstSet(out.Shmem, p.Shmem)
		out.StartupCommand = firstSet(out.StartupCommand, p.StartupCommand)
		out.BootstrapScript = firstSet(out.BootstrapScript, p.BootstrapScript)
		out.BatchTimeoutSec = firstSet(out.BatchTimeoutSec, p.BatchTimeoutSec)
		out.Slots = firstList(out.Slots, p.Slots)
		out.Environ = firstList(out.Environ, p.Environ)
		out.Mounts = firstList(out.Mounts, p.Mounts)
		for _, g := range p.SupplementaryGIDs {
			if !slices.Contains(out.SupplementaryGIDs, g) {
				out.SupplementaryGIDs = append(out.SupplementaryGIDs, g)
			}
		}
	}
	if !account {
		for _, p := range profiles {
			out.MainGID = firstSet(out.MainGID, p.MainGID)
		}
	}
	return out
}

func firstSet[T any](have, next *T) *T {
	if have != nil {
		return have
	}
	return next
}

func firstList[T any](have, next []T) []T {
	if len(have) > 0 {
		return have
	}
	return next
}

// ImageCommand returns the command of an image: its ENTRYPOINT followed by its CMD. It is nil
// when either is not saved, and empty for an image that has neither.
func ImageCommand(entrypoint, cmd []string) []string {
	if entrypoint == nil || cmd == nil {
		return nil
	}
	return append(append([]string{}, entrypoint...), cmd...)
}
