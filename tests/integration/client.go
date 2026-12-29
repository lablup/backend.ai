//go:build integration

// Package integration holds the integration tests. They are built only with the
// `integration` tag. A test against a live Backend.AI server skips without
// INTEGRATION_ENDPOINT; a test that starts the manager and the worker itself on a test
// database skips without TEST_DATABASE_URL.
//
// Run: INTEGRATION_ENDPOINT=http://127.0.0.1:8091 INTEGRATION_TOKEN=<token> TEST_DATABASE_URL=<postgres URL> go test -tags integration -count=1 -timeout 4h -v ./tests/integration/...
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
//	go test -tags integration -count=1 -timeout 4h -v -run Kubernetes ./tests/integration/
//	BAI_K8S_CLUSTER=bai-it scripts/k8s-local.sh down
//
// The vfolder tests (vfolder_test.go) also run a Storage Proxy (BEP-1100) on the volume directory
// of the cluster. `proxy-up` starts it after `up` (or without the cluster: the first two tests
// need the Storage Proxy only), and `env` prints its settings, BAI_STORAGE_*, with the cluster's:
//
//	BAI_K8S_CLUSTER=bai-it scripts/k8s-local.sh proxy-up
//	eval "$(BAI_K8S_CLUSTER=bai-it scripts/k8s-local.sh proxy-env | sed 's/^/export /')"
//	TEST_DATABASE_URL=<postgres URL> go test -tags integration -count=1 -timeout 4h -v -run VFolder ./tests/integration/
//	BAI_K8S_CLUSTER=bai-it scripts/k8s-local.sh proxy-down   # `down` stops it too
//
// The test of the authentication of a Gateway (gateway_auth_test.go) needs the cluster of
// `up`, BAI_K8S_KUBECONFIG, go, docker, kind and kubectl, and no database.
//
// The test of a session that writes to a vfolder needs the cluster, its image and the Storage
// Proxy together; it checks that a file a kernel writes is in the directory of the vfolder on the
// host with the data gid, so the host directory must show the group of the kernel's files (a
// Linux host does; a shared directory of a VM may not).
//
// BAI_K8S_IMAGE is the kernel image of the sessions. The image:
//
//   - is one the cluster holds or can pull (`kind load docker-image`); the default is
//     registry.k8s.io/pause:3.10;
//   - is built for the architecture of the node, which the tests read from the node;
//   - keeps running with no arguments and exits on SIGTERM, since no kernel entrypoint
//     (BEP-1090) runs and a process that ignores SIGTERM makes the termination wait out the grace
//     period;
//   - has nslookup for the multi-kernel test, which also needs BAI_K8S_KUBECONFIG and kubectl and
//     skips with the default image.
//
// The tests skip without BAI_K8S_API_SERVER, BAI_K8S_CA_CERT_BASE64 and BAI_K8S_TOKEN.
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
