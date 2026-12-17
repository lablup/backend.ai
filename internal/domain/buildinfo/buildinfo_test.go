package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	stamped := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: "abc123"}}}
	unstamped := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "CGO_ENABLED", Value: "0"}}}
	cases := []struct {
		name            string
		version, commit string
		bi              *debug.BuildInfo
		want            Info
	}{
		{"release values win over the VCS stamp", "v2-1.0.0", "deadbeef", stamped, Info{Version: "v2-1.0.0", Commit: "deadbeef"}},
		{"no release values use devel and the VCS stamp", "", "", stamped, Info{Version: DevVersion, Commit: "abc123"}},
		{"a release version alone keeps the VCS commit", "v2-1.0.0", "", stamped, Info{Version: "v2-1.0.0", Commit: "abc123"}},
		{"no stamp gives unknown", "", "", unstamped, Info{Version: DevVersion, Commit: UnknownCommit}},
		{"no build info gives unknown", "", "", nil, Info{Version: DevVersion, Commit: UnknownCommit}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolve(c.version, c.commit, c.bi); got != c.want {
				t.Errorf("resolve = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestReadWithoutReleaseValues(t *testing.T) {
	got := Read()
	if got.Version != DevVersion {
		t.Errorf("Version = %q, want %q", got.Version, DevVersion)
	}
	if got.Commit == "" {
		t.Error("Commit is empty")
	}
}
