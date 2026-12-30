package kubernetes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func replicaKernel(e *env, command []string) session.KernelRequest {
	return newKernel(e.dir.add("node-a"), func(r *session.KernelRequest) {
		r.SessionType, r.RunsImageCommand, r.ImageCommand = session.KindInference, true, command
	})
}

func TestTheCommandOfTheImageIsTheArgumentsOfTheEntrypoint(t *testing.T) {
	e := newEnv(t, withEntrypoint)
	req := replicaKernel(e, []string{"/entry", "serve", "$(HOME) $$"})
	c := createdPod(t, e, req).Spec.Containers[0]
	// Kubernetes replaces $(NAME) in an argument, and $$ by $.
	if want := []string{"--", "/entry", "serve", "$$(HOME) $$$$"}; !slices.Equal(c.Args, want) {
		t.Errorf("args = %q, want %q", c.Args, want)
	}
	if reply, err := e.rt.Kernels().CreateKernel(t.Context(), req); err != nil || reply.Rejected {
		t.Errorf("the repeated CreateKernel = %+v, %v, want accepted", reply, err)
	}
}

func TestASessionThatChoosesTheCommandOfItsImageGetsItAsArguments(t *testing.T) {
	startup := "python serve.py"
	for name, tc := range map[string]struct {
		change func(*session.KernelRequest)
		args   []string
	}{
		"chosen":            {change: func(*session.KernelRequest) {}, args: []string{"--", "/entry", "serve"}},
		"not chosen":        {change: func(r *session.KernelRequest) { r.RunsImageCommand, r.ImageCommand = false, nil }},
		"a startup command": {change: func(r *session.KernelRequest) { r.StartupCommand = &startup }},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withEntrypoint)
			req := replicaKernel(e, []string{"/entry", "serve"})
			req.SessionType = session.KindInteractive
			tc.change(&req)
			if args := createdPod(t, e, req).Spec.Containers[0].Args; !slices.Equal(args, tc.args) {
				t.Errorf("args = %q, want %q", args, tc.args)
			}
		})
	}
}

func TestAKernelThatRunsNoCommandOfTheImageHasNoArguments(t *testing.T) {
	startup := "python serve.py"
	for name, tc := range map[string]struct {
		options func(*kubernetes.Options)
		change  func(*session.KernelRequest)
	}{
		"not chosen":             {options: withEntrypoint, change: func(r *session.KernelRequest) { r.RunsImageCommand = false }},
		"a startup command":      {options: withEntrypoint, change: func(r *session.KernelRequest) { r.StartupCommand = &startup }},
		"no entrypoint":          {change: func(*session.KernelRequest) {}},
		"no entrypoint, unsaved": {change: func(r *session.KernelRequest) { r.ImageCommand = nil }},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, tc.options)
			req := replicaKernel(e, []string{"serve"})
			tc.change(&req)
			if args := createdPod(t, e, req).Spec.Containers[0].Args; len(args) != 0 {
				t.Errorf("args = %q, want none", args)
			}
		})
	}
}

func TestAReplicaWithNoCommandToRunIsRejected(t *testing.T) {
	for name, tc := range map[string]struct {
		command []string
		message string
	}{
		"not saved":          {message: "scan the image again"},
		"an image with none": {command: []string{}, message: "has no ENTRYPOINT"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, withEntrypoint)
			reply, err := e.rt.Kernels().PrepareKernel(t.Context(), replicaKernel(e, tc.command))
			if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeNoImageCommand || !strings.Contains(reply.Message, tc.message) {
				t.Errorf("PrepareKernel = %+v, %v, want rejected with %q", reply, err, tc.message)
			}
			if n := len(podObjects(t, e)); n != 0 {
				t.Errorf("%d pods, want none", n)
			}
		})
	}
}
