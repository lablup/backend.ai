package volume_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/storageproxy"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

func TestWorkerMakesTheStagingDirectoryAndTheUsageCountsIt(t *testing.T) {
	root := t.TempDir()
	if err := volume.InitManagement(root, -1); err != nil {
		t.Fatal(err)
	}
	v, err := volume.NewVFS(volume.VFSOptions{Name: "vol1", Root: root, DataGID: os.Getgid()})
	if err != nil {
		t.Fatal(err)
	}
	defer closeNow(v)
	scope := storageproxy.QuotaScope{Kind: storageproxy.QuotaScopeUser, ID: id(1)}
	made, err := v.CreateFolder(context.Background(), volume.Folder{Scope: scope, VFolder: vf(2)})
	if err != nil {
		t.Fatal(err)
	}
	// A scope of before, and one of the layout of main.
	main := uuid.UUID(id(3)).String()
	mainScope := main[:8] + main[9:13] + main[14:18] + main[19:23] + main[24:]
	old := filepath.Join("project", id(4).String())
	for _, d := range []string{old, mainScope} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	staging := filepath.Join(filepath.Dir(made), volume.StagingDir)
	if err := os.WriteFile(filepath.Join(root, staging, "part"), []byte("12345"), 0o664); err != nil {
		t.Fatal(err)
	}
	if err := v.RefreshUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{staging, filepath.Join(old, volume.StagingDir), filepath.Join(mainScope, volume.StagingDir)} {
		info, err := os.Lstat(filepath.Join(root, d))
		if err != nil {
			t.Fatal(err)
		}
		if _, gid := volume.Owner(info); info.Mode() != os.ModeDir|os.ModeSetgid|0o770 || int(gid) != os.Getgid() {
			t.Errorf("%s: %v gid %d", d, info.Mode(), gid)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, ".bai", "usage", "usage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var usage volume.Usage
	if err := json.Unmarshal(data, &usage); err != nil {
		t.Fatal(err)
	}
	if got := usage.Scopes["user:"+id(1).String()]; got != 5 {
		t.Errorf("usage of the scope = %d, want the 5 bytes of the staging file", got)
	}
}
