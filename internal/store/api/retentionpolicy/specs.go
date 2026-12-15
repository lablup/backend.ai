package retentionpolicystore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/api/retentionpolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// hoursPerDay and daysPerMonth turn the parts of an interval into days. The policy period is
// written in whole days.
const (
	microsecondsPerDay = int64(24 * 60 * 60 * 1_000_000)
	daysPerMonth       = 30
)

func days(v pgtype.Interval) int {
	return int(v.Months)*daysPerMonth + int(v.Days) + int(v.Microseconds/microsecondsPerDay)
}

func toPolicy(r sqlgen.RetentionPolicy) retentionpolicy.Policy {
	p := retentionpolicy.Policy{
		ID:                  r.ID,
		Category:            retentionpolicy.Category(r.Category),
		RetentionPeriodDays: days(r.RetentionPeriod),
		Enabled:             r.Enabled,
		CreatedAt:           r.CreatedAt.Time,
		UpdatedAt:           r.UpdatedAt.Time,
	}
	if r.LastSweptAt.Valid {
		t := r.LastSweptAt.Time
		p.LastSweptAt = &t
	}
	return p
}

// createSpec is the row.EntityCreator of a policy: the row and the node created in the global
// scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     retentionpolicy.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (retentionpolicy.Policy, error) {
	enabled := true
	if c.in.Enabled != nil {
		enabled = *c.in.Enabled
	}
	created, err := c.q.CreateRetentionPolicy(ctx, tx, sqlgen.CreateRetentionPolicyParams{
		Category:      string(c.in.Category),
		RetentionDays: int32(c.in.RetentionPeriodDays),
		Enabled:       enabled,
	})
	if err != nil {
		return retentionpolicy.Policy{}, db.TranslateError(err, retentionpolicy.Type(), errcode.Create)
	}
	return toPolicy(created), nil
}

func (createSpec) Target(v retentionpolicy.Policy) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(retentionpolicy.Policy) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.RetentionPolicyID
	in retentionpolicy.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[retentionpolicy.Policy], error) {
	p := sqlgen.UpdateRetentionPolicyParams{ID: u.id}
	if u.in.RetentionPeriodDays != nil {
		p.RetentionDays = pgtype.Int4{Int32: int32(*u.in.RetentionPeriodDays), Valid: true}
	}
	if u.in.Enabled != nil {
		p.Enabled = pgtype.Bool{Bool: *u.in.Enabled, Valid: true}
	}
	r, found, err := db.Optional(u.q.UpdateRetentionPolicy(ctx, tx, p))
	if err != nil {
		return row.Updated[retentionpolicy.Policy]{}, db.TranslateError(err, retentionpolicy.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[retentionpolicy.Policy]{}, nil
	}
	return row.Updated[retentionpolicy.Policy]{Value: toPolicy(r), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of a policy. Nothing refuses a purge.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.RetentionPolicyID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeRetentionPolicy(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, retentionpolicy.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (purgeSpec) Conflicts() []row.Conflict { return nil }
