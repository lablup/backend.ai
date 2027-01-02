package domainstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/domain/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// modelStoreSpec is the row.EntityWithRolesCreator of the model-store project of a new domain,
// with no creator and with the default resource policy and storage policy of a project.
type modelStoreSpec struct {
	q       *sqlgen.Queries
	domain  entity.DomainID
	global  entity.RuntimeID
	history *history.Writer
}

func (c modelStoreSpec) Insert(ctx context.Context, tx pgx.Tx) (sqlgen.CreateModelStoreProjectRow, error) {
	description := project.ModelStoreDescription
	created, err := c.q.CreateModelStoreProject(ctx, tx, sqlgen.CreateModelStoreProjectParams{
		DomainID:    c.domain,
		Name:        project.ModelStoreName,
		Description: text(&description),
		Type:        string(project.KindModelStore),
		State:       string(lifecycle.StateReady),
	})
	if err != nil {
		return sqlgen.CreateModelStoreProjectRow{}, db.TranslateError(err, project.Type(), errcode.Create)
	}
	return created, nil
}

func (c modelStoreSpec) Record(ctx context.Context, tx pgx.Tx, p sqlgen.CreateModelStoreProjectRow) error {
	return c.history.RecordState(ctx, tx, history.StateChange{Target: p.ID.Runtime(), To: lifecycle.StateReady})
}

func (modelStoreSpec) Target(p sqlgen.CreateModelStoreProjectRow) entity.RuntimeID {
	return p.ID.Runtime()
}

func (c modelStoreSpec) CreatedIn(sqlgen.CreateModelStoreProjectRow) []entity.RuntimeID {
	return []entity.RuntimeID{c.domain.Runtime(), c.global}
}

func (modelStoreSpec) Preconditions() []row.Precondition { return nil }

func (modelStoreSpec) Template(sqlgen.CreateModelStoreProjectRow) graph.RoleTemplate {
	return graph.RoleTemplate{ScopeName: project.ModelStoreName}
}

// createModelStore makes the model-store project of the domain id: the project with its node and
// preset roles, the READ share of its policies and the use of the default authenticated ingress
// gateway group. No user joins it: a new domain has none, and a user create joins it.
func (s *Store) createModelStore(ctx context.Context, tx pgx.Tx, id entity.DomainID) error {
	spec := modelStoreSpec{q: s.q, domain: id, global: s.global, history: s.history}
	p, err := row.CreateWithRoles(ctx, s.graph, tx, spec)
	if err != nil {
		return err
	}
	var policies []entity.RuntimeID
	if p.ResourcePolicyID != nil {
		policies = append(policies, p.ResourcePolicyID.Runtime())
	}
	if p.StoragePolicyID != nil {
		policies = append(policies, p.StoragePolicyID.Runtime())
	}
	for _, policy := range policies {
		if err := s.graph.ResetShare(ctx, tx, graph.Link{Scope: p.ID.Runtime(), Entity: policy}, rbac.PermissionRead); err != nil {
			return err
		}
	}
	link, found, err := s.uses.DefaultFor(ctx, tx, p.ID.Runtime())
	if err != nil {
		return err
	}
	if found {
		if _, err := row.LinkCreated(ctx, s.graph, tx, link); err != nil {
			return err
		}
	}
	return nil
}
