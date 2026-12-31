// Package seed makes the rows every database test of a store needs: domains, users,
// projects, resource policies and roles, with the permission graph rows the create of the API
// server writes. It imports no entity store, so the tests of every store can use it.
//
// Each function runs one transaction on the pool and fails the test on an error. A name or an
// email left empty is made unique, so a test calls them any number of times on one database.
// A user or a project without a resource policy takes the default policy of the migrations,
// as a create does. A create of a user also makes its personal project; NewUser does not.
package seed

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// Domain is a domain to make.
type Domain struct {
	Name string
}

// NewDomain inserts a ready domain.
func NewDomain(t *testing.T, pool *pgxpool.Pool, in Domain) entity.DomainID {
	t.Helper()
	ctx := t.Context()
	singletons := loadSingletons(t, pool)
	name := orUnique(in.Name, "domain-")
	var id entity.DomainID
	inTx(t, pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, name).Scan(&id); err != nil {
			return err
		}
		node := created{id: id.Runtime(), in: []entity.RuntimeID{singletons.Global}, name: name}
		return provision(ctx, tx, node)
	})
	return id
}

// User is a user of a domain to make, with the role "user". A zero ResourcePolicy is the
// default policy of users.
type User struct {
	Domain         entity.DomainID
	Name           string
	Email          string
	ResourcePolicy entity.ResourcePolicyID
}

// NewUser inserts a ready user of the domain, shares its policies with it and grants it the
// auto_assign roles of its own, its domain and the public scope.
func NewUser(t *testing.T, pool *pgxpool.Pool, in User) entity.UserID {
	t.Helper()
	ctx := t.Context()
	singletons := loadSingletons(t, pool)
	name := orUnique(in.Name, "user-")
	email := in.Email
	if email == "" {
		email = orUnique("", "u-") + "@example.com"
	}
	var id entity.UserID
	inTx(t, pool, func(tx pgx.Tx) error {
		var resourcePolicy, storagePolicy uuid.UUID
		err := tx.QueryRow(ctx, `INSERT INTO users (username, email, domain_id, role, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
			VALUES ($1, $2, $3, 'user', false,
				COALESCE($4, (SELECT rp.id FROM resource_policies rp WHERE rp.is_user_default)),
				(SELECT sp.id FROM storage_policies sp WHERE sp.is_user_default), 'ready')
			RETURNING id, resource_policy_id, storage_policy_id`,
			name, email, in.Domain.UUID(), optional(in.ResourcePolicy)).Scan(&id, &resourcePolicy, &storagePolicy)
		if err != nil {
			return err
		}
		node := created{id: id.Runtime(), in: []entity.RuntimeID{in.Domain.Runtime(), singletons.Global}, name: name}
		if err := provision(ctx, tx, node); err != nil {
			return err
		}
		roster := pipeline.NewRoster(graph.New())
		for _, scope := range []entity.RuntimeID{id.Runtime(), in.Domain.Runtime(), singletons.Public} {
			if err := roster.GrantScopeRoles(ctx, tx, scope, id); err != nil {
				return err
			}
		}
		return sharePolicies(ctx, tx, id.Runtime(), policies{resource: resourcePolicy, storage: storagePolicy})
	})
	return id
}

// Project is a general project of a domain to make. A zero ResourcePolicy is the default
// policy of projects.
type Project struct {
	Domain         entity.DomainID
	Name           string
	ResourcePolicy entity.ResourcePolicyID
}

// NewProject inserts a ready project of the domain and shares its policies with it.
func NewProject(t *testing.T, pool *pgxpool.Pool, in Project) entity.ProjectID {
	t.Helper()
	ctx := t.Context()
	singletons := loadSingletons(t, pool)
	name := orUnique(in.Name, "project-")
	var id entity.ProjectID
	inTx(t, pool, func(tx pgx.Tx) error {
		var resourcePolicy, storagePolicy uuid.UUID
		err := tx.QueryRow(ctx, `INSERT INTO projects (domain_id, name, type, resource_policy_id, storage_policy_id, state, total_resource_slots, allowed_vfolder_hosts)
			VALUES ($1, $2, 'general',
				COALESCE($3, (SELECT rp.id FROM resource_policies rp WHERE rp.is_project_default)),
				(SELECT sp.id FROM storage_policies sp WHERE sp.is_project_default), 'ready', '{}', '{}')
			RETURNING id, resource_policy_id, storage_policy_id`,
			in.Domain.UUID(), name, optional(in.ResourcePolicy)).Scan(&id, &resourcePolicy, &storagePolicy)
		if err != nil {
			return err
		}
		node := created{id: id.Runtime(), in: []entity.RuntimeID{in.Domain.Runtime(), singletons.Global}, name: name}
		if err := provision(ctx, tx, node); err != nil {
			return err
		}
		return sharePolicies(ctx, tx, id.Runtime(), policies{resource: resourcePolicy, storage: storagePolicy})
	})
	return id
}

// Membership is a user to put on a project.
type Membership struct {
	Project entity.ProjectID
	User    entity.UserID
}

// Join puts the user on the project as a join does: a share capped to READ and the
// auto_assign roles of the project.
func Join(t *testing.T, pool *pgxpool.Pool, in Membership) {
	t.Helper()
	ctx := t.Context()
	inTx(t, pool, func(tx pgx.Tx) error {
		link := graph.Link{Scope: in.Project.Runtime(), Entity: in.User.Runtime()}
		return pipeline.NewRoster(graph.New()).Enroll(ctx, tx, link, false)
	})
}

