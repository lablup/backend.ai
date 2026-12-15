// Package projectapitest holds the fake operations the tests that build a resolver without the
// project use. Only test files import it.
package projectapitest

import "github.com/lablup/backend.ai/internal/api/projectapi"

// Unused is the projectapi.Ops of a test that does not call the project: any call panics.
type Unused struct {
	projectapi.Ops
}
