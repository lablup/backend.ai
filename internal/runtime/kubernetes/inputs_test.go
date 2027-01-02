package kubernetes_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func withEntrypoint(o *kubernetes.Options) { o.EntrypointImage = "cr.example/entrypoint:1" }

// entrypointConfig reads the plain variables of the container as the kernel entrypoint does.
func entrypointConfig(t *testing.T, c corev1.Container) kernelentrypoint.Config {
	t.Helper()
	cfg, err := kernelentrypoint.Parse(func(name string) (string, bool) {
		for _, v := range c.Env {
			if v.Name == name {
				return strings.ReplaceAll(v.Value, "$$", "$"), true
			}
		}
		return "", false
	})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return cfg
}

func TestThePodHoldsTheInputsOfTheEntrypoint(t *testing.T) {
	e := newEnv(t, withEntrypoint)
	req := newKernel(e.dir.add("node-a"), withLocal(newID[entity.UserKind](), session.MountUserDirectory), func(r *session.KernelRequest) {
		cmd := "python main.py"
		r.SessionType, r.StartupCommand, r.RuntimePath = session.KindInteractive, &cmd, "/usr/bin/python"
		r.Apps = []session.App{{Name: "jupyter", Protocol: session.AppHTTP, Port: 8080}}
		r.Environ = map[string]string{
			"FOO": "bar", "BAR": "baz",
			kernelentrypoint.EnvUID: "0", kernelentrypoint.EnvAdditionalGIDs: "0", kernelentrypoint.EnvStopTimeout: "600",
		}
	})
	pod := createdPod(t, e, req)
	c := pod.Spec.Containers[0]
	cfg := entrypointConfig(t, c)
	if cfg.SessionType != kernelentrypoint.SessionInteractive || cfg.RuntimePath != "/usr/bin/python" ||
		!slices.Equal(cfg.UserEnvironNames, []string{"BAR", "FOO"}) || cfg.ReadinessPort != 2000 || cfg.BootstrapDir != "/etc/backend.ai/bootstrap" {
		t.Errorf("config = %+v", cfg)
	}
	if len(cfg.Apps) != 1 || cfg.Apps[0].Name != "jupyter" || cfg.Apps[0].Protocol != "http" || !slices.Equal(cfg.Apps[0].Ports, []int{8080}) {
		t.Errorf("apps = %+v", cfg.Apps)
	}
	if len(cfg.Mounts) != 2 || cfg.Mounts[0] != (kernelentrypoint.Mount{Path: "/home/work/.local", Kind: kernelentrypoint.MountUserDirectory}) {
		t.Errorf("mounts = %+v", cfg.Mounts)
	}
	for _, v := range c.Env {
		switch v.Name {
		case kernelentrypoint.EnvUID, kernelentrypoint.EnvAdditionalGIDs, kernelentrypoint.EnvStopTimeout:
			t.Errorf("the user variable %s is in the Pod", v.Name)
		}
	}
	if m := c.VolumeMounts[len(c.VolumeMounts)-1]; m.Name != "entrypoint" || !m.ReadOnly {
		t.Errorf("entrypoint mount = %+v, want read-only", m)
	}
	grace := pod.Spec.TerminationGracePeriodSeconds
	if grace == nil || time.Duration(*grace)*time.Second <= cfg.StopTimeout {
		t.Errorf("grace period = %v, want longer than %v", grace, cfg.StopTimeout)
	}
}

// Kubernetes replaces $(NAME) in the value of a variable, so a value holds no single $.
func TestTheInputsOfTheEntrypointAreNotExpanded(t *testing.T) {
	e := newEnv(t, withEntrypoint)
	command, dest := "echo $$ $(FOO)", "/home/work/$(FOO)"
	req := newKernel(e.dir.add("node-a"), withLocal(newID[entity.UserKind](), session.MountVFolder), func(r *session.KernelRequest) {
		r.SessionType, r.StartupCommand = session.KindInteractive, &command
		r.Environ = map[string]string{"FOO": `"`}
		r.Mounts[0].Destination = dest
	})
	c := createdPod(t, e, req).Spec.Containers[0]
	for _, v := range c.Env {
		if strings.Contains(strings.ReplaceAll(v.Value, "$$", ""), "$") {
			t.Errorf("%s = %q, want every $ doubled", v.Name, v.Value)
		}
	}
	if cfg := entrypointConfig(t, c); len(cfg.Mounts) == 0 || cfg.Mounts[0].Path != dest {
		t.Errorf("mounts = %+v", cfg.Mounts)
	}
}

// A rescan of the image changes its runtime path while the Pod of the kernel starts.
func TestAPodIsKeptWhenTheRuntimePathChanges(t *testing.T) {
	e := newEnv(t, withEntrypoint)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.RuntimePath = "/opt/$python" })
	createdPod(t, e, req)
	for _, path := range []string{"/usr/bin/python", ""} {
		req.RuntimePath = path
		if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
			t.Errorf("CreateKernel with the runtime path %q = %+v, %v, want accepted", path, reply, err)
		}
	}
	req.Image += "-other"
	if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
		t.Errorf("CreateKernel with another image = %+v, %v, want a spec conflict", reply, err)
	}
	if n := len(podObjects(t, e)); n != 1 {
		t.Errorf("%d pods, want one", n)
	}
}

