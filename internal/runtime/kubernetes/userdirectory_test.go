package kubernetes_test

import (
	"slices"
	"testing"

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

// withKinds returns the request with the mounts of the kinds, in their order.
func withKinds(req session.KernelRequest, kinds ...session.MountKind) session.KernelRequest {
	req.Mounts = slices.Clone(req.Mounts)
	for i, k := range kinds {
		req.Mounts[i].Kind = k
	}
	return req
}

// A Pod or Job whose mounts differ from the request in the kind alone is kept by a repeated
// CreateKernel, in either direction: an earlier version mounted the root, and the `.local` vfolder
// can be renamed after the object is made. Another difference stays a conflict.
func TestAnObjectThatDiffersInTheMountKindAloneIsNotAConflict(t *testing.T) {
	const root, user = session.MountVFolder, session.MountUserDirectory
	health := func(r *session.KernelRequest) { r.HealthCheck = &session.HealthCheck{Port: 8000, Path: "/health"} }
	pod := func(*session.KernelRequest) {}
	for name, tc := range map[string]struct {
		kind, added kernelOpt
		made, again []session.MountKind
	}{
		"pod made with the root":          {kind: pod, made: []session.MountKind{root, root}, again: []session.MountKind{user, user}},
		"job made with the root":          {kind: batch, made: []session.MountKind{root, root}, again: []session.MountKind{user, user}},
		"root and a new health check":     {kind: pod, added: health, made: []session.MountKind{root, root}, again: []session.MountKind{user, user}},
		"pod of a renamed vfolder":        {kind: pod, made: []session.MountKind{user, user}, again: []session.MountKind{root, root}},
		"job of a renamed vfolder":        {kind: batch, made: []session.MountKind{user, user}, again: []session.MountKind{root, root}},
		"renamed and a new health check":  {kind: pod, added: health, made: []session.MountKind{user, user}, again: []session.MountKind{root, root}},
		"each mount in its own direction": {kind: pod, made: []session.MountKind{user, root}, again: []session.MountKind{root, user}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			base := newKernel(e.dir.add("node-a"), tc.kind, withLocal(newID[entity.UserKind](), root))
			prepareAndCreate(t, e, withKinds(base, tc.made...))
			again := withKinds(base, tc.again...)
			if tc.added != nil {
				tc.added(&again)
			}
			prepareAndCreate(t, e, again)

			other := newID[entity.UserKind]()
			path := withKinds(again)
			path.Mounts[0].VolumePath = "vf/other"
			image := again
			image.Image += "-other"
			changed := map[string]session.KernelRequest{"another image": image, "another path": path}
			if tc.made[0] == user {
				owner := withKinds(again, user, user)
				owner.OwnerID = &other
				changed["another owner"] = owner
			}
			for what, req := range changed {
				reply, err := e.rt.Kernels().CreateKernel(t.Context(), req)
				if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
					t.Errorf("CreateKernel with %s = %+v, %v, want a spec conflict", what, reply, err)
				}
			}
		})
	}
}
