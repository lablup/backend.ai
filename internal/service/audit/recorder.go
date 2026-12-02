package audit

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Result is how an operation ended.
type Result int

// The results.
const (
	Succeeded Result = iota
	Refused
	Failed
)

// Entry is one operation to record.
type Entry struct {
	// Operation names the operation. Operation.ActionName is the action_name of the record.
	Operation rbac.Operation
	// Targets are the entities the operation named.
	Targets []entity.RuntimeID
	Result  Result
	// Err is the error of a refused or failed operation.
	Err error
}

// Recorder records an operation, whether it succeeded, was refused or failed. A service
// method calls it; the implementation writes the audit rows.
type Recorder interface {
	Record(ctx context.Context, e Entry) error
}
