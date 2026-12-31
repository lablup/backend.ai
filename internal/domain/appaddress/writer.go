package appaddress

import "context"

// Writer writes planned addresses to the clusters; `worker/appwrite` implements it.
type Writer interface {
	// NewBatch returns the writes of one pass, which share what they learn of the clusters.
	NewBatch() Batch
}

// Batch writes the addresses of one pass.
type Batch interface {
	// Write writes what the plan says and returns the result to record. A cluster that does not
	// answer is a Write with Unreached, not an error.
	Write(ctx context.Context, plan Plan) Write
}
