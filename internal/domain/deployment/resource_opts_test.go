package deployment_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The resource options of a revision take the key shmem with a positive size and no other key.
func TestRevisionInputChecksResourceOpts(t *testing.T) {
	for opts, invalid := range map[string]bool{
		`{"shmem": "64m"}`:          false,
		`{"shmem": "1073741824"}`:   false,
		`{"shmem": "1.5GiB"}`:       false,
		`{}`:                        false,
		`{"swap": "1g"}`:            true,
		`{"shmem": "much"}`:         true,
		`{"shmem": "0"}`:            true,
		`{"shmem": "0.5"}`:          true,
		`{"shmem": "1.3k"}`:         true,
		`{"shmem": "99999999999p"}`: true,
		`{"shmem": 64}`:             true,
		`["shmem"]`:                 true,
		`{"shmem": "1g", "x": "1"}`: true,
	} {
		in := deployment.RevisionInput{ResourceOpts: json.RawMessage(opts)}
		err := in.Validate(errcode.Create)
		if (err != nil) != invalid {
			t.Errorf("resource options %s: Validate = %v, want invalid %v", opts, err, invalid)
		}
	}
}
