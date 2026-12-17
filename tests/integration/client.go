//go:build integration

// Package integration holds the integration tests. They are built only with the
// `integration` tag. A test against a live Backend.AI server skips without
// INTEGRATION_ENDPOINT; a test that starts the manager and the worker itself on a test
// database skips without TEST_DATABASE_URL.
//
// Run: INTEGRATION_ENDPOINT=http://127.0.0.1:8091 TEST_DATABASE_URL=<postgres URL> go test -tags integration -count=1 -v ./tests/integration/...
//
// The Kubernetes session tests (kubernetes_session_test.go) run the manager and the worker in
// the test process on a local kind cluster (BEP-1099). They register the cluster as an execution
// environment through the API and run sessions on it:
//
//	BAI_K8S_CLUSTER=bai-it scripts/k8s-local.sh up
//	docker build -t bai-it/sleeper:1 <dir with a Dockerfile of the two lines below>
//	  FROM busybox:1.37
//	  CMD ["sh","-c","trap \"exit 0\" TERM; sleep 3600 & wait"]
//	kind load docker-image bai-it/sleeper:1 --name bai-it
//	eval "$(BAI_K8S_CLUSTER=bai-it scripts/k8s-local.sh env | sed 's/^/export /')"
//	BAI_K8S_IMAGE=bai-it/sleeper:1 \
//	BAI_K8S_KUBECONFIG=${XDG_CACHE_HOME:-$HOME/.cache}/bai-local-k8s/bai-it/kubeconfig \
//	TEST_DATABASE_URL=<postgres URL> \
//	go test -tags integration -count=1 -v -run Kubernetes ./tests/integration/
//	BAI_K8S_CLUSTER=bai-it scripts/k8s-local.sh down
//
// BAI_K8S_IMAGE is an image the cluster holds that keeps running without arguments (it defaults
// to registry.k8s.io/pause:3.10, which the cluster pulls); the multi-kernel test needs nslookup
// in it and BAI_K8S_KUBECONFIG with kubectl. The tests skip without BAI_K8S_API_SERVER,
// BAI_K8S_CA_CERT_BASE64 and BAI_K8S_TOKEN.
package integration

import (
	"os"
	"testing"
)

const envEndpoint = "INTEGRATION_ENDPOINT"

// Endpoint returns the address of the server under test and skips the test
// when INTEGRATION_ENDPOINT is not set.
func Endpoint(t *testing.T) string {
	t.Helper()
	endpoint := os.Getenv(envEndpoint)
	if endpoint == "" {
		t.Skipf("%s is not set", envEndpoint)
	}
	return endpoint
}
