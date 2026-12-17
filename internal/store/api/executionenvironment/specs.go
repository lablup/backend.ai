package executionenvironmentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/executionenvironment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

func toExecutionEnvironment(r sqlgen.ExecutionEnvironment) executionenvironment.ExecutionEnvironment {
	v := executionenvironment.ExecutionEnvironment{
		ID:              r.ID,
		Name:            r.Name,
		Kind:            executionenvironment.Kind(r.Kind),
		CredentialID:    r.CredentialID,
		ResourceGroupID: r.ResourceGroupID,
		CreatedAt:       r.CreatedAt.Time,
		UpdatedAt:       r.UpdatedAt.Time,
	}
	v.APIAddress = textPtr(r.ApiAddress)
	v.CABundle = textPtr(r.CaBundle)
	v.Namespace = textPtr(r.Namespace)
	v.NodePoolLabel = textPtr(r.NodePoolLabel)
	if r.DataGid.Valid {
		gid := r.DataGid.Int32
		v.DataGID = &gid
	}
	return v
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func text(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func credentialOf(id *entity.CredentialID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: true}
}

func groupOf(id *entity.ResourceGroupID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: id.UUID(), Valid: true}
}

func int4(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

// createSpec is the row.EntityCreator of an execution environment: the row and the node
// created in the global scope.
type createSpec struct {
	q      *sqlgen.Queries
	in     executionenvironment.CreateInput
	global entity.RuntimeID
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (executionenvironment.ExecutionEnvironment, error) {
	in := c.in
	created, err := c.q.CreateExecutionEnvironment(ctx, tx, sqlgen.CreateExecutionEnvironmentParams{
		Name:            in.Name,
		Kind:            string(in.Kind),
		ApiAddress:      text(in.APIAddress),
		CaBundle:        text(in.CABundle),
		CredentialID:    in.CredentialID,
		Namespace:       text(in.Namespace),
		ResourceGroupID: in.ResourceGroupID,
		DataGid:         int4(in.DataGID),
		NodePoolLabel:   text(in.NodePoolLabel),
	})
	if err != nil {
		return executionenvironment.ExecutionEnvironment{}, db.TranslateError(err, executionenvironment.Type(), errcode.Create)
	}
	return toExecutionEnvironment(created), nil
}

func (createSpec) Target(v executionenvironment.ExecutionEnvironment) entity.RuntimeID {
	return v.ID.Runtime()
}

func (c createSpec) CreatedIn(executionenvironment.ExecutionEnvironment) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.ExecutionEnvironmentID
	in executionenvironment.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[executionenvironment.ExecutionEnvironment], error) {
	in := u.in
	ca, _ := in.CABundle.Get()
	label, _ := in.NodePoolLabel.Get()
	gid, _ := in.DataGID.Get()
	p := sqlgen.UpdateExecutionEnvironmentParams{
		ID:                 u.id,
		ApiAddress:         text(in.APIAddress),
		CredentialID:       credentialOf(in.CredentialID),
		Namespace:          text(in.Namespace),
		ResourceGroupID:    groupOf(in.ResourceGroupID),
		ClearDataGid:       in.DataGID.IsNull(),
		ClearCaBundle:      in.CABundle.IsNull(),
		ClearNodePoolLabel: in.NodePoolLabel.IsNull(),
	}
	if in.DataGID.IsSet() {
		p.DataGid = pgtype.Int4{Int32: gid, Valid: true}
	}
	if in.CABundle.IsSet() {
		p.CaBundle = pgtype.Text{String: ca, Valid: true}
	}
	if in.NodePoolLabel.IsSet() {
		p.NodePoolLabel = pgtype.Text{String: label, Valid: true}
	}
	r, found, err := db.Optional(u.q.UpdateExecutionEnvironment(ctx, tx, p))
	if err != nil {
		return row.Updated[executionenvironment.ExecutionEnvironment]{}, db.TranslateError(err, executionenvironment.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[executionenvironment.ExecutionEnvironment]{}, nil
	}
	return row.Updated[executionenvironment.ExecutionEnvironment]{Value: toExecutionEnvironment(r), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of an execution environment. An environment that agents name is a
// conflict. The lease row of the environment goes with it.
type purgeSpec struct {
	q  *sqlgen.Queries
	id entity.ExecutionEnvironmentID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.q.PurgeExecutionEnvironment(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, executionenvironment.Type(), errcode.Purge)
	}
	if n == 0 {
		return false, nil
	}
	if err := p.q.DeleteExecutionEnvironmentLease(ctx, tx, executionenvironment.LeaseName(p.id)); err != nil {
		return false, db.TranslateError(err, executionenvironment.Type(), errcode.Purge)
	}
	return true, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict { return []row.Conflict{inUse(p)} }

// inUse holds while an agent names the environment.
type inUse struct {
	q  *sqlgen.Queries
	id entity.ExecutionEnvironmentID
}

func (c inUse) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	used, err := c.q.ExecutionEnvironmentInUse(ctx, tx, &c.id)
	if err != nil {
		return false, db.TranslateError(err, executionenvironment.Type(), errcode.Purge)
	}
	return used, nil
}

func (inUse) Err() error { return executionenvironment.PurgeBlocked() }