// ResourcePolicy is a resource policy to make. An empty DefaultForUnspecified is UNLIMITED.
type ResourcePolicy struct {
	Name                  string
	DefaultForUnspecified string
}

// NewResourcePolicy inserts a resource policy that is no default.
func NewResourcePolicy(t *testing.T, pool *pgxpool.Pool, in ResourcePolicy) entity.ResourcePolicyID {
	t.Helper()
	ctx := t.Context()
	singletons := loadSingletons(t, pool)
	name := orUnique(in.Name, "policy-")
	unspecified := in.DefaultForUnspecified
	if unspecified == "" {
		unspecified = "UNLIMITED"
	}
	var id entity.ResourcePolicyID
	inTx(t, pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO resource_policies (name, default_for_unspecified) VALUES ($1, $2) RETURNING id`,
			name, unspecified).Scan(&id)
		if err != nil {
			return err
		}
		return graph.New().ProvisionIn(ctx, tx, id.Runtime(), []entity.RuntimeID{singletons.Global})
	})
	return id
}

// NewCudaMemSlot inserts the slot type cuda.mem as the migrations make it, with its node in
// global and public. The product reads it by name for a GPU, and dbtest.New does not have it. It does nothing
// when the slot type exists.
func NewCudaMemSlot(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	singletons := loadSingletons(t, pool)
	inTx(t, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `INSERT INTO resource_slot_types (slot_name, slot_type, display_name, description, display_unit, display_icon, rank, number_format_binary)
			VALUES ('cuda.mem', 'bytes', 'GPU', 'CUDA-capable GPU memory', 'GiB', 'nvidia', 300, true)
			ON CONFLICT (slot_name) DO NOTHING RETURNING id`)
		if err != nil {
			return err
		}
		added, err := pgx.CollectRows(rows, pgx.RowTo[entity.ResourceSlotTypeID])
		if err != nil {
			return err
		}
		for _, id := range added {
			if err := graph.New().ProvisionIn(ctx, tx, id.Runtime(), []entity.RuntimeID{singletons.Global, singletons.Public}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Grant is one permission bit of a role on every field of every entity of the type.
type Grant struct {
	On   entity.Type
	Perm rbac.Permission
}

// Role is a custom role of a scope to make. The scope needs a node. With AutoAssign a user
// who joins the scope later takes the role.
type Role struct {
	Scope      entity.RuntimeID
	Grants     []Grant
	Users      []entity.UserID
	AutoAssign bool
}

// NewRole inserts a ready role of the scope with its permissions and gives it to the users.
func NewRole(t *testing.T, pool *pgxpool.Pool, in Role) entity.RoleID {
	t.Helper()
	ctx := t.Context()
	name := orUnique("", "role-")
	var id entity.RoleID
	inTx(t, pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id, auto_assign)
			VALUES ($1, 'custom', 'ready', $2, $3, $4) RETURNING id`,
			name, string(in.Scope.Type), in.Scope.UUID, in.AutoAssign).Scan(&id)
		if err != nil {
			return err
		}
		if err := graph.New().ProvisionIn(ctx, tx, id.Runtime(), []entity.RuntimeID{in.Scope}); err != nil {
			return err
		}
		for _, g := range in.Grants {
			if _, err := tx.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
				id.UUID(), string(g.On), int16(g.Perm)); err != nil {
				return err
			}
		}
		for _, user := range in.Users {
			if _, err := tx.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), id.UUID()); err != nil {
				return err
			}
		}
		return nil
	})
	return id
}

// created is a role managed entity that was inserted, and the scopes it was created in.
type created struct {
	id   entity.RuntimeID
	in   []entity.RuntimeID
	name string
}

// provision writes the node of the entity and the roles of its presets.
func provision(ctx context.Context, tx pgx.Tx, c created) error {
	g := graph.New()
	if err := g.ProvisionIn(ctx, tx, c.id, c.in); err != nil {
		return err
	}
	return g.ProvisionPresetRoles(ctx, tx, c.id, graph.RoleTemplate{ScopeName: c.name})
}

// policies are the policies of a user or a project.
type policies struct {
	resource, storage uuid.UUID
}

// sharePolicies gives the scope READ on its policies.
func sharePolicies(ctx context.Context, tx pgx.Tx, scope entity.RuntimeID, p policies) error {
	g := graph.New()
	for _, policy := range []entity.RuntimeID{
		entity.NewID[entity.ResourcePolicyKind](p.resource).Runtime(),
		entity.NewID[entity.StoragePolicyKind](p.storage).Runtime(),
	} {
		if err := g.ResetShare(ctx, tx, graph.Link{Scope: scope, Entity: policy}, rbac.PermissionRead); err != nil {
			return err
		}
	}
	return nil
}

// optional is the bind value of a policy that may be left out.
func optional(id entity.ResourcePolicyID) *uuid.UUID {
	v := id.UUID()
	if v == uuid.Nil {
		return nil
	}
	return &v
}

func orUnique(value, prefix string) string {
	if value != "" {
		return value
	}
	return prefix + uuid.Must(uuid.NewV7()).String()
}

func loadSingletons(t *testing.T, pool *pgxpool.Pool) rbacstore.Singletons {
	t.Helper()
	s, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func inTx(t *testing.T, pool *pgxpool.Pool, fn func(pgx.Tx) error) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), pool, fn); err != nil {
		t.Fatal(err)
	}
}