func TestAKernelWithNoUserEnvironHasTheEmptyListOfNames(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) { r.Environ = nil })
	c := createdPod(t, e, req).Spec.Containers[0]
	if names := entrypointConfig(t, c).UserEnvironNames; len(names) != 0 {
		t.Errorf("names = %v", names)
	}
	if len(c.Command) != 0 {
		t.Errorf("command = %v, want the one of the image without an entrypoint", c.Command)
	}
}

// The runtime writes the kinds of the contract, which the store reads as the kinds of the domain.
func TestTheMountKindsOfTheContractAreThoseOfTheDomain(t *testing.T) {
	if string(kernelentrypoint.MountVFolder) != string(session.MountVFolder) ||
		string(kernelentrypoint.MountUserDirectory) != string(session.MountUserDirectory) {
		t.Error("the mount kinds differ")
	}
}

// The hashes an earlier version, without the inputs of the entrypoint, gave the Pod and the Job of
// this request.
const (
	earlierPodHash = "1adf16c496b47d406684dfed8064ca577936536a2c0f1cb7119d6783917fe9cf"
	earlierJobHash = "26d11f1b130cd462f98e336b8f2c4ed9795336c847ec3020cc7c84e93ea4192c"
)

func earlierRequest(e *env, command string, kind session.Kind) session.KernelRequest {
	id := func(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-7000-8000-%012d", n)) }
	return newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.Kernel = entity.NewFieldID[entity.KernelKind](id(1))
		r.Name, r.SessionID = r.Kernel.String(), entity.NewID[entity.SessionKind](id(2))
		// The hashes were taken of a request with no cluster index.
		r.ClusterIdx = 0
		owner, volume, uid := entity.NewID[entity.UserKind](id(3)), entity.NewID[entity.StorageVolumeKind](id(4)), int32(1001)
		r.OwnerID, r.UID, r.SessionType = &owner, &uid, kind
		r.Environ = map[string]string{"FOO": "bar", kernelentrypoint.EnvUID: "0"}
		r.Mounts = []session.KernelMount{{VFolderID: entity.NewID[entity.VFolderKind](id(5)), VolumeID: &volume, VolumePath: "vf/one", Destination: "/home/work/a"}}
		if command != "" {
			r.StartupCommand = &command
		}
	})
}

func TestAnObjectOfAnEarlierVersionIsKept(t *testing.T) {
	for name, tc := range map[string]struct {
		command string
		kind    session.Kind
		job     bool
	}{
		"a pod":                            {kind: session.KindInteractive},
		"the job of a batch kernel":        {command: "python main.py", kind: session.KindBatch, job: true},
		"the job of an interactive kernel": {command: "python main.py", kind: session.KindInteractive, job: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withEntrypoint)
			req := earlierRequest(e, tc.command, tc.kind)
			if reply, err := e.rt.Kernels().PrepareKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Fatalf("PrepareKernel = %+v, %v", reply, err)
			}
			meta := func(hash string) metav1.ObjectMeta {
				return metav1.ObjectMeta{Name: req.Name, Namespace: testNamespace, Annotations: map[string]string{kubernetes.AnnotationHash: hash}}
			}
			var err error
			if tc.job {
				_, err = e.client.BatchV1().Jobs(testNamespace).Create(t.Context(), &batchv1.Job{ObjectMeta: meta(earlierJobHash)}, metav1.CreateOptions{})
			} else {
				_, err = e.client.CoreV1().Pods(testNamespace).Create(t.Context(), &corev1.Pod{ObjectMeta: meta(earlierPodHash)}, metav1.CreateOptions{})
			}
			if err != nil {
				t.Fatal(err)
			}
			objects := func() int {
				jobs, err := e.client.BatchV1().Jobs(testNamespace).List(t.Context(), metav1.ListOptions{})
				if err != nil {
					t.Fatal(err)
				}
				return len(jobs.Items) + len(podObjects(t, e))
			}

			if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
				t.Errorf("CreateKernel = %+v, %v, want accepted", reply, err)
			}
			image := req
			image.Image += "-other"
			path := withKinds(req)
			path.Mounts[0].VolumePath = "vf/other"
			for what, other := range map[string]session.KernelRequest{"another image": image, "another path": path} {
				reply, err := e.rt.Kernels().CreateKernel(t.Context(), other)
				if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
					t.Errorf("CreateKernel with %s = %+v, %v, want a spec conflict", what, reply, err)
				}
			}
			if n := objects(); n != 1 {
				t.Errorf("%d objects, want the earlier one alone", n)
			}
		})
	}
}
