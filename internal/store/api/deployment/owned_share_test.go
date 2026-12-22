package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	entitysharestore "github.com/lablup/backend.ai/internal/store/api/entityshare"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func TestShareOfAnOwnedDeploymentIsRejected(t *testing.T) {
	e := newEnv(t)
	s := e.ownedSetup(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	shares, err := entitysharestore.New(entitysharestore.Deps{
		Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit: noAudit{}, Graph: graph.New(), Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	recipient := entity.NewID[entity.UserKind](e.newUser(t))
	e.provision(t, recipient.Runtime())
	policy := "pp" + suffix()
	e.exec(t, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy)
	personal := e.scan(t, `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id, creator_id, state)
		VALUES ($1, '{}', '{}', $2, 'personal', $3, $4, 'ready') RETURNING id`, "p"+suffix(), policy, e.domain, recipient.UUID())
	e.provision(t, entity.NewID[entity.ProjectKind](personal).Runtime())
	user := e.userWithRole(t, recipient.UUID(), roleGrant{ScopeType: entity.UserKind{}.Type(), ScopeID: recipient.UUID(), On: entityshare.Type(), Perm: rbac.PermissionUpdate})
	offer := func(target entity.RuntimeID) (entityshare.EntityShare, error) {
		return shares.Create(e.admin, entityshare.CreateInput{Target: target, Recipient: entityshare.Recipient{User: &recipient}})
	}

	// The offer of the generic deployment is made and accepted as before.
	share, err := offer(s.generic.Runtime())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := shares.Accept(user, share.ID); err != nil || got.Status != entityshare.StatusAccepted {
		t.Fatalf("Accept = %+v, %v", got, err)
	}

	_, err = offer(s.owned.Runtime())
	wantKind(t, err, errcode.InvalidInput)

	// An offer made before a model deployment owned the deployment is not accepted.
	late := e.insert(t, fixture{name: "late"})
	e.provisionIn(t, late.Runtime(), entity.NewID[entity.ProjectKind](e.project).Runtime())
	early, err := offer(late.Runtime())
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `INSERT INTO model_deployments (id) VALUES ($1)`, late.UUID())
	_, err = shares.Accept(user, early.ID)
	wantKind(t, err, errcode.InvalidInput)
}
