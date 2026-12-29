package volume_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

// The vfolders of these tests have letters in their ids, so an upper case path differs.
const (
	mainVF    = 0xab
	otherVF   = 0xcd
	newVF     = 0xef
	userOfDir = 5
)

func hex32(n byte) string { return strings.ReplaceAll(id(n).String(), "-", "") }

// mainRel is the path of the vfolder n in the layout of main: `<scope hex>/<2>/<2>/<rest>`.
func mainRel(n byte) string {
	h := hex32(n)
	return hex32(9) + "/" + h[:2] + "/" + h[2:4] + "/" + h[4:]
}

// files lists every file and link below root with its content.
func files(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			out = append(out, p+" -> "+target)
			return err
		}
		data, err := os.ReadFile(p)
		out = append(out, p+"="+string(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func purgePath(v *volume.VFS, path string) error {
	return v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(mainVF), Path: path})
}

func cloneFrom(v *volume.VFS, source string) error {
	_, err := v.CloneFolder(context.Background(), volume.Clone{
		Folder: volume.Folder{Scope: scope(), VFolder: vf(newVF)}, Source: source, Attempt: 1,
	})
	return err
}

func userDir(v *volume.VFS, path string) error {
	return v.CreateUserDirectory(context.Background(), volume.UserDirectory{
		Scope: scope(), VFolder: vf(mainVF), Path: path, UID: uint32(os.Getuid()),
	})
}

// mainVolume holds two vfolders of one quota scope in the layout of main.
func mainVolume(t *testing.T) (*volume.VFS, string) {
	t.Helper()
	v, root := newVFS(t, nil)
	for _, n := range []byte{mainVF, otherVF} {
		write(t, filepath.Join(root, mainRel(n), "dir", "f"), "data")
		write(t, filepath.Join(root, mainRel(n)+".users", id(userOfDir).String(), "f"), "user")
	}
	return v, root
}

func TestPurgeOfAVFolderOfTheMainLayout(t *testing.T) {
	v, root := mainVolume(t)
	s := staging(t, root, hex32(9))
	mine, other := upload(mainVF, 1), upload(otherVF, 1)
	s.put(0, mine+".data", mine+".info", ".tmp-"+mine+".info", other+".data", other+".info")
	for range 2 {
		if err := purgePath(v, mainRel(mainVF)); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{mainRel(mainVF), mainRel(mainVF) + ".users"} {
		if _, err := os.Lstat(filepath.Join(root, p)); !os.IsNotExist(err) {
			t.Errorf("%s remains: %v", p, err)
		}
	}
	s.left(other+".data", other+".info")
	for _, p := range []string{"/dir/f", ".users/" + id(userOfDir).String() + "/f"} {
		if _, err := os.Lstat(filepath.Join(root, mainRel(otherVF)+p)); err != nil {
			t.Errorf("another vfolder lost %s: %v", p, err)
		}
	}
}

func TestPurgeRefusesAPathThatIsNotOfTheVFolder(t *testing.T) {
	v, root := mainVolume(t)
	create(t, v, mainVF)
	write(t, filepath.Join(root, rel(mainVF), "f"), "v2")
	before := files(t, root)
	mine, h, s := mainRel(mainVF), hex32(mainVF), hex32(9)
	for name, p := range map[string]string{
		"another vfolder of main":        mainRel(otherVF),
		"another vfolder":                rel(otherVF),
		"another scope, another vfolder": hex32(8) + "/00/00/" + hex32(otherVF)[4:],
		"dot dot after":                  mine + "/..",
		"dot dot inside":                 s + "/00/../00/" + h[4:],
		"dot dot to the scope":           s + "/00/00/..",
		"empty segment":                  s + "/00//" + h[4:],
		"empty scope":                    "/00/00/" + h[4:],
		"trailing slash":                 mine + "/",
		"upper case rest":                s + "/00/00/" + strings.ToUpper(h[4:]),
		"upper case scope":               strings.ToUpper(hex32(0xbe)) + "/00/00/" + h[4:],
		"scope with dashes":              id(9).String() + "/00/00/" + h[4:],
		"kind before the layout of main": "project/" + mine,
		"one segment short":              s + "/00/" + h[4:],
		"the parent":                     s + "/00/00",
		"one segment long":               mine + "/dir",
		"split after three":              s + "/000/0/" + h[4:],
		"split after one":                s + "/0/000/" + h[4:],
		"the user directories":           mine + ".users",
		"v2 one segment short":           "project/" + id(mainVF).String(),
		"v2 one segment long":            rel(mainVF) + "/f",
		"v2 in upper case":               "project/" + id(9).String() + "/" + strings.ToUpper(id(mainVF).String()),
		"v2 of an unknown kind":          "group/" + id(9).String() + "/" + id(mainVF).String(),
		"the management directory":       ".bai/00/00/" + h[4:],
		"the scope directory of main":    s,
		"the hex id in one segment":      s + "/" + h,
	} {
		if err := purgePath(v, p); code(err) != storageproxy.CodeInvalidPath {
			t.Errorf("%s: purge of %q = %v, want %s", name, p, err, storageproxy.CodeInvalidPath)
		}
		if after := files(t, root); !slices.Equal(before, after) {
			t.Fatalf("%s: purge of %q changed the files: %v", name, p, after)
		}
	}
}

// Every directory of a path, and the vfolder itself, in turn is a link to where it was moved.
func TestAPathThroughALinkIsRefused(t *testing.T) {
	for _, path := range []string{mainRel(mainVF), rel(mainVF)} {
		t.Run(path+".users", func(t *testing.T) {
			v, root := newVFS(t, nil)
			write(t, filepath.Join(root, path, "f"), "data")
			write(t, filepath.Join(root, "kept", "f"), "kept")
			kept := filepath.Join(root, "kept")
			if err := os.Chmod(kept, 0o700); err != nil {
				t.Fatal(err)
			}
			users := filepath.Join(root, path+".users")
			target, err := filepath.Rel(filepath.Dir(users), kept)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, users); err != nil {
				t.Fatal(err)
			}
			before := files(t, root)
			err = userDir(v, path+".users/"+id(userOfDir).String())
			if code(err) != storageproxy.CodeInvalidPath {
				t.Errorf("user directory = %v, want %s", err, storageproxy.CodeInvalidPath)
			}
			info, err := os.Lstat(kept)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o700 {
				t.Errorf("mode of the target = %v, want 0700", info.Mode().Perm())
			}
			entries, err := os.ReadDir(kept)
			if err != nil || len(entries) != 1 {
				t.Errorf("the target holds %v (%v), want f alone", entries, err)
			}
			if after := files(t, root); !slices.Equal(before, after) {
				t.Errorf("the files changed: %v, want %v", after, before)
			}
		})
		parts := strings.Split(path, "/")
		for i := range parts {
			linked := strings.Join(parts[:i+1], "/")
			t.Run(linked, func(t *testing.T) {
				v, root := newVFS(t, nil)
				write(t, filepath.Join(root, path, "f"), "data")
				kept := filepath.Join(root, "kept")
				if err := os.Rename(filepath.Join(root, linked), kept); err != nil {
					t.Fatal(err)
				}
				target, err := filepath.Rel(filepath.Dir(filepath.Join(root, linked)), kept)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(root, linked)); err != nil {
					t.Fatal(err)
				}
				before := files(t, root)
				for name, err := range map[string]error{
					"purge":          purgePath(v, path),
					"clone":          cloneFrom(v, path),
					"user directory": userDir(v, path+".users/"+id(userOfDir).String()),
				} {
					if code(err) != storageproxy.CodeInvalidPath {
						t.Errorf("%s = %v, want %s", name, err, storageproxy.CodeInvalidPath)
					}
				}
				if after := files(t, root); !slices.Equal(before, after) {
					t.Errorf("the files changed: %v, want %v", after, before)
				}
				if _, err := os.Lstat(filepath.Join(root, path+".users")); !os.IsNotExist(err) {
					t.Errorf("a user directory was made: %v", err)
				}
			})
		}
	}
}

