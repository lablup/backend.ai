package kubernetes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

const (
	entrypointPath = "/opt/backend.ai/entrypoint/entrypoint"
	secretArgument = "argument-secret-1"
	secretEnviron  = "environ-secret-2"
	leftOut        = "the reason of the kernel is left out: it holds a value of the request"
)

// The channels of the exec protocol v5.
const (
	chanStdin  = 0
	chanStdout = 1
	chanStderr = 2
	chanStatus = 3
	chanClose  = 255
)

// execAnswer is how the fake API server answers an exec.
type execAnswer struct {
	stdout string
	stderr string
	code   int
	// reject answers the request with this HTTP status and no upgrade; drop closes the
	// connection after the upgrade; hang answers nothing until the client leaves, or until
	// apiServer.release is closed.
	reject int
	drop   bool
	hang   bool
}

// refuse answers the request with the HTTP status and its Status, as an API server does.
func refuse(t *testing.T, w http.ResponseWriter, code int) {
	reason := map[int]metav1.StatusReason{
		http.StatusBadRequest: metav1.StatusReasonBadRequest, http.StatusForbidden: metav1.StatusReasonForbidden,
		http.StatusInternalServerError: metav1.StatusReasonInternalError,
	}[code]
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(metav1.Status{
		TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"},
		Status:   metav1.StatusFailure, Reason: reason, Code: int32(code), Message: "the request is refused",
	}); err != nil {
		t.Error(err)
	}
}

// execRequest is one exec the server got.
type execRequest struct {
	method  string
	auth    string
	pod     string
	command []string
	stdin   []byte
}

// apiServer is a fake API server that lists Pods and takes execs.
type apiServer struct {
	t       *testing.T
	entered chan struct{}
	release chan struct{}
	// refuseList is the HTTP status the list of Pods is refused with, zero to answer it.
	refuseList int

	mu     sync.Mutex
	pods   []corev1.Pod
	answer execAnswer
	calls  []execRequest
}

func (s *apiServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const prefix = "/api/v1/namespaces/" + testNamespace + "/pods"
	switch {
	case r.URL.Path == prefix:
		s.list(w, r)
	case strings.HasPrefix(r.URL.Path, prefix+"/") && strings.HasSuffix(r.URL.Path, "/exec"):
		s.exec(w, r, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, prefix+"/"), "/exec"))
	default:
		s.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

// list answers the Pods whose labels match every `key=value` of the selector.
func (s *apiServer) list(w http.ResponseWriter, r *http.Request) {
	if s.refuseList != 0 {
		refuse(s.t, w, s.refuseList)
		return
	}
	out := corev1.PodList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"}}
	for _, pod := range s.snapshot() {
		match := true
		for _, term := range strings.Split(r.URL.Query().Get("labelSelector"), ",") {
			k, v, _ := strings.Cut(term, "=")
			match = match && pod.Labels[k] == v
		}
		if match {
			out.Items = append(out.Items, pod)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		s.t.Error(err)
	}
}

func (s *apiServer) snapshot() []corev1.Pod {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.pods)
}

func (s *apiServer) set(answer execAnswer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = answer
}

func (s *apiServer) current() execAnswer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.answer
}

func (s *apiServer) record(call execRequest) execAnswer {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
	return s.answer
}

func (s *apiServer) requests() []execRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func (s *apiServer) exec(w http.ResponseWriter, r *http.Request, pod string) {
	call := execRequest{method: r.Method, auth: r.Header.Get("Authorization"), pod: pod, command: r.URL.Query()["command"]}
	answer := s.current()
	if answer.reject != 0 {
		s.record(call)
		refuse(s.t, w, answer.reject)
		return
	}
	upgrader := websocket.Upgrader{Subprotocols: []string{"v5.channel.k8s.io"}}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.t.Error(err)
		return
	}
	defer func() { _ = conn.Close() }()
	for r.URL.Query().Get("stdin") == "true" {
		_, data, err := conn.ReadMessage()
		if err != nil || len(data) == 0 || data[0] == chanClose {
			break
		}
		if data[0] == chanStdin {
			call.stdin = append(call.stdin, data[1:]...)
		}
	}
	s.record(call)
	if s.entered != nil {
		s.entered <- struct{}{}
	}
	if answer.drop {
		// The deferred Close sends no close message.
		return
	}
	if answer.hang && s.release != nil {
		<-s.release
	}
	if !answer.hang || s.release != nil {
		s.reply(conn, answer)
	}
	// Until the client closes, as an API server does.
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

