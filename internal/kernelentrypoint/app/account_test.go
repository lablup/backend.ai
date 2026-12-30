package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

func TestPasswdAndGroupLines(t *testing.T) {
	cfg := kernelentrypoint.Config{UID: 1234, MainGID: 3456, SupplementaryGID: []uint32{2345, 50}}
	got := passwdLines([]string{"root:x:0:0::/root:/bin/sh", "node:x:1234:1:::", "work:x:9:9:::"}, cfg, "/bin/sh")
	want := []string{"root:x:0:0::/root:/bin/sh", "work:*:1234:3456:User:/home/work:/bin/sh"}
	if !slices.Equal(got, want) {
		t.Errorf("passwd = %q", got)
	}
	got = groupLines([]string{"root:x:0:", "staff:x:50:alice", "work:x:9:"}, cfg)
	want = []string{"root:x:0:", "staff:x:50:alice,work", "work:x:3456:", "group2345:x:2345:work"}
	if !slices.Equal(got, want) {
		t.Errorf("group = %q", got)
	}
}

// ownConfig is the ids of the test process, so that no owner has to change.
func ownConfig() kernelentrypoint.Config {
	return kernelentrypoint.Config{UID: uint32(os.Getuid()), MainGID: uint32(os.Getgid())}
}

// imageRoot is an empty root directory of an image with /etc and the home.
func imageRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"etc", "home/work", "run"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// macOS gives a new directory the group of its parent.
	if err := os.Chown(filepath.Join(root, homeDir), os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestPrepareAccountSudoers(t *testing.T) {
	root := imageRoot(t)
	cfg := ownConfig()
	cfg.UseSudo = true
	rule := filepath.Join(root, "etc/sudoers.d/01-bai-work")
	if err := prepareAccount(root, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rule); err != nil {
		t.Errorf("no rule with sudo: %v", err)
	}
	cfg.UseSudo = false
	if err := prepareAccount(root, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rule); !os.IsNotExist(err) {
		t.Errorf("the rule stays without sudo: %v", err)
	}
}

func TestPrepareAccountMakesTheSocketDirectory(t *testing.T) {
	root := imageRoot(t)
	// An image may hold the directory with another mode.
	if err := os.MkdirAll(filepath.Join(root, kernelentrypoint.SocketDir), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := prepareAccount(root, ownConfig()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, kernelentrypoint.SocketDir)); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the socket directory: %v, %v", info, err)
	}
}

func TestPrepareAccountRefusesAMountedSocketDirectory(t *testing.T) {
	const dir = kernelentrypoint.SocketDir
	for name, tc := range map[string]struct {
		folders []string // the folders of the contract
		refused bool
	}{
		"no folder, as with a VOLUME /run":    {nil, false},
		"a folder at the root":                {[]string{"/"}, true},
		"a folder at /run":                    {[]string{"/run/"}, true},
		"a folder at the socket directory":    {[]string{dir}, true},
		"a folder at a path through a link":   {[]string{"/var/run"}, true},
		"a folder below /run":                 {[]string{"/run/secrets"}, false},
		"a folder elsewhere":                  {[]string{"/home/work", "/no/such/folder"}, false},
		"a name that starts as the directory": {[]string{dir + "-data"}, false},
	} {
		root := imageRoot(t)
		// An image links /var/run to /run.
		for _, made := range []string{"var", "run/secrets", dir + "-data"} {
			if err := os.MkdirAll(filepath.Join(root, made), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink("../run", filepath.Join(root, "var/run")); err != nil {
			t.Fatal(err)
		}
		// A folder at the socket directory is there.
		if len(tc.folders) == 1 && tc.folders[0] == dir {
			if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		cfg := ownConfig()
		for _, path := range tc.folders {
			cfg.Mounts = append(cfg.Mounts, kernelentrypoint.Mount{Path: path})
		}
		err := prepareAccount(root, cfg)
		if (err != nil) != tc.refused {
			t.Errorf("%s: %v", name, err)
		}
		// A refused directory keeps its mode.
		info, statErr := os.Stat(filepath.Join(root, dir))
		if statErr == nil && tc.refused && info.Mode().Perm() == 0o700 {
			t.Errorf("%s: the mode changed", name)
		}
	}
}

func TestPrepareAccountRefusesLinks(t *testing.T) {
	for _, name := range []string{"etc/passwd", "etc/group", "home/work", "etc", "home", "etc/sudoers.d", "run", "run/backend.ai-entrypoint"} {
		root := imageRoot(t)
		target := filepath.Join(t.TempDir(), "target")
		if err := os.WriteFile(target, []byte("secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, name)
		if name != "etc/passwd" && name != "etc/group" {
			// A link that stays inside the image, to a directory.
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(root, "moved/work"), 0o755); err != nil {
				t.Fatal(err)
			}
			up, err := filepath.Rel(filepath.Dir(link), filepath.Join(root, "moved"))
			if err != nil {
				t.Fatal(err)
			}
			target = up
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if err := prepareAccount(root, ownConfig()); err == nil {
			t.Errorf("%s as a link is taken", name)
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s was replaced: %v", name, err)
		}
	}
}

func TestGroupLinesKeepsASupplementaryGroupNamedWork(t *testing.T) {
	cfg := kernelentrypoint.Config{UID: 1234, MainGID: 3456, SupplementaryGID: []uint32{50, 60, 60}}
	got := groupLines([]string{"users:x:3456:", "work:x:50:alice"}, cfg)
	want := []string{"users:x:3456:", "group50:x:50:alice,work", "group60:x:60:work"}
	if !slices.Equal(got, want) {
		t.Errorf("group = %q", got)
	}
}
