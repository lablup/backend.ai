package kubernetes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	utilexec "k8s.io/client-go/util/exec"
	"k8s.io/streaming/pkg/httpstream"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
	"github.com/lablup/backend.ai/internal/domain/session"
)

const (
	appStage = "app"
	appStart = "start"
	appStop  = "stop"
	// A shell and the container runtime exit with these for a command that cannot be run.
	exitNotExecutable = 126
	exitNotFound      = 127
	// minHiddenValue is the shortest value of a request that a reason of the kernel may not hold:
	// a shorter one is part of ordinary text.
	minHiddenValue = 4
)

// podExec is the connection of the exec subresource of the Pods.
type podExec struct {
	config *rest.Config
	client rest.Interface
}

// appCall is one `app` command for a kernel.
type appCall struct {
	target    session.AppTarget
	operation string
	// input is the standard input of the command, nil for none.
	input []byte
	// hidden are the values of the request, which no answer passes on.
	hidden []string
}

// StartApp runs `app start` of the kernel entrypoint in the Pod of the kernel. The arguments and
// the environment variables go on the standard input of the command.
func (k *Kernels) StartApp(ctx context.Context, req session.AppStartRequest) (session.AppReply, error) {
	body := kernelentrypoint.StartAppRequest{Environ: req.Environ}
	var hidden []string
	for _, a := range req.Arguments {
		body.Arguments = append(body.Arguments, kernelentrypoint.AppArgument(a))
		hidden = append(hidden, a.Values...)
	}
	for _, v := range req.Environ {
		hidden = append(hidden, v)
	}
	input, err := json.Marshal(body)
	if err != nil {
		return session.AppReply{}, errors.New("encode the request to start an app")
	}
	return k.rt.runApp(ctx, appCall{target: req.AppTarget, operation: appStart, input: input, hidden: hidden})
}

// StopApp runs `app stop` of the kernel entrypoint in the Pod of the kernel.
func (k *Kernels) StopApp(ctx context.Context, t session.AppTarget) (session.AppReply, error) {
	return k.rt.runApp(ctx, appCall{target: t, operation: appStop})
}

// runApp runs the command within the limit and the time of an exec. Its requests to the cluster
// take no slot of the writes, so an app that does not answer does not keep a kernel from being
// created.
func (r *Runtime) runApp(ctx context.Context, call appCall) (session.AppReply, error) {
	if r.exec == nil {
		return session.AppReply{}, errors.New("kubernetes runtime: no connection for exec")
	}
	release, err := r.execLimit.acquire(ctx)
	if err != nil {
		return session.AppReply{}, err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, r.opts.ExecTimeout)
	defer cancel()
	pod, err := r.appPod(ctx, call.target)
	if err != nil {
		return r.appRefusal(err, call.hidden)
	}
	return r.execApp(ctx, pod, call)
}

// appPod returns the running Pod of the kernel that was started with the kernel entrypoint. It
// takes only a Pod with the labels of the kernel and of its session.
func (r *Runtime) appPod(ctx context.Context, t session.AppTarget) (*corev1.Pod, error) {
	kernel := t.Kernel.String()
	selector := strings.Join([]string{
		managedSelector, LabelKind + "=" + KindPod,
		LabelKernel + "=" + kernel, LabelSession + "=" + t.SessionID.String(),
	}, ",")
	pods, err := r.client.CoreV1().Pods(r.opts.Namespace).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return nil, classify(err)
	}
	var waiting bool
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.DeletionTimestamp != nil || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		state := kernelContainerState(pod)
		if state.Terminated != nil {
			continue
		}
		if state.Running == nil {
			waiting = true
			continue
		}
		if !r.hasEntrypoint(pod) {
			return nil, rejected(session.AppCodeNoEntrypoint, "the kernel was not started with the kernel entrypoint")
		}
		return pod, nil
	}
	if waiting {
		return nil, fmt.Errorf("the kernel %s is not running yet", kernel)
	}
	return nil, rejected(session.AppCodeKernelEnded, "the kernel has ended")
}

func kernelContainerState(pod *corev1.Pod) corev1.ContainerState {
	for _, s := range pod.Status.ContainerStatuses {
		if s.Name == containerName {
			return s.State
		}
	}
	return corev1.ContainerState{}
}

func (r *Runtime) entrypointPath() string { return r.opts.EntrypointDir + "/" + entrypointFile }

func (r *Runtime) hasEntrypoint(pod *corev1.Pod) bool {
	return slices.ContainsFunc(pod.Spec.Containers, func(c corev1.Container) bool {
		return c.Name == containerName && len(c.Command) > 0 && c.Command[0] == r.entrypointPath()
	})
}

