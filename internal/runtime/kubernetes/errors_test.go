package kubernetes_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func TestKubeAPIErrorsAreRejectedOrRetried(t *testing.T) {
	tests := map[string]struct {
		code     int
		reason   metav1.StatusReason
		message  string
		rejected bool
		wantCode string
	}{
		"not found":    {404, metav1.StatusReasonNotFound, "namespace not found", true, kubernetes.CodeNotFound},
		"too large":    {413, metav1.StatusReasonRequestEntityTooLarge, "secret too large", true, kubernetes.CodeTooLarge},
		"invalid":      {422, metav1.StatusReasonInvalid, "spec invalid", true, kubernetes.CodeInvalid},
		"bad request":  {400, metav1.StatusReasonBadRequest, "bad", true, kubernetes.CodeInvalid},
		"forbidden":    {403, metav1.StatusReasonForbidden, "denied", true, kubernetes.CodeForbidden},
		"429":          {429, metav1.StatusReasonTooManyRequests, "slow down", false, ""},
		"500":          {500, metav1.StatusReasonInternalError, "boom", false, ""},
		"503":          {503, metav1.StatusReasonServiceUnavailable, "down", false, ""},
		"timeout":      {504, metav1.StatusReasonTimeout, "slow", false, ""},
		"conflict":     {409, metav1.StatusReasonConflict, "resource version", false, ""},
		"quota":        {403, metav1.StatusReasonForbidden, "pods is forbidden: exceeded quota: q, requested: cpu=2", false, ""},
		"unauthorized": {401, metav1.StatusReasonUnauthorized, "expired", false, ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRemoteEnv(t, statusHandler(tc.code, tc.reason, tc.message))
			req := newKernel(e.dir.add("node-a"))
			for call, f := range map[string]func() (session.Reply, error){
				"prepare": func() (session.Reply, error) { return e.rt.Kernels().PrepareKernel(t.Context(), req) },
				"create":  func() (session.Reply, error) { return e.rt.Kernels().CreateKernel(t.Context(), req) },
			} {
				reply, err := f()
				switch {
				case tc.rejected && (err != nil || !reply.Rejected || reply.Code != tc.wantCode):
					t.Errorf("%s = %+v, %v, want Rejected %s", call, reply, err, tc.wantCode)
				case !tc.rejected && (err == nil || reply.Rejected):
					t.Errorf("%s = %+v, %v, want an error to retry", call, reply, err)
				}
			}
		})
	}
}

// closedAddr is the address of a server that is not listening any more.
func closedAddr() string {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	return srv.URL
}

func TestAConnectionFailureIsRetried(t *testing.T) {
	e := newRemoteEnvAt(t, closedAddr())
	reply, err := e.rt.Kernels().CreateKernel(t.Context(), newKernel(e.dir.add("node-a")))
	if err == nil || reply.Rejected {
		t.Fatalf("CreateKernel on a closed server = %+v, %v, want an error to retry", reply, err)
	}
	if err := e.rt.Kernels().TerminateKernel(t.Context(), "k"); err == nil {
		t.Fatal("TerminateKernel on a closed server succeeded")
	}
}

func TestAnObjectWithAnotherSpecIsRejected(t *testing.T) {
	e := newEnv(t, nil)
	req := newKernel(e.dir.add("node-a"))
	prepareAndCreate(t, e, req)
	other := req
	other.Image = "cr.example/other:1"
	reply, err := e.rt.Kernels().CreateKernel(t.Context(), other)
	if err != nil || !reply.Rejected || reply.Code != kubernetes.CodeSpecConflict {
		t.Fatalf("CreateKernel with another spec = %+v, %v, want Rejected %s", reply, err, kubernetes.CodeSpecConflict)
	}
}

func TestDeleteOfAnAbsentObjectIsSuccessAndAServerErrorIsRetried(t *testing.T) {
	notFound := statusHandler(404, metav1.StatusReasonNotFound, "not found")
	gone := newRemoteEnv(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/pods") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"kind":"PodList","apiVersion":"v1","items":[]}`))
			return
		}
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/podgroups") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"kind":"PodGroupList","apiVersion":"scheduling.k8s.io/v1beta1","items":[]}`))
			return
		}
		notFound(w, r)
	})
	if err := gone.rt.Kernels().TerminateKernel(t.Context(), "k"); err != nil {
		t.Errorf("TerminateKernel with every object absent = %v, want success", err)
	}
	if err := gone.rt.Networks().PurgeNetwork(t.Context(), "n"); err != nil {
		t.Errorf("PurgeNetwork with the Service absent = %v, want success", err)
	}
	broken := newRemoteEnv(t, statusHandler(500, metav1.StatusReasonInternalError, "boom"))
	if err := broken.rt.Kernels().TerminateKernel(t.Context(), "k"); err == nil {
		t.Error("TerminateKernel on a 500 succeeded, want an error to retry")
	}
	if err := broken.rt.Networks().PurgeNetwork(t.Context(), "n"); err == nil {
		t.Error("PurgeNetwork on a 500 succeeded, want an error to retry")
	}
}
