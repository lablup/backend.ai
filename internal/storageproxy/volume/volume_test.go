package volume_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

func id(n byte) uuid.UUID {
	return uuid.UUID{0, 0, 0, 0, 0, 0, 0x70, 0, 0x80, 0, 0, 0, 0, 0, 0, n}
}

func TestInitManagementModes(t *testing.T) {
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	// Running it again keeps the directories.
	if err := volume.InitManagement(root, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]os.FileMode{
		".bai":          os.ModeDir | 0o755,
		".bai/requests": os.ModeDir | os.ModeSticky | 0o770,
		".bai/state":    os.ModeDir | 0o755,
		".bai/usage":    os.ModeDir | 0o755,
	} {
		info, err := os.Lstat(filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != want {
			t.Errorf("%s mode = %v, want %v", dir, info.Mode(), want)
		}
	}
}

func TestPublishAndRead(t *testing.T) {
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	dir, err := volume.OpenDir(root, volume.RequestsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	if created, err := volume.PublishExclusive(dir, "a", []byte("one")); err != nil || !created {
		t.Fatalf("first publish = %v, %v", created, err)
	}
	if created, err := volume.PublishExclusive(dir, "a", []byte("two")); err != nil || created {
		t.Fatalf("second publish = %v, %v, want not created", created, err)
	}
	f, err := volume.ReadFile(dir, "a", 16)
	if err != nil || string(f.Data) != "one" || int(f.UID) != os.Getuid() {
		t.Fatalf("read = %+v, %v", f, err)
	}
	if err := volume.Replace(dir, "a", []byte("three")); err != nil {
		t.Fatal(err)
	}
	f, err = volume.ReadFile(dir, "a", 3)
	if err != nil || len(f.Data) != 4 {
		t.Errorf("a file over the limit reads %d bytes (%v), want limit+1", len(f.Data), err)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".bai", "requests"))
	if err != nil || len(entries) != 1 {
		t.Errorf("directory = %v (%v), want no temporary file", entries, err)
	}
}

func TestReadFileRejectsALink(t *testing.T) {
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	dir, err := volume.OpenDir(root, volume.RequestsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	if _, err := volume.PublishExclusive(dir, "real", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := dir.Symlink("real", "link"); err != nil {
		t.Fatal(err)
	}
	if _, err := volume.ReadFile(dir, "link", 16); err == nil {
		t.Error("a symbolic link was read")
	}
	if _, err := volume.ReadFile(dir, ".", 16); err == nil {
		t.Error("a directory was read")
	}
}

func TestVFSStaysInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "project")); err != nil {
		t.Fatal(err)
	}
	v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = v.Close() }()
	_, err = v.CreateFolder(context.Background(), volume.Folder{
		Scope:   storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeProject, ID: id(9)},
		VFolder: entity.NewID[entity.VFolderKind](id(2)),
	})
	if err == nil {
		t.Fatal("a folder was made through a link that leaves the root")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("%d entries were made outside the root", len(entries))
	}
	if !strings.Contains(err.Error(), "project") {
		t.Errorf("error = %v", err)
	}
}
