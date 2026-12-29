package ingressgroupstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an ingress group with its permission graph node in the global scope. The gate
// is the global CREATE. A taken name or wildcard domain is a conflict.
func (s *Store) Create(ctx context.Context, in ingressgroup.CreateInput) (ingressgroup.IngressGroup, error) {
	return pipeline.Write(ctx, s.std.Pipeline, &createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the group it made and the group
// that lost the default mark.
type createWrite struct {
	s       *Store
	in      ingressgroup.CreateInput
	cleared []entity.RuntimeID
}

func (*createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: ingressgroup.CreateOperation()}
}

func (w *createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressgroup.IngressGroup, error) {
	// A write that ends in a deadlock runs again.
	w.cleared = nil
	if err := w.in.Validate(); err != nil {
		return ingressgroup.IngressGroup{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{s: w.s, in: w.in, cleared: &w.cleared})
}

func (w *createWrite) AuditTargets(v ingressgroup.IngressGroup) []entity.RuntimeID {
	return append([]entity.RuntimeID{v.ID.Runtime()}, w.cleared...)
}

// Update changes the fields given: a field left out stays, an empty list and a null wildcard
// domain clear the value. A new default takes the mark from the previous one. A changed wildcard
// domain makes every frontend of the group that is not releasing pending, and changed allowed
// client IPs make those of TCP ports pending. It is a conflict to take the name or the domain of
// another group, to unset the default, to remove a port a frontend holds from the pool and to
// empty the allowed client IPs while a frontend holds a TCP port. An input that changes nothing
// reads the group.
func (s *Store) Update(ctx context.Context, id ingressgroupid.IngressGroupID, in ingressgroup.UpdateInput) (ingressgroup.IngressGroup, error) {
	return standard.Update(ctx, s.std, &editRows{groupRows: s.rows}, ingressgroup.UpdateItem{ID: id, Input: in})
}

// Purge deletes the group, its relations to domains and projects and its graph node in the
// request, and returns the group as it was. A default group and one with a frontend or an ingress
// are a conflict.
func (s *Store) Purge(ctx context.Context, id ingressgroupid.IngressGroupID) (ingressgroup.IngressGroup, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// Get returns an ingress group, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id ingressgroupid.IngressGroupID) (ingressgroup.IngressGroup, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each ingress group of ids. One the acting user cannot read or that does not
// exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []ingressgroupid.IngressGroupID) (query.Partial[ingressgroupid.IngressGroupID, ingressgroup.IngressGroup], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}
