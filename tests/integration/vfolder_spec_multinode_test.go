//go:build integration

package integration

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// Section 13.5 of vfolder-test-spec.ko.md: several users write and read the files of one vfolder
// from sessions on different nodes, and from the volume of the Storage Proxy. The Go Storage
// Proxy has no client file API yet (BAI-1014), so the side of the Storage Proxy is its volume.

// nodeAgent is a node of the cluster and the agent that stands for it.
type nodeAgent struct{ node, agent string }

// nodeAgents waits for the agents of the Kubernetes environment of the world and returns them
// in the order of the node names.
func (w *world) nodeAgents(want int) []nodeAgent {
	w.t.Helper()
	var out []nodeAgent
	waitUntil(w.t, fmt.Sprintf("%d agents of the nodes", want), k8sWait, func() bool {
		rows, err := w.pool.Query(w.t.Context(), `SELECT a.id::text, a.name FROM agents a
			JOIN execution_environments e ON e.id = a.execution_environment_id
			WHERE e.name = 'local' ORDER BY a.name`)
		if err != nil {
			w.t.Fatal(err)
		}
		defer rows.Close()
		out = out[:0]
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				w.t.Fatal(err)
			}
			out = append(out, nodeAgent{node: strings.TrimPrefix(name, "local_"), agent: id})
		}
		return len(out) >= want
	})
	return out
}

