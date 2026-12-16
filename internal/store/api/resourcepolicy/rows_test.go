package resourcepolicystore

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// TestPolicyRowsIsAFiller fails to compile when policyRows is not a standard.Filler, which
// GlobalSearch needs to read the slot limits of a page.
func TestPolicyRowsIsAFiller(t *testing.T) {
	var _ standard.Filler[resourcepolicy.ResourcePolicy] = policyRows{}
}
