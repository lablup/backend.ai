package sessiongroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a session group owned by the acting user and its permission graph node,
// created in the project and the owner user. The gate is the CREATE of session groups in the project.
func (s *Store) Create(ctx context.Context, in sessiongroup.CreateInput) (sessiongroup.SessionGroup, error) {
	if err := in.Validate(); err != nil {
		return sessiongroup.SessionGroup{}, err
	}
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return sessiongroup.SessionGroup{}, errcode.NewEntity(sessiongroup.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in, owner: user.ID})
}

// createWrite is the write of Create. The audit entry names the session group it made.
type createWrite struct {
	s     *Store
	in    sessiongroup.CreateInput
	owner entity.UserID
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: sessiongroup.CreateOperation(), Scopes: []entity.RuntimeID{w.in.ProjectID.Runtime()}}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessiongroup.SessionGroup, error) {
	return row.Create(ctx, w.s.std.Graph, tx, createSpec{q: w.s.q, in: w.in, owner: w.owner})
}

func (createWrite) AuditTargets(g sessiongroup.SessionGroup) []entity.RuntimeID {
	return []entity.RuntimeID{g.ID.Runtime()}
}

// Get returns a session group, read from the primary. A group a replica group owns is
// NotFound. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.SessionGroupID) (sessiongroup.SessionGroup, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each session group of ids. One the acting user cannot read, one a replica
// group owns and one that does not exist is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.SessionGroupID) (query.Partial[entity.SessionGroupID, sessiongroup.SessionGroup], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the placement: a field left out stays. The sessions already placed are not
// moved.
func (s *Store) Update(ctx context.Context, id entity.SessionGroupID, in sessiongroup.UpdateInput) (sessiongroup.SessionGroup, error) {
	return standard.Update(ctx, s.std, s.rows, updateItem{id: id, in: in})
}

// updateItem is the id and the input of one update.
type updateItem struct {
	id entity.SessionGroupID
	in sessiongroup.UpdateInput
}

func (it updateItem) ItemID() entity.SessionGroupID       { return it.id }
func (it updateItem) ItemInput() sessiongroup.UpdateInput { return it.in }

// Purge deletes a session group at once and returns it as it was. A replica group that owns
// it is a conflict. The sessions of the group keep no group.
func (s *Store) Purge(ctx context.Context, id entity.SessionGroupID) (sessiongroup.SessionGroup, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each session group of ids, each in its own savepoint. An item that
// fails is in Failed and does not undo the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.SessionGroupID) (query.Partial[entity.SessionGroupID, sessiongroup.SessionGroup], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
