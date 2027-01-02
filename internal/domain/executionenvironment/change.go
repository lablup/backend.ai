package executionenvironment

import "github.com/lablup/backend.ai/internal/domain/entity"

// Change is a hint that the objects of one target of an execution environment changed in the
// environment. It may be lost or repeated: the periodic check of the target is the guarantee.
type Change struct {
	Environment entity.ExecutionEnvironmentID
	// Target is the kind and the id of what changed, such as a kernel or a network.
	Target entity.RuntimeID
}
