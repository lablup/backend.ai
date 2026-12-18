//go:build integration

package integration

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Section 13.1 and K6 of vfolder-test-spec.ko.md on the Go Storage Proxy and the cluster of the
// environment. They skip without them.

func TestSpecStorageProxyFolders(t *testing.T) {
	w := newWorldWith(t, worldOptions{storage: true})
	id := w.createVFolder("s1")
	w.waitState("/vfolders/"+id, "ready")
	dir := w.folderPath(id)
	// S1: a directory of mode 0775 with setgid under the quota scope of the vfolder.
	w.requireFolder(dir)
	var scope string
	if err := w.pool.QueryRow(t.Context(), `SELECT quota_scope_id FROM vfolders WHERE id = $1`, id).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if _, name, _ := strings.Cut(scope, ":"); !strings.Contains(dir, name) {
		t.Errorf("S1 %s is not under the quota scope %s", dir, scope)
	}
	// S3: one storage operation for the create, by its operation id.
	if n := w.count(`SELECT count(*) FROM runtime_objects WHERE external_kind = 'storage_operation' AND external_id = $1`, "create_folder:"+id); n > 1 {
		t.Errorf("S3 storage operations of the create = %d, want at most 1", n)
	}
	// S10: the owner is the account of the Storage Proxy, the group the data gid.
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid != w.storage.uid {
		t.Errorf("S10 %s: uid %d, want the Storage Proxy uid %d", dir, st.Uid, w.storage.uid)
	}

	// S6: a folder that is already gone is deleted too.
	missing := w.createVFolder("s6")
	w.waitState("/vfolders/"+missing, "ready")
	goneDir := w.folderPath(missing)
	if err := os.RemoveAll(goneDir); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			t.Skipf("S6 the test cannot remove %s: %v", goneDir, err)
		}
		t.Fatal(err)
	}
	w.send(http.MethodPost, "/vfolders/"+missing+"/delete", "", http.StatusOK)
	w.send(http.MethodPost, "/vfolders/"+missing+"/purge", "", http.StatusAccepted)
	waitUntil(t, "S6 the vfolder of a missing folder to be gone", k8sWait, gone(t, w.api+"/vfolders/"+missing))
}

func TestSpecKubernetesReadOnlyMount(t *testing.T) {
	requireExec(t)
	w := newWorldWith(t, worldOptions{runtime: kubernetesRuntime, storage: true})
	vfolder := w.createVFolder("k6")
	w.waitState("/vfolders/"+vfolder, "ready")
	body := strings.Replace(withMount(w.sessionBody("k6", w.image, 1), vfolder), `"mount_permission":"read_write"`, `"mount_permission":"read_only"`, 1)
	id := idOf(t, w.send(http.MethodPost, "/sessions", body, http.StatusCreated))
	w.track(id)
	w.waitSession(id, "running")
	pods, err := w.cluster.kube.CoreV1().Pods(k8sNamespace).List(t.Context(), metav1.ListOptions{LabelSelector: labelSession + "=" + id})
	if err != nil || len(pods.Items) != 1 {
		t.Fatalf("the Pods of the session = %d (%v), want 1", len(pods.Items), err)
	}
	// K6
	out, err := w.exec(pods.Items[0].Name, "sh", "-c", "touch "+mountPath+"/f")
	if err == nil || !strings.Contains(out, "Read-only file system") {
		t.Errorf("K6 touch on a read_only mount = %v, %q, want Read-only file system", err, out)
	}
	// The Pod has the data gid, so the kernel reaches the folder of the group (BEP-1098).
	pod := pods.Items[0]
	if sc := pod.Spec.SecurityContext; sc == nil || !slices.Contains(sc.SupplementalGroups, int64(w.storage.gid)) {
		t.Errorf("the Pod supplemental groups = %+v, want the data gid %d", pod.Spec.SecurityContext, w.storage.gid)
	}
	w.send(http.MethodPost, "/sessions/"+id+"/terminate", `{}`, http.StatusAccepted)
	w.waitSession(id, "terminated")
	w.waitUntilNone(id)
}
