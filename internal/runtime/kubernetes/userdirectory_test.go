package kubernetes_test

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

// withLocal mounts one vfolder of path vf/local as the kind, at two destinations, for the owner.
func withLocal(owner entity.UserID, kind session.MountKind) kernelOpt {
	return func(r *session.KernelRequest) {
		volume, vfolder := newID[entity.StorageVolumeKind](), newID[entity.VFolderKind]()
		r.OwnerID, r.Mounts = &owner, nil
		for _, dest := range []string{"/home/work/.local", "/home/work/again"} {
			r.Mounts = append(r.Mounts, session.KernelMount{
				VFolderID: vfolder, VolumeID: &volume, VolumePath: "vf/local", Destination: dest, Kind: kind,
			})
		}
	}
}

func subPaths(t *testing.T, e *env, req session.KernelRequest) []string {
	t.Helper()
	var out []string
	for _, m := range createdPod(t, e, req).Spec.Containers[0].VolumeMounts {
		if m.SubPath != "" {
			out = append(out, m.SubPath)
		}
	}
	return out
}

// Every mount of the kind user directory takes the directory of the owner of its session, so two
// users of one vfolder get two directories.
func TestAUserDirectoryMountTakesTheDirectoryOfTheOwner(t *testing.T) {
	e := newEnv(t, nil)
	agent := e.dir.add("node-a")
	for _, owner := range []entity.UserID{newID[entity.UserKind](), newID[entity.UserKind]()} {
		want := "vf/local.users/" + owner.UUID().String()
		got := subPaths(t, e, newKernel(agent, withLocal(owner, session.MountUserDirectory)))
		if len(got) != 2 || got[0] != want || got[1] != want {
			t.Errorf("subPaths = %v, want %s twice", got, want)
		}
	}
	got := subPaths(t, e, newKernel(agent, withLocal(newID[entity.UserKind](), session.MountVFolder)))
	if len(got) != 2 || got[0] != "vf/local" || got[1] != "vf/local" {
		t.Errorf("subPaths of the vfolder kind = %v, want the root twice", got)
	}
}

// A Pod or Job an earlier version made with the root of the vfolder is kept by a repeated
// CreateKernel that mounts the user directory.
func TestAnObjectMadeWithTheRootOfAUserDirectoryMountIsNotAConflict(t *testing.T) {
	health := func(r *session.KernelRequest) { r.HealthCheck = &session.HealthCheck{Port: 8000, Path: "/health"} }
	for name, tc := range map[string]struct{ kind, added kernelOpt }{
		"pod":                  {kind: func(*session.KernelRequest) {}},
		"job":                  {kind: batch},
		"pod with a new check": {kind: func(*session.KernelRequest) {}, added: health},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			old := newKernel(e.dir.add("node-a"), tc.kind, withLocal(newID[entity.UserKind](), session.MountVFolder))
			prepareAndCreate(t, e, old)
			again := old
			again.Mounts = nil
			for _, m := range old.Mounts {
				m.Kind = session.MountUserDirectory
				again.Mounts = append(again.Mounts, m)
			}
			if tc.added != nil {
				tc.added(&again)
			}
			prepareAndCreate(t, e, again)
			if name == "pod" {
				pod, err := e.client.CoreV1().Pods(testNamespace).Get(t.Context(), old.Kernel.String(), metav1.GetOptions{})
				if err != nil || pod.Spec.Containers[0].VolumeMounts[0].SubPath != "vf/local" {
					t.Errorf("pod = %v, want the one made with the root", err)
				}
			}
			again.Image += "-other"
			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), again); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
				t.Errorf("CreateKernel with another image = %+v, %v, want a spec conflict", reply, err)
			}
		})
	}
}
