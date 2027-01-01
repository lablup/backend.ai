package globalsettingsstore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	domain "github.com/lablup/backend.ai/internal/domain/globalsettings"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/globalsettings/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/globalsettings"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
}

// Store reads the global values and updates them. Build it with New.
type Store struct {
	env    pipeline.Env
	values *globalsettings.Reader
	q      *sqlgen.Queries
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("global settings store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("global settings store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("global settings store: Audit is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("global settings store: Positions is required")
	}
	return &Store{env: d.Pipeline, values: globalsettings.New(), q: sqlgen.New()}, nil
}

// Read returns the global values to any signed-in user.
func (s *Store) Read(ctx context.Context) (domain.Settings, error) {
	return pipeline.ReadSignedIn(ctx, s.env, settingsRead{values: s.values})
}

// Update changes the values sent and returns the global values: a value left out stays, and an
// input with no value writes nothing. It needs a superadmin. The audit entry of a success, a
// refusal and a failure names the values of the input.
func (s *Store) Update(ctx context.Context, in domain.UpdateInput) (domain.Settings, error) {
	return pipeline.Write(ctx, s.env, updateWrite{s: s, in: in})
}

// updateWrite is the write of Update.
type updateWrite struct {
	s  *Store
	in domain.UpdateInput
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.SuperadminRequirement{Op: domain.UpdateOperation()}
}

// AuditDetail names the values of the input: the global values have no entity id.
func (w updateWrite) AuditDetail() string { return w.in.AuditDetail() }

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (domain.Settings, error) {
	if err := w.in.Validate(); err != nil {
		return domain.Settings{}, err
	}
	if w.in.IsEmpty() {
		v, err := w.s.values.Read(ctx, tx)
		return domain.Settings(v), err
	}
	var days pgtype.Int4
	if n, ok := w.in.MaxAccessTokenLifetimeDays.Get(); ok {
		days = pgtype.Int4{Int32: int32(n), Valid: true}
	}
	row, err := w.s.q.UpdateGlobalSettings(ctx, tx, days)
	if err != nil {
		return domain.Settings{}, db.TranslateError(err, domain.EntityType, errcode.Update)
	}
	return domain.Settings{MaxAccessTokenLifetimeDays: int(row.MaxAccessTokenLifetimeDays), UpdatedAt: row.UpdatedAt.Time}, nil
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
