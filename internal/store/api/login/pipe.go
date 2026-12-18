package loginstore

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// publicRead is embedded in the reads of the login: each is a pipeline.PublicReader, a READ on the
// primary, so a revoke, a block and a password change are seen by the next request.
type publicRead struct{}

func (publicRead) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType: entity.AuthProviderKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "read_login", CodeOperation: errcode.Read,
	}
}

func (publicRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// read runs r as a pipeline.ReadPublic.
func read[T any](ctx context.Context, s *Store, what string, r pipeline.PublicReader[T]) (T, error) {
	v, err := pipeline.ReadPublic(ctx, s.env, r)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("login store: %s: %w", what, err)
	}
	return v, nil
}

// writeLogin runs w as a pipeline.WriteAsLogin: the entries of its record and the write position of
// its user are the pipeline's.
func writeLogin[T any](ctx context.Context, s *Store, what string, w pipeline.LoginWriter[T]) (T, error) {
	v, err := pipeline.WriteAsLogin(ctx, s.env, w)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("login store: %s: %w", what, err)
	}
	return v, nil
}

// write runs w as a pipeline.WriteAsWorker: the proof of the request is in the body, a verified
// credential, a challenge or the session cookie.
func write[T any](ctx context.Context, s *Store, what string, w pipeline.WorkerWriter[T]) (T, error) {
	v, err := pipeline.WriteAsWorker(ctx, s.env, w)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("login store: %s: %w", what, err)
	}
	return v, nil
}
