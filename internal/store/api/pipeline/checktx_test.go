package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
)

// A read under checktx runs on no pool and makes no gate decision: the error of its body comes
// back, and the first statement fails with checktx.Err. A write fails before its transaction.
func TestCheckTx(t *testing.T) {
	rejected := errcode.NewSystem("test", "check-only", errcode.InvalidInput)
	run := func(body bodyFn[string]) error {
		ctx, _ := checktx.With(ctxOf(rbac.User))
		_, err := pipeline.Read(ctx, pipeline.Env{}, testReader[string]{req: globalReq(), body: body})
		return err
	}
	t.Run("a rejected input", func(t *testing.T) {
		err := run(func(context.Context, pgx.Tx) (string, error) { return "", rejected })
		if !errors.Is(err, rejected) {
			t.Errorf("err = %v, want the error of the body", err)
		}
	})
	t.Run("a statement", func(t *testing.T) {
		err := run(func(ctx context.Context, tx pgx.Tx) (string, error) {
			_, err := tx.Exec(ctx, "SELECT 1")
			return "", err
		})
		if !errors.Is(err, checktx.Err()) {
			t.Errorf("err = %v, want checktx.Err", err)
		}
	})
	t.Run("an authorized query", func(t *testing.T) {
		ctx, _ := checktx.With(ctxOf(rbac.User))
		var got asked
		_, err := pipeline.Authorize(ctx, pipeline.Env{}, wholeQuery{req: scopeQueryReq(newID()), got: &got})
		if err != nil || got.reads != 1 || !got.readable.All {
			t.Errorf("got %v, %+v, want the body with the whole query allowed", err, got)
		}
	})
	t.Run("an authorized query with a second type", func(t *testing.T) {
		ctx, _ := checktx.With(ctxOf(rbac.User))
		var got asked
		_, err := pipeline.Authorize(ctx, pipeline.Env{}, secondQuery{wholeQuery{req: scopeQueryReq(newID()), got: &got}})
		if err != nil || got.reads != 1 || !got.readable.All || got.readable.Second == nil || !got.readable.Second.All {
			t.Errorf("got %v, %+v, want the body with both types allowed", err, got)
		}
	})
	t.Run("a write", func(t *testing.T) {
		ctx, _ := checktx.With(ctxOf(rbac.User))
		called := false
		_, err := pipeline.Write(ctx, pipeline.Env{}, testWriter[string]{req: globalReq(), body: func(context.Context, pgx.Tx) (string, error) {
			called = true
			return "", nil
		}})
		if !errors.Is(err, checktx.Err()) || called {
			t.Errorf("err = %v, body called = %v, want checktx.Err and no body", err, called)
		}
	})
}

// secondQuery is a wholeQuery with a second type, whose Second runs a statement.
type secondQuery struct{ wholeQuery }

func (secondQuery) Second(ctx context.Context, tx pgx.Tx) (*pipeline.Second, error) {
	_, err := tx.Exec(ctx, "SELECT 1")
	return nil, err
}
