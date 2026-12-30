package volume_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

func scope() storageproxy.QuotaScope {
	return storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeProject, ID: id(9)}
}

func vf(n byte) entity.VFolderID { return entity.NewID[entity.VFolderKind](id(n)) }

func rel(n byte) string { return "project/" + id(9).String() + "/" + id(n).String() }

func newVFS(t *testing.T, hook func(string)) (*volume.VFS, string) {
	t.Helper()
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: os.Getgid()})
	if err != nil {
		t.Fatal(err)
	}
	v.SetBeforeCopy(hook)
	t.Cleanup(func() { _ = v.Close() })
	return v, root
}

func create(t *testing.T, v *volume.VFS, n byte) {
	t.Helper()
	if _, err := v.CreateFolder(context.Background(), volume.Folder{Scope: scope(), VFolder: vf(n)}); err != nil {
		t.Fatal(err)
	}
}

func clone(v *volume.VFS, src, dst byte, attempt int) error {
	_, err := v.CloneFolder(context.Background(), volume.Clone{
		Folder: volume.Folder{Scope: scope(), VFolder: vf(dst)}, Source: rel(src), Attempt: attempt,
	})
	return err
}

func code(err error) string {
	var f *volume.Failure
	if errors.As(err, &f) {
		return f.Code
	}
	return ""
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// leftovers lists the entries of the quota scope directory that are not vfolders of the test.
func leftovers(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "project", id(9).String()))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.Contains(e.Name(), ".partial-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestCloneCopiesALinkAsALinkAndDoesNotFollowIt(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret"), "secret")
	src := filepath.Join(root, rel(2))
	if err := os.Symlink(outside, filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(src, "dir", "a"), "a")
	if err := clone(v, 2, 3, 1); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(root, rel(3))
	target, err := os.Readlink(filepath.Join(dst, "link"))
	if err != nil || target != outside {
		t.Fatalf("link = %q (%v), want a link to %q", target, err, outside)
	}
	if info, err := os.Lstat(filepath.Join(dst, "link")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was not copied as a link: %v (%v)", info, err)
	}
	if got, err := os.ReadFile(filepath.Join(dst, "dir", "a")); err != nil || string(got) != "a" {
		t.Errorf("copied file = %q (%v)", got, err)
	}
}

func TestCloneStopsWhenAnEntryIsSwappedForALink(t *testing.T) {
	cases := map[string]struct {
		entry string
		swap  func(t *testing.T, root, other string)
	}{
		"directory to a link outside the source": {
			entry: "sub",
			swap: func(t *testing.T, root, other string) {
				p := filepath.Join(root, rel(2), "sub")
				if err := os.RemoveAll(p); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, p); err != nil {
					t.Fatal(err)
				}
			},
		},
		"directory to a link inside the source": {
			entry: "sub",
			swap: func(t *testing.T, root, _ string) {
				p := filepath.Join(root, rel(2), "sub")
				if err := os.RemoveAll(p); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("sibling", p); err != nil {
					t.Fatal(err)
				}
			},
		},
		"file to a link": {
			entry: "file",
			swap: func(t *testing.T, root, other string) {
				p := filepath.Join(root, rel(2), "file")
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(other, "secret"), p); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var root, other string
			swapped := false
			v, r := newVFS(t, func(p string) {
				if p == c.entry && !swapped {
					swapped = true
					c.swap(t, root, other)
				}
			})
			root = r
			other = filepath.Join(root, rel(8))
			write(t, filepath.Join(other, "secret"), "secret")
			create(t, v, 2)
			write(t, filepath.Join(root, rel(2), "sub", "a"), "a")
			write(t, filepath.Join(root, rel(2), "sibling", "b"), "b")
			write(t, filepath.Join(root, rel(2), "file"), "file")
			err := clone(v, 2, 3, 1)
			if err == nil {
				t.Fatal("the clone went on after an entry was swapped for a link")
			}
			if !swapped {
				t.Fatal("the hook did not run")
			}
			if _, err := os.Lstat(filepath.Join(root, rel(3))); !os.IsNotExist(err) {
				t.Errorf("the new vfolder exists: %v", err)
			}
			if l := leftovers(t, root); len(l) != 0 {
				t.Errorf("temporary copies remain: %v", l)
			}
		})
	}
}

func TestCloneOfASourceThatIsNotAVFolderPathFails(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	write(t, filepath.Join(root, rel(2)+".users", id(5).String(), "f"), "x")
	err := clone2(v, rel(2)+".users/"+id(5).String())
	if code(err) != storageproxy.CodeInvalidPath {
		t.Errorf("error = %v, want %s", err, storageproxy.CodeInvalidPath)
	}
	if err := clone2(v, "project/"+id(9).String()); code(err) != storageproxy.CodeInvalidPath {
		t.Errorf("a quota scope as the source: %v", err)
	}
}

