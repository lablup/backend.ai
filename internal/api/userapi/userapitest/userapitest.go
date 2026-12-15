// Package userapitest holds the fake operations the tests that build a resolver without the
// user use. Only test files import it.
package userapitest

import "github.com/lablup/backend.ai/internal/api/userapi"

// Unused is the userapi.Ops of a test that does not call the user: any call panics.
type Unused struct {
	userapi.Ops
}