// reply writes the outputs and the status. The client may have left, so a write may fail.
func (s *apiServer) reply(conn *websocket.Conn, answer execAnswer) {
	status := metav1.Status{Status: metav1.StatusSuccess}
	if answer.code != 0 {
		status = metav1.Status{Status: metav1.StatusFailure, Reason: "NonZeroExitCode", Details: &metav1.StatusDetails{
			Causes: []metav1.StatusCause{{Type: "ExitCode", Message: strconv.Itoa(answer.code)}},
		}}
	}
	body, err := json.Marshal(status)
	if err != nil {
		s.t.Error(err)
		return
	}
	for _, m := range [][]byte{
		append([]byte{chanStdout}, answer.stdout...),
		append([]byte{chanStderr}, answer.stderr...),
		append([]byte{chanStatus}, body...),
	} {
		if len(m) > 1 && conn.WriteMessage(websocket.BinaryMessage, m) != nil {
			return
		}
	}
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
}

// entrypointPod is the running Pod of the kernel of the target, started with the entrypoint.
func entrypointPod(t session.AppTarget) corev1.Pod {
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: t.Kernel.String(), Namespace: testNamespace, Labels: map[string]string{
			kubernetes.LabelManaged: "true", kubernetes.LabelKind: kubernetes.KindPod,
			kubernetes.LabelKernel: t.Kernel.String(), kubernetes.LabelSession: t.SessionID.String(),
		}},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "kernel", Command: []string{entrypointPath}}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{
			{Name: "kernel", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
		}},
	}
}

type execEnv struct {
	address string
	rt      *kubernetes.Runtime
	server  *apiServer
	target  session.AppTarget
}

func newExecEnv(t *testing.T, mod func(*kubernetes.Options)) execEnv {
	t.Helper()
	target := session.AppTarget{Kernel: entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7())), SessionID: entity.SessionID(newID[entity.SessionKind]()), AppName: "jupyter"}
	server := &apiServer{t: t, pods: []corev1.Pod{entrypointPod(target)}, entered: make(chan struct{}, 2)}
	srv := httptest.NewServer(server)
	t.Cleanup(srv.Close)
	o := kubernetes.Options{Address: srv.URL, Token: fixedToken("cluster-token"), Namespace: testNamespace}
	if mod != nil {
		mod(&o)
	}
	rt, err := kubernetes.New(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return execEnv{address: srv.URL, rt: rt, server: server, target: target}
}

type fixedToken string

func (f fixedToken) Token(context.Context) (string, error) { return string(f), nil }

func (e execEnv) start(ctx context.Context) (session.AppReply, error) {
	return e.rt.Kernels().StartApp(ctx, session.AppStartRequest{
		AppTarget: e.target,
		Arguments: []session.AppArgument{{Name: "--token", Values: []string{secretArgument}}},
		Environ:   map[string]string{"API_KEY": secretEnviron},
	})
}

func TestStartAndStopOfAnAppRunTheEntrypointInThePod(t *testing.T) {
	e := newExecEnv(t, nil)
	e.server.set(execAnswer{stdout: `{"success":true}` + "\n"})
	reply, err := e.start(t.Context())
	if err != nil || reply != (session.AppReply{}) {
		t.Fatalf("start = %+v, %v, want success", reply, err)
	}
	reply, err = e.rt.Kernels().StopApp(t.Context(), e.target)
	if err != nil || reply != (session.AppReply{}) {
		t.Fatalf("stop = %+v, %v, want success", reply, err)
	}
	calls := e.server.requests()
	if len(calls) != 2 {
		t.Fatalf("%d execs, want 2", len(calls))
	}
	for i, op := range []string{"start", "stop"} {
		c := calls[i]
		want := []string{entrypointPath, "app", op, "jupyter"}
		if c.method != http.MethodGet || c.pod != e.target.Kernel.String() || !slices.Equal(c.command, want) || c.auth != "Bearer cluster-token" {
			t.Fatalf("%s: method %s, pod %s, command %q, want GET with the token and %q", op, c.method, c.pod, c.command, want)
		}
	}
	var input struct {
		Arguments []session.AppArgument `json:"arguments"`
		Environ   map[string]string     `json:"environ"`
	}
	if err := json.Unmarshal(calls[0].stdin, &input); err != nil {
		t.Fatal("the standard input of the start is not JSON")
	}
	if len(input.Arguments) != 1 || input.Arguments[0].Name != "--token" || !slices.Equal(input.Arguments[0].Values, []string{secretArgument}) ||
		input.Environ["API_KEY"] != secretEnviron {
		t.Fatal("the standard input of the start does not hold the request")
	}
	if len(calls[1].stdin) != 0 {
		t.Fatal("a stop has a standard input")
	}
}

