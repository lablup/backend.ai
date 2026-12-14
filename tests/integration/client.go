//go:build integration

// Package integration holds the integration tests. They are built only with the
// `integration` tag. A test against a live Backend.AI server skips without
// INTEGRATION_ENDPOINT; a test that starts the manager and the worker itself on a test
// database skips without TEST_DATABASE_URL.
//
// Run: INTEGRATION_ENDPOINT=http://127.0.0.1:8091 TEST_DATABASE_URL=<postgres URL> go test -tags integration -count=1 -v ./tests/integration/...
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