// provisionImage puts the image of the world in the project scope, so that its members read it.
// addImage writes the row without a node of the permission graph.
func (w *world) provisionImage() {
	w.t.Helper()
	img := entity.RuntimeID{Type: image.EntityType(), UUID: uuid.MustParse(w.image)}
	proj := entity.RuntimeID{Type: project.Type(), UUID: uuid.MustParse(w.project)}
	err := pgx.BeginFunc(w.t.Context(), w.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(w.t.Context(), tx, img, []entity.RuntimeID{proj})
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// pinnedSession is a running session of a user on a node and its Pod.
type pinnedSession struct {
	id, pod, node, who string
}

// actor is a user and its token.
type actor struct{ id, token string }

// startOn creates a session of the user on the agent that mounts the vfolder and waits until it
// runs. The node is the one the Pod runs on.
func (w *world) startOn(a actor, name string, na nodeAgent, vfolder string) pinnedSession {
	w.t.Helper()
	body := fmt.Sprintf(`{"mounts":[{"vfolder_id":%q,"mount_destination":%q,"mount_permission":"read_write"}],"agent_ids":[%q],"project_id":%q,"user_id":%q,"name":%q,"image_id":%q,"cluster_size":1,"resources":[{"slot_name":"cpu","quantity":"0.1"},{"slot_name":"mem","quantity":"67108864"}]}`,
		vfolder, mountPath, na.agent, w.project, a.id, name, w.image)
	id := idOf(w.t, w.expect(a.token, "POST /sessions", body, http.StatusCreated).body)
	w.track(id)
	w.waitSession(id, "running")
	pods, err := w.cluster.kube.CoreV1().Pods(k8sNamespace).List(w.t.Context(), metav1.ListOptions{LabelSelector: labelSession + "=" + id})
	if err != nil || len(pods.Items) != 1 {
		w.t.Fatalf("the Pods of %s = %d (%v), want 1", name, len(pods.Items), err)
	}
	return pinnedSession{id: id, pod: pods.Items[0].Name, node: pods.Items[0].Spec.NodeName, who: name}
}

// sh runs a shell command in the kernel of the session.
func (w *world) sh(s pinnedSession, cmd string) (string, error) {
	w.t.Helper()
	return w.exec(s.pod, "sh", "-c", cmd)
}

func TestSpecMultiNodeVFolderFiles(t *testing.T) {
	requireExec(t)
	w := newWorldWith(t, worldOptions{runtime: kubernetesRuntime, storage: true, rolePresets: true})
	agents := w.nodeAgents(2)
	w.provisionImage()
	t.Logf("nodes: %v", agents)

	// Users: U1 and U2 are members of the project of the world, U3 is not.
	u1, t1 := w.newUser("mn1", "user", w.project)
	u2, t2 := w.newUser("mn2", "user", w.project)
	u3, t3 := w.newUser("mn3", "user")
	for _, u := range []string{u1, u2, u3} {
		w.expect("admin", "POST /user-resource-groups/link", fmt.Sprintf(`{"user_id":%q,"resource_group_id":%q}`, u, w.group), http.StatusOK)
	}
	shared := idOf(t, w.expect(t1, "POST /vfolders", fmt.Sprintf(`{"name":"shared","project_id":%q,"storage_volume_id":%q,"default_mount_permission":"read_write"}`, w.project, w.volume), http.StatusCreated).body)
	w.waitState("/vfolders/"+shared, "ready")
	dir := w.folderPath(shared)

	// N1: U1 runs a session on each node.
	var sessions []pinnedSession
	for i, na := range agents {
		s := w.startOn(actor{u1, t1}, fmt.Sprintf("u1-%d", i), na, shared)
		if s.node != na.node {
			t.Errorf("N1 the session for %s runs on %s", na.node, s.node)
		}
		sessions = append(sessions, s)
	}
	nodes := map[string]bool{}
	for _, s := range sessions {
		nodes[s.node] = true
	}
	if len(nodes) < 2 {
		t.Fatalf("N1 the sessions of U1 run on %v, want at least 2 nodes", nodes)
	}
	// Each session writes its file; every other session reads it.
	for _, s := range sessions {
		if out, err := w.sh(s, fmt.Sprintf("echo %s@%s > %s/%s.txt", s.who, s.node, mountPath, s.who)); err != nil {
			t.Fatalf("N1 write on %s: %v %s", s.node, err, out)
		}
	}
	for _, reader := range sessions {
		for _, writer := range sessions {
			out, err := w.sh(reader, fmt.Sprintf("cat %s/%s.txt", mountPath, writer.who))
			if want := writer.who + "@" + writer.node; err != nil || strings.TrimSpace(out) != want {
				t.Errorf("N1 %s on %s reads the file of %s = %q (%v), want %q", reader.who, reader.node, writer.who, out, err, want)
			}
		}
	}
	// N2: a session changes the file another node wrote, and the first node reads the change.
	a, b := sessions[0], sessions[1]
	if out, err := w.sh(b, fmt.Sprintf("echo changed-on-%s >> %s/%s.txt", b.node, mountPath, a.who)); err != nil {
		t.Fatalf("N2 append on %s: %v %s", b.node, err, out)
	}
	if out, _ := w.sh(a, fmt.Sprintf("cat %s/%s.txt", mountPath, a.who)); !strings.Contains(out, "changed-on-"+b.node) {
		t.Errorf("N2 %s reads its file after %s changed it = %q", a.node, b.node, out)
	}

	// N3: the volume of the Storage Proxy has the files the sessions wrote, and a file written
	// there reaches every session.
	for _, s := range sessions {
		file := filepath.Join(dir, s.who+".txt")
		got, err := os.ReadFile(file)
		if err != nil || !strings.HasPrefix(string(got), s.who+"@"+s.node) {
			t.Errorf("N3 the storage reads %s = %q (%v)", file, got, err)
			continue
		}
		if info, err := os.Stat(file); err == nil {
			st := info.Sys().(*syscall.Stat_t)
			t.Logf("N3 %s: uid %d gid %d mode %v", file, st.Uid, st.Gid, info.Mode())
			if int(st.Gid) != w.storage.gid {
				t.Errorf("N3 %s: gid %d, want the data gid %d", file, st.Gid, w.storage.gid)
			}
		}
	}
	// The storage writes a group-writable file (0o664, as K8 sets it); the umask would drop the
	// group bit, so the mode is set after the write.
	shared3 := filepath.Join(dir, "from-storage.txt")
	if err := os.WriteFile(shared3, []byte("storage\n"), 0o664); err != nil {
		t.Fatalf("N3 write on the storage: %v", err)
	}
	if err := os.Chmod(shared3, 0o664); err != nil {
		t.Fatal(err)
	}
	// K8 leaves open whether another account writes a file a kernel made (0o644 by the umask).
	t.Logf("N3 the storage appends to the file of a kernel: %v", appendTo(filepath.Join(dir, sessions[0].who+".txt")))
	for _, s := range sessions {
		if out, err := w.sh(s, "cat "+mountPath+"/from-storage.txt"); err != nil || strings.TrimSpace(out) != "storage" {
			t.Errorf("N3 %s reads the file of the storage = %q (%v)", s.node, out, err)
		}
	}
	for _, s := range sessions {
		if out, err := w.sh(s, fmt.Sprintf("echo %s >> %s/from-storage.txt", s.node, mountPath)); err != nil {
			t.Errorf("N3 %s appends to the file of the storage: %v %s", s.node, err, out)
		}
	}
	got, _ := os.ReadFile(filepath.Join(dir, "from-storage.txt"))
	for _, s := range sessions {
		if !strings.Contains(string(got), s.node) {
			t.Errorf("N3 the storage reads %q, want the line of %s", got, s.node)
		}
	}

	// N4: another member, U2, on a node of its own reads the files of U1 and writes one U1 reads.
	other := agents[len(agents)-1]
	if len(agents) > 2 {
		other = agents[1]
	}
	s2 := w.startOn(actor{u2, t2}, "u2", other, shared)
	for _, writer := range sessions {
		if out, err := w.sh(s2, fmt.Sprintf("cat %s/%s.txt", mountPath, writer.who)); err != nil || !strings.HasPrefix(strings.TrimSpace(out), writer.who+"@"+writer.node) {
			t.Errorf("N4 U2 on %s reads the file of %s = %q (%v)", s2.node, writer.who, out, err)
		}
	}
	if out, err := w.sh(s2, "echo u2 > "+mountPath+"/u2.txt"); err != nil {
		t.Fatalf("N4 U2 writes: %v %s", err, out)
	}
	for _, s := range sessions {
		if out, err := w.sh(s, "cat "+mountPath+"/u2.txt"); err != nil || strings.TrimSpace(out) != "u2" {
			t.Errorf("N4 U1 on %s reads the file of U2 = %q (%v)", s.node, out, err)
		}
	}
	// N5: U3, who is not a member, does not mount the vfolder.
	r := w.do(t3, http.MethodPost, "/sessions", fmt.Sprintf(`{"mounts":[{"vfolder_id":%q,"mount_destination":%q,"mount_permission":"read_write"}],"project_id":%q,"user_id":%q,"name":"u3","image_id":%q,"cluster_size":1,"resources":[{"slot_name":"cpu","quantity":"0.1"},{"slot_name":"mem","quantity":"67108864"}]}`,
		shared, mountPath, w.project, u3, w.image))
	if r.status == http.StatusCreated {
		w.track(idOf(t, r.body))
		t.Errorf("N5 U3 mounts the vfolder of a project it is not in: %v", r.body)
	} else {
		t.Logf("N5 U3: %d %s", r.status, r.code())
	}
	// N6: after the sessions end, the files stay on the storage.
	for _, s := range append(slices.Clone(sessions), s2) {
		w.expect("admin", "POST /sessions/"+s.id+"/terminate", `{}`, http.StatusAccepted)
	}
	for _, s := range append(sessions, s2) {
		w.waitSession(s.id, "terminated")
		w.waitUntilNone(s.id)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	for _, want := range []string{"u2.txt", "from-storage.txt"} {
		if !slices.Contains(names, want) {
			t.Errorf("N6 the folder after the sessions = %v, want %s", names, want)
		}
	}
}

// appendTo opens the file to append, as another account than the one that made it.
func appendTo(path string) (err error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = f.WriteString("storage\n")
	return err
}