func TestTheAnswerOfTheKernelIsReadAndChecked(t *testing.T) {
	long := strings.Repeat("x", 200)
	bad := session.AppReply{Rejected: true, Code: session.AppCodeBadAnswer}
	noEntrypoint := session.AppReply{Rejected: true, Code: session.AppCodeNoEntrypoint}
	for name, c := range map[string]struct {
		answer execAnswer
		want   session.AppReply
		reason string
	}{
		"a failure of the app": {
			answer: execAnswer{stdout: `{"success":false,"reason":"the port of the app did not open in time"}`, code: 1},
			want:   session.AppReply{Failed: true}, reason: "the port of the app did not open in time",
		},
		"control characters are removed": {
			answer: execAnswer{stdout: `{"success":false,"reason":"a\u001b[31mb\nc\u202ed"}`, code: 1},
			want:   session.AppReply{Failed: true}, reason: "a[31mb cd",
		},
		"a value split by control characters": {
			answer: execAnswer{stdout: `{"success":false,"reason":"argument-sec\u0000ret-1"}`, code: 1},
			want:   session.AppReply{Failed: true}, reason: leftOut,
		},
		"a value split by format characters": {
			answer: execAnswer{stdout: `{"success":false,"reason":"environ-sec\u202eret-2"}`, code: 1},
			want:   session.AppReply{Failed: true}, reason: leftOut,
		},
		"a value split by line breaks and tabs": {
			answer: execAnswer{stdout: `{"success":false,"reason":"argument-\nsec ret\t-1"}`, code: 1},
			want:   session.AppReply{Failed: true}, reason: leftOut,
		},
		"a long reason is cut": {
			answer: execAnswer{stdout: `{"success":false,"reason":"` + long + `"}`, code: 1},
			want:   session.AppReply{Failed: true}, reason: long[:64],
		},
		"stdout over the limit":   {answer: execAnswer{stdout: `{"success":true}` + strings.Repeat(" ", 2000)}, want: bad},
		"stderr over the limit":   {answer: execAnswer{stdout: `{"success":true}`, stderr: strings.Repeat("e", 2000)}, want: bad},
		"not JSON":                {answer: execAnswer{stdout: "done"}, want: bad},
		"two values":              {answer: execAnswer{stdout: `{"success":true}{"success":true}`}, want: bad},
		"no success":              {answer: execAnswer{stdout: `{}`, code: 1}, want: bad},
		"nothing":                 {answer: execAnswer{code: 1}, want: bad},
		"success with a failure":  {answer: execAnswer{stdout: `{"success":true}`, code: 1}, want: bad},
		"failure with exit zero":  {answer: execAnswer{stdout: `{"success":false}`}, want: bad},
		"no entrypoint to run":    {answer: execAnswer{code: 127}, want: noEntrypoint},
		"entrypoint cannot run":   {answer: execAnswer{code: 126}, want: noEntrypoint},
		"another field is let in": {answer: execAnswer{stdout: `{"success":true,"apps":[]}`}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newExecEnv(t, func(o *kubernetes.Options) { o.ExecOutputLimit, o.AppReasonLimit = 1024, 64 })
			e.server.set(c.answer)
			reply, err := e.start(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if reply.Rejected != c.want.Rejected || reply.Code != c.want.Code || reply.Failed != c.want.Failed {
				t.Fatalf("reply = %+v, want %+v", reply, c.want)
			}
			if c.reason != "" && reply.Reason != c.reason {
				t.Fatalf("reason = %q, want %q", reply.Reason, c.reason)
			}
		})
	}
}

func TestARefusalOfTheExecIsTakenAsTheOneOfTheList(t *testing.T) {
	for code, want := range map[int]string{
		http.StatusForbidden: kubernetes.CodeForbidden, http.StatusBadRequest: kubernetes.CodeInvalid,
	} {
		for _, at := range []string{"list", "exec"} {
			t.Run(at+" "+strconv.Itoa(code), func(t *testing.T) {
				e := newExecEnv(t, nil)
				if at == "list" {
					e.server.refuseList = code
				} else {
					e.server.set(execAnswer{reject: code})
				}
				reply, err := e.start(t.Context())
				if err != nil || !reply.Rejected || reply.Code != want {
					t.Fatalf("start = %+v, %v, want a rejection %s", reply, err, want)
				}
			})
		}
	}
}