func clone2(v *volume.VFS, source string) error {
	_, err := v.CloneFolder(context.Background(), volume.Clone{
		Folder: volume.Folder{Scope: scope(), VFolder: vf(3)}, Source: source, Attempt: 1,
	})
	return err
}

func TestTwoAttemptsOfACloneEndWithOneCompleteCopy(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	for i := range 20 {
		write(t, filepath.Join(root, rel(2), "d", string(rune('a'+i))), strings.Repeat("x", 1000))
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = clone(v, 2, 3, i+1)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("attempt %d: %v", i+1, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, rel(3), "d"))
	if err != nil || len(entries) != 20 {
		t.Errorf("copy has %d files (%v), want 20", len(entries), err)
	}
	if l := leftovers(t, root); len(l) != 0 {
		t.Errorf("temporary copies remain: %v", l)
	}
}

func TestPurgeRemovesTheTemporaryCopiesAndDoesNotFollowALink(t *testing.T) {
	v, root := newVFS(t, nil)
	create(t, v, 2)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "keep"), "keep")
	if err := os.Symlink(outside, filepath.Join(root, rel(2), "link")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{rel(2) + ".partial-1", rel(2) + ".partial-7"} {
		write(t, filepath.Join(root, p, "f"), "x")
	}
	write(t, filepath.Join(root, rel(4)+".partial-1", "f"), "another vfolder")
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(outside, "keep")); err != nil || string(got) != "keep" {
		t.Errorf("the purge followed a link: %q (%v)", got, err)
	}
	if l := leftovers(t, root); len(l) != 1 || l[0] != id(4).String()+".partial-1" {
		t.Errorf("leftovers = %v, want only the copy of another vfolder", l)
	}
	if _, err := os.Lstat(filepath.Join(root, rel(2))); !os.IsNotExist(err) {
		t.Errorf("the vfolder remains: %v", err)
	}
}

func TestPurgeOfAUserDirectoryWithContentAsRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("another owner needs root")
	}
	v, root := newVFS(t, nil)
	create(t, v, 2)
	const user = 4242
	path := rel(2) + ".users/" + id(5).String()
	err := v.CreateUserDirectory(context.Background(), volume.UserDirectory{Scope: scope(), VFolder: vf(2), Path: path, UID: user})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, path, "private", "f")
	write(t, file, "x")
	for _, p := range []string{file, filepath.Dir(file)} {
		if err := os.Chown(p, user, -1); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := v.PurgeFolder(context.Background(), volume.Purge{VFolder: vf(2), Path: rel(2)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, rel(2)+".users")); !os.IsNotExist(err) {
		t.Errorf("the user directories remain: %v", err)
	}
}

// kubelet makes a missing subPath as root: the directory is given to the user with its content.
func TestUserDirectoryOwnedByRootIsGivenToTheUserAsRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("another owner needs root")
	}
	v, root := newVFS(t, nil)
	create(t, v, 2)
	const user, other = 4242, 4343
	path := rel(2) + ".users/" + id(5).String()
	kept := filepath.Join(root, path, "kept")
	write(t, kept, "x")
	if err := os.Chmod(filepath.Join(root, path), 0o755); err != nil {
		t.Fatal(err)
	}
	in := volume.UserDirectory{Scope: scope(), VFolder: vf(2), Path: path, UID: user}
	if err := v.CreateUserDirectory(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	if uid, _ := volume.Owner(info); uid != user || info.Mode() != os.ModeDir|0o700 {
		t.Errorf("uid = %d, mode = %v", uid, info.Mode())
	}
	if got, err := os.ReadFile(kept); err != nil || string(got) != "x" {
		t.Errorf("content = %q, %v", got, err)
	}
	in.UID = other
	if err := v.CreateUserDirectory(context.Background(), in); code(err) != storageproxy.CodeOwnerMismatch {
		t.Errorf("error = %v, want %s", err, storageproxy.CodeOwnerMismatch)
	}
}

func TestUserDirectoryOfAnotherQuotaScopeIsRefused(t *testing.T) {
	v, _ := newVFS(t, nil)
	create(t, v, 2)
	other := storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeUser, ID: id(7)}
	err := v.CreateUserDirectory(context.Background(), volume.UserDirectory{
		Scope: other, VFolder: vf(2), Path: rel(2) + ".users/" + id(5).String(), UID: uint32(os.Getuid()),
	})
	if code(err) != storageproxy.CodeInvalidPath {
		t.Errorf("error = %v, want %s", err, storageproxy.CodeInvalidPath)
	}
}
