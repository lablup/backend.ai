package seed_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func TestAMemberReadsWhatTheRoleOfTheProjectGrants(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	singletons, err := rbacstore.LoadSingletons(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)

	domain := seed.NewDomain(t, pool, seed.Domain{})
	project := seed.NewProject(t, pool, seed.Project{Domain: domain})
	member := seed.NewUser(t, pool, seed.User{Domain: domain})
	stranger := seed.NewUser(t, pool, seed.User{Domain: domain})
	seed.NewRole(t, pool, seed.Role{
		Scope:      project.Runtime(),
		Grants:     []seed.Grant{{On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead}},
		AutoAssign: true,
	})
	seed.Join(t, pool, seed.Membership{Project: project, User: member})

	// A node of the project stands for the entity that is read.
	target := entity.NewID[entity.SessionKind](project.UUID()).Runtime()
	err = dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(ctx, tx, target, []entity.RuntimeID{project.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	reached, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (int, error) {
		ids, err := graph.New().Reached(ctx, tx, project.Runtime(), []entity.RuntimeID{member.Runtime(), stranger.Runtime()})
		return len(ids), err
	})
	if err != nil || reached != 1 {
		t.Fatalf("members of the project = %d, %v; want 1", reached, err)
	}

	cases := []struct {
		name    string
		user    entity.UserID
		perm    rbac.Permission
		allowed bool
	}{
		{"a member reads", member, rbac.PermissionRead, true},
		{"a member does not update", member, rbac.PermissionUpdate, false},
		{"a user out of the project does not read", stranger, rbac.PermissionRead, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			actor := requestctx.ActorUser{ID: c.user, Role: rbac.User}
			acting := requestctx.WithActor(context.Background(), requestctx.UserActor(actor, actor))
			op := rbac.Operation{EntityType: target.Type, Permission: c.perm, CodeOperation: errcode.Read}
			err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
				return gate.Single(acting, tx, rbac.SingleOp{Operation: op}, target)
			})
			if c.allowed {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
				t.Fatalf("err = %v, want Forbidden", err)
			}
		})
	}
}

func TestSeedTwiceOnOneDatabase(t *testing.T) {
	pool := dbtest.New(t)
	for range 2 {
		domain := seed.NewDomain(t, pool, seed.Domain{})
		policy := seed.NewResourcePolicy(t, pool, seed.ResourcePolicy{})
		project := seed.NewProject(t, pool, seed.Project{Domain: domain, ResourcePolicy: policy})
		user := seed.NewUser(t, pool, seed.User{Domain: domain, ResourcePolicy: policy})
		seed.Join(t, pool, seed.Membership{Project: project, User: user})
		seed.NewRole(t, pool, seed.Role{
			Scope:  project.Runtime(),
			Grants: []seed.Grant{{On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead}},
			Users:  []entity.UserID{user},
		})
	}
}