func TestAConnectionThatFailsIsAnErrorToTryAgain(t *testing.T) {
	for name, answer := range map[string]execAnswer{
		"the upgrade is refused":    {reject: http.StatusInternalServerError},
		"the connection is dropped": {drop: true},
		// An API server that lost the node answers success.
		"success with no output":      {},
		"success with a cut output":   {stdout: `{"success":tr`},
		"success with a cut reason":   {stdout: `{"success":false,"reason":"the po`},
		"success with only a newline": {stdout: "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newExecEnv(t, nil)
			e.server.set(answer)
			reply, err := e.start(t.Context())
			if err == nil || reply != (session.AppReply{}) {
				t.Fatalf("start = %+v, %v, want an error", reply, err)
			}
		})
	}
	t.Run("no API server", func(t *testing.T) {
		e := newExecEnv(t, func(o *kubernetes.Options) { o.Address = "http://127.0.0.1:1" })
		if reply, err := e.start(t.Context()); err == nil || reply != (session.AppReply{}) {
			t.Fatalf("start = %+v, %v, want an error", reply, err)
		}
	})
}

// cancelOnEntry is a context that ends once the server got the exec.
func (e execEnv) cancelOnEntry(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	go func() {
		defer cancel()
		select {
		case <-e.server.entered:
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

func TestAnExecThatDoesNotAnswerEndsWithItsContext(t *testing.T) {
	e := newExecEnv(t, nil)
	e.server.set(execAnswer{hang: true})
	ctx, cancel := e.cancelOnEntry(t.Context())
	defer cancel()
	reply, err := e.start(ctx)
	if err == nil || reply != (session.AppReply{}) {
		t.Fatalf("start = %+v, %v, want an error", reply, err)
	}
	if len(e.server.requests()) != 1 {
		t.Fatal("the exec did not reach the server")
	}
}

// deadlines records the deadline of each request a client sends.
type deadlines struct {
	next http.RoundTripper
	got  chan time.Time
}

func (d deadlines) RoundTrip(r *http.Request) (*http.Response, error) {
	at, _ := r.Context().Deadline()
	d.got <- at
	return d.next.RoundTrip(r)
}

func TestAnExecHasTheTimeLimitOfTheOptions(t *testing.T) {
	const limit = time.Hour
	e := newExecEnv(t, func(o *kubernetes.Options) { o.ExecTimeout = limit })
	e.server.set(execAnswer{stdout: `{"success":true}`})
	got := make(chan time.Time, 1)
	cfg := &rest.Config{Host: e.address}
	cfg.Wrap(func(next http.RoundTripper) http.RoundTripper { return deadlines{next: next, got: got} })
	if err := kubernetes.SetExec(e.rt, cfg); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	if _, err := e.start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if at := <-got; at.Before(before.Add(limit)) || at.After(time.Now().Add(limit)) {
		t.Fatalf("the deadline of the exec is %v, want %v from the start", at, limit)
	}
}

func TestTheTimeLimitCutsAnExecThatDoesNotAnswer(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for real time")
	}
	e := newExecEnv(t, func(o *kubernetes.Options) { o.ExecTimeout = 200 * time.Millisecond })
	e.server.set(execAnswer{hang: true})
	reply, err := e.start(t.Context())
	if err == nil || reply != (session.AppReply{}) {
		t.Fatalf("start = %+v, %v, want an error", reply, err)
	}
}

func TestOnlyTheRunningPodOfTheKernelTakesAnExec(t *testing.T) {
	ended := session.AppReply{Rejected: true, Code: session.AppCodeKernelEnded}
	for name, c := range map[string]struct {
		change func(*corev1.Pod)
		want   session.AppReply
		retry  bool
	}{
		"no Pod":          {change: nil, want: ended},
		"a succeeded Pod": {change: func(p *corev1.Pod) { p.Status.Phase = corev1.PodSucceeded }, want: ended},
		"a failed Pod":    {change: func(p *corev1.Pod) { p.Status.Phase = corev1.PodFailed }, want: ended},
		"a Pod being deleted": {change: func(p *corev1.Pod) {
			now := metav1.Now()
			p.DeletionTimestamp = &now
		}, want: ended},
		"a terminated container": {change: func(p *corev1.Pod) {
			p.Status.ContainerStatuses[0].State = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{}}
		}, want: ended},
		"a Pod of another session": {change: func(p *corev1.Pod) { p.Labels[kubernetes.LabelSession] = "other" }, want: ended},
		"a Pod of another maker":   {change: func(p *corev1.Pod) { p.Labels = nil }, want: ended},
		"a container without the entrypoint": {
			change: func(p *corev1.Pod) { p.Spec.Containers[0].Command = []string{"/bin/sh"} },
			want:   session.AppReply{Rejected: true, Code: session.AppCodeNoEntrypoint},
		},
		"a Pod that is starting": {change: func(p *corev1.Pod) {
			p.Status.Phase = corev1.PodPending
			p.Status.ContainerStatuses = nil
		}, retry: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newExecEnv(t, nil)
			if c.change == nil {
				e.server.pods = nil
			} else {
				c.change(&e.server.pods[0])
			}
			reply, err := e.start(t.Context())
			if (err != nil) != c.retry {
				t.Fatalf("err = %v, want an error to retry: %v", err, c.retry)
			}
			if reply.Rejected != c.want.Rejected || reply.Code != c.want.Code {
				t.Fatalf("reply = %+v, want %+v", reply, c.want)
			}
			if len(e.server.requests()) != 0 {
				t.Fatal("an exec was made")
			}
		})
	}
}

