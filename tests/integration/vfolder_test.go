//go:build integration

package integration

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// These tests make vfolders and run sessions that mount them through the manager API, with the
// Storage Proxy of `scripts/k8s-local.sh proxy-up` (BEP-1100) on the volume directory the PV of
// the kind cluster points to. The Manager worker in this process asks the Storage Proxy for the
// folders. They skip without the variables of `scripts/k8s-local.sh proxy-env`; the session tests
// of the cluster skip without those of `scripts/k8s-local.sh env`.

const (
	// mountPath is where a session mounts its vfolder.
	mountPath = "/home/work/data"
	// quiet is how long the test watches that a purge does not happen.
	quiet = 4 * time.Second
	// setgid is the mode bit of a directory whose files take its group.
	setgid = os.ModeSetgid
)

// createVFolder makes a vfolder of the project on the volume of the Storage Proxy and returns its id.
func (w *world) createVFolder(name string) string {
	w.t.Helper()
	body := fmt.Sprintf(`{"name":%q,"project_id":%q,"storage_volume_id":%q,"default_mount_permission":"read_write"}`, name, w.project, w.volume)
	return idOf(w.t, w.send(http.MethodPost, "/vfolders", body, http.StatusCreated))
}

// folderPath returns the directory of the vfolder on the host: the relative path the Storage
// Proxy reported, under the root of the volume.
func (w *world) folderPath(vfolder string) string {
	w.t.Helper()
	var rel string
	err := w.pool.QueryRow(w.t.Context(), `SELECT COALESCE(relative_path, '') FROM vfolders WHERE id = $1`, vfolder).Scan(&rel)
	if err != nil || rel == "" {
		w.t.Fatalf("the relative path of the vfolder %s = %q (%v)", vfolder, rel, err)
	}
	return filepath.Join(w.storage.dir, rel)
}

// requireFolder fails the test unless dir is a directory of the data group with the group
// permissions and the setgid bit.
func (w *world) requireFolder(dir string) {
	w.t.Helper()
	info, err := os.Stat(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	if !info.IsDir() || info.Mode()&setgid == 0 || info.Mode().Perm() != 0o775 {
		w.t.Errorf("%s: mode %v, want a directory with setgid and 0775", dir, info.Mode())
	}
	if gid := gidOf(info); gid != w.storage.gid {
		w.t.Errorf("%s: gid %d, want the data gid %d", dir, gid, w.storage.gid)
	}
}

func gidOf(info os.FileInfo) int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(st.Gid)
	}
	return -1
}

// waitFolderGone waits until the directory does not exist.
func (w *world) waitFolderGone(dir string) {
	w.t.Helper()
	waitUntil(w.t, "the directory "+dir+" to be deleted", k8sWait, func() bool {
		_, err := os.Stat(dir)
		return os.IsNotExist(err)
	})
}

// withMount adds the mount of the vfolder to the body of a session.
func withMount(body, vfolder string) string {
	mount := fmt.Sprintf(`{"mounts":[{"vfolder_id":%q,"mount_destination":%q,"mount_permission":"read_write"}],"project_id"`, vfolder, mountPath)
	return strings.Replace(body, `{"project_id"`, mount, 1)
}

// stays checks for quiet that cond holds and fails the test when it does not.
func (w *world) stays(what string, cond func() bool) {
	w.t.Helper()
	deadline := time.Now().Add(quiet)
	for time.Now().Before(deadline) {
		if !cond() {
			w.t.Fatalf("%s did not stay", what)
		}
		select {
		case <-w.t.Context().Done():
			w.t.Fatal(w.t.Context().Err())
		case <-time.After(checkEvery):
		}
	}
}

func (w *world) vfolderState(id string) (int, string) {
	status, body := call(w.t, http.MethodGet, w.api+"/vfolders/"+id, "")
	state, _ := body["state"].(string)
	return status, state
}

func TestVFolderIsCreatedDeletedAndPurgedOnTheStorageProxy(t *testing.T) {
	w := newWorldWith(t, worldOptions{storage: true})
	id := w.createVFolder("data")
	w.waitState("/vfolders/"+id, "ready")
	dir := w.folderPath(id)
	w.requireFolder(dir)

	w.send(http.MethodPost, "/vfolders/"+id+"/delete", "", http.StatusOK)
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("a soft deleted vfolder lost its directory: %v", err)
	}
	w.send(http.MethodPost, "/vfolders/"+id+"/purge", "", http.StatusAccepted)
	waitUntil(t, "the vfolder to be gone", k8sWait, gone(t, w.api+"/vfolders/"+id))
	w.waitFolderGone(dir)
}

