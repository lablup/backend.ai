package globalsettingsstore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	domain "github.com/lablup/backend.ai/internal/domain/globalsettings"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/globalsettings"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
}

// Store reads the global values. Build it with New.
type Store struct {
	env    pipeline.Env
	values *globalsettings.Reader
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	if d.Pipeline.Pools == nil {
		return nil, errors.New("global settings store: Pools is required")
	}
	return &Store{env: d.Pipeline, values: globalsettings.New()}, nil
}

// Read returns the global values to any signed-in user.
func (s *Store) Read(ctx context.Context) (domain.Settings, error) {
	return pipeline.ReadSignedIn(ctx, s.env, settingsRead{values: s.values})
}

// settingsRead is the read of Read.
type settingsRead struct{ values *globalsettings.Reader }

func (settingsRead) Operation() rbac.Operation { return domain.ReadOperation() }

func (settingsRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r settingsRead) Read(ctx context.Context, tx pgx.Tx) (domain.Settings, error) {
	v, err := r.values.Read(ctx, tx)
	if err != nil {
		return domain.Settings{}, err
	}
	return domain.Settings(v), nil
}