func TestFullExecsDoNotKeepAKernelFromBeingCreated(t *testing.T) {
	f := newEnv(t, func(o *kubernetes.Options) { o.ExecConcurrency, o.ConcurrencyLimit = 1, 1 })
	req := newKernel(f.dir.add("node-1"))
	target := session.AppTarget{Kernel: entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7())), SessionID: req.SessionID, AppName: "jupyter"}
	pod := entrypointPod(target)
	if _, err := f.client.CoreV1().Pods(testNamespace).Create(t.Context(), &pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	server := &apiServer{t: t, entered: make(chan struct{}, 1), release: make(chan struct{})}
	server.set(execAnswer{hang: true, stdout: `{"success":true}`})
	srv := httptest.NewServer(server)
	t.Cleanup(srv.Close)
	if err := kubernetes.SetExec(f.rt, &rest.Config{Host: srv.URL}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := f.rt.Kernels().StopApp(t.Context(), target)
		done <- err
	}()
	<-server.entered
	// The only slot of exec is taken: another app call waits for it.
	// A deadline in the past: the context has ended already.
	ended, stop := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer stop()
	if _, err := f.rt.Kernels().StopApp(ended, target); err == nil {
		t.Fatal("a second exec ran while the only slot was taken")
	}
	for _, call := range []func(context.Context, session.KernelRequest) (session.Reply, error){
		f.rt.Kernels().PrepareKernel, f.rt.Kernels().CreateKernel,
	} {
		reply, err := call(t.Context(), req)
		if err != nil || reply.Rejected {
			t.Fatalf("a kernel request while the execs are full = %+v, %v", reply, err)
		}
	}
	close(server.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// syncBuffer is a buffer the loggers may write from more than one goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestNoLogErrorOrReplyHoldsAValueOfTheRequest(t *testing.T) {
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	before := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(before) })
	// client-go logs with the logger of the context.
	ctx := klog.NewContext(t.Context(), logr.FromSlogHandler(logger.Handler()))
	echo := secretArgument + " " + secretEnviron
	for name, answer := range map[string]execAnswer{
		"a failure that echoes": {stdout: `{"success":false,"reason":"` + echo + `"}`, code: 1},
		"a bad answer":          {stdout: echo, stderr: echo},
		"a large answer":        {stdout: strings.Repeat(echo, 100), stderr: strings.Repeat(echo, 100)},
		"a refused upgrade":     {reject: http.StatusInternalServerError},
		"a dropped connection":  {drop: true},
		"no answer":             {hang: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newExecEnv(t, func(o *kubernetes.Options) { o.ExecOutputLimit = 1024 })
			e.server.set(answer)
			call := ctx
			if answer.hang {
				canceled, cancel := e.cancelOnEntry(ctx)
				defer cancel()
				call = canceled
			}
			reply, err := e.start(call)
			text := reply.Reason + logs.text()
			if err != nil {
				text += err.Error()
			}
			if strings.Contains(text, secretArgument) || strings.Contains(text, secretEnviron) {
				t.Fatal("a value of the request is in a log, an error or a reply")
			}
		})
	}
}
