package secretreencryptstore

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/secretreencrypt"
)

// ChunkSize is the number of rows of a chunk, for the tests.
const ChunkSize = chunkSize

// Targets returns the columns of the pass, in order.
func (s *Store) Targets() []secretreencrypt.Column {
	var out []secretreencrypt.Column
	for _, t := range s.e.targets {
		out = append(out, t.name())
	}
	return out
}

// ReplaceFirst runs the conditional write of the first target on one row, on the pool of the
// runner, and reports whether the row still held prev.
func (r *Runner) ReplaceFirst(ctx context.Context, id uuid.UUID, prev, next string) (bool, error) {
	return r.e.targets[0].replace(ctx, r.pool, swap{id: id, prev: prev, next: next})
}

// Classify is classify for the tests: the provider and the key id.
func Classify(stored string) ([2]string, error) {
	k, err := classify(stored)
	return [2]string{k.provider, k.keyID}, err
}