func TestCloneOfAVFolderOfTheMainLayout(t *testing.T) {
	v, root := mainVolume(t)
	if err := cloneFrom(v, mainRel(mainVF)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, rel(newVF), "dir", "f"))
	if err != nil || string(got) != "data" {
		t.Errorf("the copy = %q (%v), want data", got, err)
	}
}

func TestCloneRefusesAPathThatIsNotOfAVFolderOfMain(t *testing.T) {
	v, root := mainVolume(t)
	h := hex32(mainVF)
	for _, p := range []string{
		hex32(9) + "/00/00", mainRel(mainVF) + "/dir", hex32(9) + "/00/00/" + strings.ToUpper(h[4:]),
		hex32(9) + "/00/../00/" + h[4:], hex32(9) + "/000/0/" + h[4:], mainRel(mainVF) + ".users",
	} {
		if err := cloneFrom(v, p); code(err) != storageproxy.CodeInvalidPath {
			t.Errorf("clone of %q = %v, want %s", p, err, storageproxy.CodeInvalidPath)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, rel(newVF))); !os.IsNotExist(err) {
		t.Errorf("the new vfolder exists: %v", err)
	}
}

func TestUserDirectoryOfAVFolderOfTheMainLayout(t *testing.T) {
	v, root := newVFS(t, nil)
	write(t, filepath.Join(root, mainRel(mainVF), "f"), "data")
	write(t, filepath.Join(root, mainRel(otherVF), "f"), "data")
	user := id(userOfDir).String()
	h := hex32(mainVF)
	for name, p := range map[string]string{
		"another vfolder": mainRel(otherVF) + ".users/" + user,
		"another scope":   hex32(8) + "/00/00/" + h[4:] + ".users/" + user,
		"dot dot":         hex32(9) + "/00/../00/" + h[4:] + ".users/" + user,
		"upper case":      hex32(9) + "/00/00/" + strings.ToUpper(h[4:]) + ".users/" + user,
		"inside":          mainRel(mainVF) + "/d.users/" + user,
	} {
		if err := userDir(v, p); code(err) != storageproxy.CodeInvalidPath {
			t.Errorf("%s: %q = %v, want %s", name, p, err, storageproxy.CodeInvalidPath)
		}
	}
	p := mainRel(mainVF) + ".users/" + user
	if err := userDir(v, p); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(root, p))
	if err != nil {
		t.Fatal(err)
	}
	if uid, _ := volume.Owner(info); !info.IsDir() || info.Mode().Perm() != 0o700 || int(uid) != os.Getuid() {
		t.Errorf("user directory = %v of uid %d", info.Mode(), uid)
	}
}