func TestVFolderOfARunningSessionIsNotDeletedNorPurgedUntilTheSessionEnds(t *testing.T) {
	w := newWorldWith(t, worldOptions{runtime: fakeRuntime, storage: true})
	vfolder := w.createVFolder("data")
	w.waitState("/vfolders/"+vfolder, "ready")
	dir := w.folderPath(vfolder)

	id := idOf(t, w.send(http.MethodPost, "/sessions", withMount(w.sessionBody("mounting", w.image, 1), vfolder), http.StatusCreated))
	w.waitSession(id, "running")
	// The API refuses a soft delete while a kernel mounts the vfolder, and a purge of a vfolder
	// that is not soft deleted.
	w.send(http.MethodPost, "/vfolders/"+vfolder+"/delete", "", http.StatusConflict)
	w.send(http.MethodPost, "/vfolders/"+vfolder+"/purge", "", http.StatusConflict)
	// The API cannot make a purge request for a mounted vfolder, but a session that starts in the
	// same moment as the delete can leave one. The UPDATE writes that row, which reaches the
	// worker: it must leave the folder alone while a kernel mounts it.
	_, err := w.pool.Exec(t.Context(), `UPDATE vfolders SET state = 'deleted', deleted_at = now(), desired_state = 'purged' WHERE id = $1`, vfolder)
	if err != nil {
		t.Fatal(err)
	}
	// purging proves the worker saw the request; the folder operation must not follow.
	w.waitState("/vfolders/"+vfolder, "purging")
	w.stays("the folder of the vfolder of a running session", func() bool {
		var requested int
		err := w.pool.QueryRow(t.Context(), `SELECT count(*) FROM runtime_objects WHERE external_kind = 'storage_operation' AND external_id = $1`, "purge_folder:"+vfolder).Scan(&requested)
		_, statErr := os.Stat(dir)
		return err == nil && requested == 0 && statErr == nil
	})
	if status, _ := w.vfolderState(vfolder); status != http.StatusOK {
		t.Fatalf("the vfolder of a running session is gone: %d", status)
	}

	w.send(http.MethodPost, "/sessions/"+id+"/terminate", `{}`, http.StatusAccepted)
	w.waitSession(id, "terminated")
	waitUntil(t, "the vfolder to be gone", k8sWait, gone(t, w.api+"/vfolders/"+vfolder))
	w.waitFolderGone(dir)
}

func TestKubernetesSessionWritesToAVFolderOfTheStorage(t *testing.T) {
	requireExec(t)
	w := newWorldWith(t, worldOptions{runtime: kubernetesRuntime, storage: true})
	vfolder := w.createVFolder("data")
	w.waitState("/vfolders/"+vfolder, "ready")
	dir := w.folderPath(vfolder)
	w.requireFolder(dir)

	id := idOf(t, w.send(http.MethodPost, "/sessions", withMount(w.sessionBody("writer", w.image, 1), vfolder), http.StatusCreated))
	w.track(id)
	w.waitSession(id, "running")
	pods, err := w.cluster.kube.CoreV1().Pods(k8sNamespace).List(t.Context(), metav1.ListOptions{LabelSelector: labelSession + "=" + id})
	if err != nil || len(pods.Items) != 1 {
		t.Fatalf("the Pods of the session = %d (%v), want 1", len(pods.Items), err)
	}
	if out, err := w.exec(pods.Items[0].Name, "sh", "-c", "echo hello > "+mountPath+"/hello.txt"); err != nil {
		t.Fatalf("write a file in the kernel: %v\n%s", err, out)
	}

	// The file is in the directory of the vfolder on the storage, with the data group.
	file := filepath.Join(dir, "hello.txt")
	var info os.FileInfo
	waitUntil(t, "the file on the storage", k8sWait, func() bool {
		info, err = os.Stat(file)
		return err == nil
	})
	if got, err := os.ReadFile(file); err != nil || string(got) != "hello\n" {
		t.Errorf("%s = %q (%v), want hello", file, got, err)
	}
	if gid := gidOf(info); gid != w.storage.gid {
		t.Errorf("%s: gid %d, want the data gid %d", file, gid, w.storage.gid)
	}

	w.send(http.MethodPost, "/sessions/"+id+"/terminate", `{}`, http.StatusAccepted)
	w.waitSession(id, "terminated")
	w.waitUntilNone(id)
	w.send(http.MethodPost, "/vfolders/"+vfolder+"/delete", "", http.StatusOK)
	w.send(http.MethodPost, "/vfolders/"+vfolder+"/purge", "", http.StatusAccepted)
	waitUntil(t, "the vfolder to be gone", k8sWait, gone(t, w.api+"/vfolders/"+vfolder))
	w.waitFolderGone(dir)
}