// execApp runs the command in the Pod and reads its answer. The user of the kernel can make any
// answer, so each output is read up to Options.ExecOutputLimit, and no error holds its content.
func (r *Runtime) execApp(ctx context.Context, pod *corev1.Pod, call appCall) (session.AppReply, error) {
	target := r.exec.client.Get().Resource("pods").Namespace(pod.Namespace).Name(pod.Name).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: containerName,
			Command:   []string{r.entrypointPath(), appStage, call.operation, call.target.AppName},
			Stdin:     call.input != nil, Stdout: true, Stderr: true,
		}, scheme.ParameterCodec).URL()
	// An API server takes exec over a WebSocket with GET.
	executor, err := remotecommand.NewWebSocketExecutor(r.exec.config, http.MethodGet, target.String())
	if err != nil {
		return session.AppReply{}, fmt.Errorf("make the exec of the kernel %s: %w", call.target.Kernel, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stdout := &cappedBuffer{limit: r.opts.ExecOutputLimit, stop: cancel}
	stderr := &cappedBuffer{limit: r.opts.ExecOutputLimit, stop: cancel}
	var stdin io.Reader
	if call.input != nil {
		stdin = bytes.NewReader(call.input)
	}
	err = executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: stdout, Stderr: stderr})
	out, outOver := stdout.content()
	if _, errOver := stderr.content(); outOver || errOver {
		return badAnswer("the answer of the kernel is too large"), nil
	}
	code := 0
	if err != nil {
		exit, ok := err.(utilexec.CodeExitError)
		if !ok {
			return r.execFailure(call, err)
		}
		code = exit.Code
	}
	// The command always prints its Result. An API server that loses the connection to the node
	// still answers success, with no output or a part of it.
	if code == kernelentrypoint.ExitOK && cutShort(out) {
		return session.AppReply{}, fmt.Errorf("exec in the kernel %s: the output ended before the result", call.target.Kernel)
	}
	return r.readAnswer(out, code, call.hidden), nil
}

// execFailure is the answer of an exec that ran no command to its end. A request the API server
// refused with a Status is taken as the one of a list is; any other failure is tried again.
func (r *Runtime) execFailure(call appCall, err error) (session.AppReply, error) {
	if up, ok := err.(*httpstream.UpgradeFailureError); ok {
		if status, ok := up.Cause.(*apierrors.StatusError); ok {
			return r.appRefusal(classify(status), call.hidden)
		}
	}
	return session.AppReply{}, fmt.Errorf("exec in the kernel %s: %w", call.target.Kernel, err)
}

// appRefusal splits err into the rejection of an app command and the error to retry.
func (r *Runtime) appRefusal(err error, hidden []string) (session.AppReply, error) {
	reply, err := kernelReply(err)
	return session.AppReply{Rejected: reply.Rejected, Code: reply.Code, Reason: r.cleanReason(reply.Message, hidden)}, err
}

// cutShort reports whether out is empty or the start of a JSON value that does not end.
func cutShort(out []byte) bool {
	var value json.RawMessage
	err := json.NewDecoder(bytes.NewReader(out)).Decode(&value)
	return err == io.EOF || err == io.ErrUnexpectedEOF
}

// readAnswer reads the Result the command printed. It and the exit code have to agree.
func (r *Runtime) readAnswer(out []byte, code int, hidden []string) session.AppReply {
	var answer struct {
		Success *bool  `json:"success"`
		Reason  string `json:"reason"`
	}
	err := json.Unmarshal(out, &answer)
	if err != nil || answer.Success == nil || *answer.Success != (code == kernelentrypoint.ExitOK) {
		if code == exitNotExecutable || code == exitNotFound {
			return session.AppReply{Rejected: true, Code: session.AppCodeNoEntrypoint, Reason: "the kernel entrypoint cannot be run"}
		}
		return badAnswer("the answer of the kernel is not a result")
	}
	if *answer.Success {
		return session.AppReply{}
	}
	return session.AppReply{Failed: true, Reason: r.cleanReason(answer.Reason, hidden)}
}

func badAnswer(reason string) session.AppReply {
	return session.AppReply{Rejected: true, Code: session.AppCodeBadAnswer, Reason: reason}
}

// cleanReason removes the control and format characters of a reason and cuts it to
// Options.AppReasonLimit bytes. A reason that holds a value of the request, as it came or without
// those characters, is left out.
func (r *Runtime) cleanReason(reason string, hidden []string) string {
	cleaned := printable(reason)
	for _, v := range hidden {
		if holds(reason, v) || holds(cleaned, printable(v)) {
			return "the reason of the kernel is left out: it holds a value of the request"
		}
	}
	if len(cleaned) > r.opts.AppReasonLimit {
		cleaned = strings.ToValidUTF8(cleaned[:r.opts.AppReasonLimit], "")
	}
	return cleaned
}

func holds(text, value string) bool {
	return len(value) >= minHiddenValue && strings.Contains(text, value)
}

// printable is text on one line without its control and format characters.
func printable(text string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\n' || c == '\t':
			return ' '
		case unicode.IsControl(c) || unicode.Is(unicode.Cf, c):
			return -1
		}
		return c
	}, text)
}

// cappedBuffer keeps the first limit bytes written and calls stop on more. The streams of an
// exec that was stopped may still write, so it is locked.
type cappedBuffer struct {
	limit int
	stop  context.CancelFunc

	mu   sync.Mutex
	data []byte
	over bool
}

// Write never fails: a failed write would leave the stream unread.
func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) > b.limit-len(b.data) {
		b.over = true
		b.stop()
		return len(p), nil
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

// content returns what was kept and whether more was written.
func (b *cappedBuffer) content() ([]byte, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.data), b.over
}
