package buildinfo

import "runtime/debug"

const (
	// DevVersion is the version of a binary built without a release version.
	DevVersion = "devel"
	// UnknownCommit is the commit of a binary that has neither a release commit nor a VCS stamp.
	UnknownCommit = "unknown"

	vcsRevisionKey = "vcs.revision"
)

// Info is the version and the commit of a binary.
type Info struct {
	Version string
	Commit  string
}

// Read returns the Info of the running binary.
func Read() Info {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		bi = nil
	}
	return resolve(releaseVersion, releaseCommit, bi)
}

// resolve fills a release value that is empty: the version with DevVersion, the commit with the
// vcs.revision setting of bi (nil when there is no build info), else UnknownCommit.
func resolve(version, commit string, bi *debug.BuildInfo) Info {
	if version == "" {
		version = DevVersion
	}
	if commit == "" && bi != nil {
		for _, s := range bi.Settings {
			if s.Key == vcsRevisionKey {
				commit = s.Value
			}
		}
	}
	if commit == "" {
		commit = UnknownCommit
	}
	return Info{Version: version, Commit: commit}
}
