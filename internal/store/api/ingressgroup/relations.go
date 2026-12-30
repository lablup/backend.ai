package ingressgroupstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/ingressgroup/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// LinkDomain allows the domain to use the ingress group. It needs the global CREATE of ingress
// groups. A pair that is linked already succeeds and changes nothing. A domain or a group that
// does not exist is not found, and a domain whose purge is requested or under way is a conflict.
func (s *Store) LinkDomain(ctx context.Context, item ingressgroup.DomainRelation) (ingressgroup.DomainRelation, error) {
	return writeRelation(ctx, s, relationWrite[entity.DomainKind]{s: s, item: item})
}

// UnlinkDomain stops the domain from using the ingress group. It needs the global SOFT_DELETE of
// ingress groups. A pair that is not linked is not found. The frontends that exist stay; a frontend
// is not created in the group or moved to it any more. A create or a move that locked the group
// first commits before the unlink does.
func (s *Store) UnlinkDomain(ctx context.Context, item ingressgroup.DomainRelation) (ingressgroup.DomainRelation, error) {
	return writeRelation(ctx, s, relationWrite[entity.DomainKind]{s: s, item: item, unlink: true})
}

// LinkProject is LinkDomain for a project.
func (s *Store) LinkProject(ctx context.Context, item ingressgroup.ProjectRelation) (ingressgroup.ProjectRelation, error) {
	return writeRelation(ctx, s, relationWrite[entity.ProjectKind]{s: s, item: item})
}

// UnlinkProject is UnlinkDomain for a project.
func (s *Store) UnlinkProject(ctx context.Context, item ingressgroup.ProjectRelation) (ingressgroup.ProjectRelation, error) {
	return writeRelation(ctx, s, relationWrite[entity.ProjectKind]{s: s, item: item, unlink: true})
}

func writeRelation[K ingressgroup.HolderKind](ctx context.Context, s *Store, w relationWrite[K]) (ingressgroup.Relation[K], error) {
	return pipeline.Write(ctx, s.std.Pipeline, w)
}

// relationWrite is the write of a link or an unlink.
type relationWrite[K ingressgroup.HolderKind] struct {
	s      *Store
	item   ingressgroup.Relation[K]
	unlink bool
}

func (w relationWrite[K]) Requirement() rbac.Requirement {
	if w.unlink {
		return rbac.GlobalRequirement{Op: ingressgroup.UnlinkOperation[K]()}
	}
	return rbac.GlobalRequirement{Op: ingressgroup.LinkOperation[K]()}
}

func (w relationWrite[K]) AuditTargets(ingressgroup.Relation[K]) []entity.RuntimeID {
	return w.item.Ends()
}

func (w relationWrite[K]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (ingressgroup.Relation[K], error) {
	code := w.Requirement().Operation().CodeOperation
	holder, group := w.item.HolderID.Runtime(), w.item.IngressGroupID
	if err := w.s.checkHolder(ctx, tx, code, holder); err != nil {
		return w.item, err
	}
	found, err := w.s.uses.LockGroup(ctx, tx, group.UUID())
	if err != nil {
		return w.item, db.TranslateError(err, ingressgroup.Type(), code)
	}
	if !found {
		return w.item, errcode.NewEntity(ingressgroup.Type(), code, errcode.NotFound).
			WithMsg(fmt.Sprintf("ingress group %s does not exist", group))
	}
	relation := w.s.uses.Relation(group.UUID(), holder)
	if w.unlink {
		deleted, err := row.PurgeRelation(ctx, w.s.graph, tx, relation)
		if err == nil && !deleted {
			err = errcode.NewEntity(ingressgroup.Type(), code, errcode.NotFound).
				WithMsg(fmt.Sprintf("the ingress group is not linked to the %s", holder.Type))
		}
		return w.item, err
	}
	// The graph rows of a pair that is linked are not written again, which would move the
	// permission position.
	linked, err := relation.Exists(ctx, tx)
	if err != nil || linked {
		return w.item, err
	}
	_, err = row.CreateRelation(ctx, w.s.graph, tx, relation)
	return w.item, err
}

// checkHolder answers not found for a domain or a project that does not exist and a conflict for
// one whose purge is requested or under way; a soft deleted one is accepted. The share lock
// holds off a change of its state.
func (s *Store) checkHolder(ctx context.Context, tx pgx.Tx, code errcode.Operation, holder entity.RuntimeID) error {
	var cur sqlgen.GetRelationDomainRow
	var found bool
	var err error
	if holder.Type == (entity.DomainKind{}).Type() {
		cur, found, err = db.Optional(s.q.GetRelationDomain(ctx, tx, holder.UUID))
	} else {
		var v sqlgen.GetRelationProjectRow
		v, found, err = db.Optional(s.q.GetRelationProject(ctx, tx, holder.UUID))
		cur = sqlgen.GetRelationDomainRow(v)
	}
	switch {
	case err != nil:
		return db.TranslateError(err, holder.Type, code)
	case !found:
		return errcode.NewEntity(holder.Type, code, errcode.NotFound).WithMsg(fmt.Sprintf("%s %s does not exist", holder.Type, holder.UUID))
	case lifecycle.DesiredState(cur.DesiredState.String) == lifecycle.DesiredPurged || lifecycle.State(cur.State) == lifecycle.StatePurging:
		return lifecycle.New(holder.Type).Update()
	}
	return nil
}
