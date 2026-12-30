package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// directory makes a directory of the mode under parent.
func directory(t *testing.T, parent, name string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(parent, name)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMountCheck(t *testing.T) {
	root := t.TempDir()
	user := directory(t, root, "user", 0o700)
	shared := directory(t, root, "shared", os.ModeSetgid|0o775)
	open := directory(t, root, "open", 0o755)
	link := filepath.Join(root, "link")
	if err := os.Symlink(user, link); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(shared)
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	uid, gid := st.Uid, st.Gid
	userDir := func(path string) kernelentrypoint.Mount {
		return kernelentrypoint.Mount{Path: path, Kind: kernelentrypoint.MountUserDirectory}
	}
	vfolder := func(path string) kernelentrypoint.Mount {
		return kernelentrypoint.Mount{Path: path, Kind: kernelentrypoint.MountVFolder}
	}
	for name, tc := range map[string]struct {
		uid, dataGID uint32
		mount        kernelentrypoint.Mount
		why          string // empty for a mount that is as expected
	}{
		"user directory":                  {uid: uid, mount: userDir(user)},
		"user directory of another uid":   {uid: uid + 1, mount: userDir(user), why: "owned by uid"},
		"user directory open to others":   {uid: uid, mount: userDir(open), why: "mode"},
		"link to a user directory":        {uid: uid, mount: userDir(link), why: "not a directory"},
		"no directory":                    {uid: uid, mount: userDir(filepath.Join(root, "none")), why: "no such file"},
		"vfolder":                         {uid: uid + 1, dataGID: gid, mount: vfolder(shared)},
		"vfolder of another group":        {uid: uid, dataGID: gid + 1, mount: vfolder(shared), why: "group"},
		"vfolder of another mode":         {uid: uid, dataGID: gid, mount: vfolder(open), why: "mode"},
		"vfolder with no data gid":        {uid: uid, mount: vfolder(shared)},
		"vfolder as kubelet makes a path": {uid: uid, mount: vfolder(open), why: "mode"},
		"unknown kind":                    {uid: uid, mount: kernelentrypoint.Mount{Path: user, Kind: "other"}, why: "kind"},
	} {
		t.Run(name, func(t *testing.T) {
			message := filepath.Join(t.TempDir(), "termination-log")
			cfg := kernelentrypoint.Config{UID: tc.uid, DataGID: tc.dataGID, Mounts: []kernelentrypoint.Mount{tc.mount}}
			err := mountCheck{cfg: cfg, message: message}.run()
			text, readErr := os.ReadFile(message)
			if tc.why == "" {
				if err != nil || !os.IsNotExist(readErr) {
					t.Fatalf("err = %v, message = %q", err, text)
				}
				return
			}
			want := "mount-mismatch " + string(tc.mount.Kind) + " " + tc.mount.Path + ": "
			if err == nil || !strings.HasPrefix(string(text), want) || !strings.Contains(string(text), tc.why) {
				t.Fatalf("err = %v, message = %q, want %q and %q", err, text, want, tc.why)
			}
		})
	}
}

// The first mount that is not as expected is the one of the message.
func TestMountCheckReportsTheFirstMismatch(t *testing.T) {
	root := t.TempDir()
	bad := directory(t, root, "bad", 0o755)
	message := filepath.Join(root, "termination-log")
	cfg := kernelentrypoint.Config{Mounts: []kernelentrypoint.Mount{
		{Path: bad, Kind: kernelentrypoint.MountVFolder},
		{Path: bad, Kind: kernelentrypoint.MountUserDirectory},
	}}
	if err := (mountCheck{cfg: cfg, message: message}).run(); err == nil {
		t.Fatal("no error")
	}
	text, err := os.ReadFile(message)
	if err != nil || !strings.HasPrefix(string(text), "mount-mismatch vfolder ") {
		t.Fatalf("message = %q, %v", text, err)
	}
}
