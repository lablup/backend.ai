package appconfigstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func eqString(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }

// label tags a row of the entity type with the label env=prod.
func (e *env) label(t *testing.T, typ string, id uuid.UUID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, 'env', 'prod')`, typ, id); err != nil {
		t.Fatal(err)
	}
}

// newUser inserts a user, which the role of the user refers to.
func (e *env) newUser(t *testing.T) entity.UserID {
	t.Helper()
	name := "u-" + uuid.Must(uuid.NewV7()).String()
	var domainID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

func withLabel() *query.EntityLabelRelationFilter {
	return &query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: eqString("env")}}
}

func TestFragmentSearchByLabelsFindsTheLabelledFragments(t *testing.T) {
	e := newEnv(t)
	tagged := e.publicFragment(t, "tagged", `{}`)
	e.publicFragment(t, "plain", `{}`)
	e.label(t, string(appconfig.FragmentType()), tagged.ID.UUID())
	res, err := e.fragments.GlobalSearch(e.admin, appconfig.FragmentSearchInput{Filter: appconfig.FragmentFilter{Labels: withLabel()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != tagged.ID {
		t.Fatalf("fragments = %+v, want only the labelled fragment", res.Items)
	}
}

func TestFragmentSearchByDefinitionFindsTheFragmentsOfTheDefinition(t *testing.T) {
	e := newEnv(t)
	ui := e.publicFragment(t, "ui", `{}`)
	e.publicFragment(t, "cli", `{}`)
	some := appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		Some: &appconfig.DefinitionFilter{Name: eqString("ui")},
	}}
	res, err := e.fragments.GlobalSearch(e.admin, appconfig.FragmentSearchInput{Filter: some})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != ui.ID {
		t.Fatalf("some = %+v, want only the fragment of the definition ui", res.Items)
	}
	none := appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{
		None: &appconfig.DefinitionFilter{Name: eqString("ui")},
	}}
	res, err = e.fragments.GlobalSearch(e.admin, appconfig.FragmentSearchInput{Filter: none})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID == ui.ID {
		t.Fatalf("none = %+v, want only the fragment of the other definition", res.Items)
	}
}

func TestScopedFragmentSearchByDefinitionIgnoresTheDefinitionsTheCallerCannotRead(t *testing.T) {
	e := newEnv(t)
	def, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "ui"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: def.ID, ScopeType: appconfig.ScopeDomain}); err != nil {
		t.Fatal(err)
	}
	scope := uuid.Must(uuid.NewV7())
	// The scope has a node that governs itself: the role of the scope reaches the scope through it.
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, entity.NewID[entity.DomainKind](scope).Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO app_config_fragments (definition_id, scope_type, scope_id, settings) VALUES ($1, $2, $3, '{}'::jsonb)`,
		def.ID.UUID(), string(appconfig.ScopeDomain), scope); err != nil {
		t.Fatal(err)
	}
	// The user reads the fragments of the scope and no definition.
	user := e.newUser(t)
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+scope.String(), string(appconfig.ScopeDomain), scope).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(appconfig.FragmentType()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(userCtx(rbac.User), requestctx.UserActor(requestctx.ActorUser{ID: user, Role: rbac.User}, requestctx.ActorUser{ID: user, Role: rbac.User}))
	in := func(f appconfig.FragmentFilter) appconfig.FragmentScopedSearchInput {
		return appconfig.FragmentScopedSearchInput{
			Scope:               appconfig.FragmentScope{Type: appconfig.ScopeDomain, ID: scope},
			FragmentSearchInput: appconfig.FragmentSearchInput{Filter: f},
		}
	}
	some := appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{Some: &appconfig.DefinitionFilter{Name: eqString("ui")}}}
	none := appconfig.FragmentFilter{Definition: &query.Relation[appconfig.DefinitionFilter]{None: &appconfig.DefinitionFilter{Name: eqString("ui")}}}

	res, err := e.fragments.ScopedSearch(ctx, in(appconfig.FragmentFilter{}))
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("no filter = %+v, %v; want the fragment of the scope", res, err)
	}
	res, err = e.fragments.ScopedSearch(ctx, in(some))
	if err != nil || len(res.Items) != 0 {
		t.Fatalf("some = %+v, %v; want no fragment: the definition is not readable", res, err)
	}
	res, err = e.fragments.ScopedSearch(ctx, in(none))
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("none = %+v, %v; want the fragment: no readable definition matches", res, err)
	}
	// The same holds for the relation inside NOT and OR.
	res, err = e.fragments.ScopedSearch(ctx, in(appconfig.FragmentFilter{Not: []appconfig.FragmentFilter{some}}))
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("not some = %+v, %v; want the fragment: the unreadable definition does not match", res, err)
	}
	res, err = e.fragments.ScopedSearch(ctx, in(appconfig.FragmentFilter{Or: []appconfig.FragmentFilter{some, {ScopeID: &query.UUIDFilter{Equals: &scope}}}}))
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("or some = %+v, %v; want the fragment only through the other branch", res, err)
	}
	res, err = e.fragments.ScopedSearch(ctx, in(appconfig.FragmentFilter{Or: []appconfig.FragmentFilter{some}}))
	if err != nil || len(res.Items) != 0 {
		t.Fatalf("or of some alone = %+v, %v; want no fragment", res, err)
	}
	// A superadmin reads every definition.
	res, err = e.fragments.ScopedSearch(e.admin, in(some))
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("superadmin some = %+v, %v; want the fragment of the definition", res, err)
	}
}

func TestDefinitionSearchByLabelsFindsTheLabelledDefinitions(t *testing.T) {
	e := newEnv(t)
	tagged := e.publicFragment(t, "tagged", `{}`)
	e.publicFragment(t, "plain", `{}`)
	e.label(t, string(appconfig.DefinitionType()), tagged.DefinitionID.UUID())
	res, err := e.defs.GlobalSearch(e.admin, appconfig.DefinitionSearchInput{Filter: appconfig.DefinitionFilter{Labels: withLabel()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != tagged.DefinitionID {
		t.Fatalf("definitions = %+v, want only the labelled definition", res.Items)
	}
}

func TestAllowListSearchByLabelsFindsTheLabelledItems(t *testing.T) {
	e := newEnv(t)
	tagged, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "tagged"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := e.defs.Create(e.admin, appconfig.DefinitionCreateInput{Name: "plain"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: tagged.ID, ScopeType: appconfig.ScopePublic})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.allow.Create(e.admin, appconfig.AllowListItemCreateInput{DefinitionID: plain.ID, ScopeType: appconfig.ScopePublic}); err != nil {
		t.Fatal(err)
	}
	e.label(t, string(appconfig.AllowListItemType()), item.ID.UUID())
	res, err := e.allow.GlobalSearch(e.admin, appconfig.AllowListItemSearchInput{Filter: appconfig.AllowListItemFilter{Labels: withLabel()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != item.ID {
		t.Fatalf("items = %+v, want only the labelled item", res.Items)
	}
}
