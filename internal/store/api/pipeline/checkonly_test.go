package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
)

// A read under CheckOnly runs on no pool and makes no gate decision: the error of its body comes
// back, and the first statement fails with ErrCheckOnly.
func TestCheckOnlyRead(t *testing.T) {
	rejected := errcode.NewSystem("test", "check-only", errcode.InvalidInput)
	read := func(body bodyFn[string]) error {
		ctx := pipeline.CheckOnly(ctxOf(rbac.User))
		_, err := pipeline.Read(ctx, pipeline.Env{}, testReader[string]{req: globalReq(), body: body})
		return err
	}
	t.Run("a rejected input", func(t *testing.T) {
		err := read(func(context.Context, pgx.Tx) (string, error) { return "", rejected })
		if !errors.Is(err, rejected) {
			t.Errorf("err = %v, want the error of the body", err)
		}
	})
	t.Run("a statement", func(t *testing.T) {
		err := read(func(ctx context.Context, tx pgx.Tx) (string, error) {
			_, err := tx.Exec(ctx, "SELECT 1")
			return "", err
		})
		if !errors.Is(err, pipeline.ErrCheckOnly()) {
			t.Errorf("err = %v, want ErrCheckOnly", err)
		}
	})
}
