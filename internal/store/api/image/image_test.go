package imagestore_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	imagestore "github.com/lablup/backend.ai/internal/store/api/image"
	"github.com/lablup/backend.ai/internal/store/api/image/imagestoretest"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const scanned = `{"ai.backend.service-ports":"jupyter:http:8080","ai.backend.accelerators":"cuda"}`

func newEnv(t *testing.T) *imagestoretest.Env {
	t.Helper()
	return imagestoretest.New(t, dbtest.New(t))
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Kind != kind {
		t.Fatalf("err = %v, want kind %v", err, kind)
	}
}

func overrides(list ...image.LabelOverride) patch.Value[[]image.LabelOverride] {
	return patch.Set(list)
}

func TestUpdateKeepsTheScannedLabelsAndChangesTheOverrides(t *testing.T) {
	e := newEnv(t)
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)

	got, err := e.Store.Update(e.Admin, id, image.UpdateInput{LabelOverrides: overrides(
		image.LabelOverride{Key: image.LabelServicePorts, Value: new("jupyter:http:8081")},
		image.LabelOverride{Key: image.LabelAccelerators, Value: new("rocm")},
	)})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"rocm"}; !slices.Equal(got.Accelerators, want) {
		t.Errorf("accelerators = %v, want %v", got.Accelerators, want)
	}

	// A scan rewrites the labels it read and leaves the labels an administrator set.
	if _, err := e.Pool.Exec(t.Context(), `UPDATE images SET labels = '{"ai.backend.service-ports":"jupyter:http:9090"}'::json WHERE id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	got, err = e.Store.Get(e.Admin, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Labels) != 1 || got.Labels[0].Value != "jupyter:http:9090" {
		t.Errorf("labels = %+v, want the scanned port", got.Labels)
	}
	var port string
	for _, o := range got.LabelOverrides {
		if o.Key == image.LabelServicePorts && o.Value != nil {
			port = *o.Value
		}
	}
	if port != "jupyter:http:8081" {
		t.Errorf("label overrides = %+v, want the changed port 8081", got.LabelOverrides)
	}
}

func TestUpdateRejectsAnInvalidServicePortsLabel(t *testing.T) {
	e := newEnv(t)
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)
	_, err := e.Store.Update(e.Admin, id, image.UpdateInput{LabelOverrides: overrides(
		image.LabelOverride{Key: image.LabelServicePorts, Value: new("jupyter:http:2200")},
	)})
	wantKind(t, err, errcode.InvalidInput)
}

func TestUpdateReplacesTheResourceLimits(t *testing.T) {
	e := newEnv(t)
	if _, err := e.Pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)

	got, err := e.Store.Update(e.Admin, id, image.UpdateInput{ResourceLimits: patch.Set([]image.ResourceLimit{{SlotName: "cpu", Min: new("1"), Max: new("4.5")}})})
	if err != nil {
		t.Fatal(err)
	}
	want := []image.ResourceLimit{{SlotName: "cpu", Min: new("1"), Max: new("4.5")}}
	if len(got.ResourceLimits) != 1 || got.ResourceLimits[0].SlotName != "cpu" ||
		*got.ResourceLimits[0].Min != *want[0].Min || *got.ResourceLimits[0].Max != *want[0].Max {
		t.Errorf("resource limits = %+v, want %+v", got.ResourceLimits, want)
	}
	got, err = e.Store.Update(e.Admin, id, image.UpdateInput{ResourceLimits: patch.Set([]image.ResourceLimit{})})
	if err != nil || len(got.ResourceLimits) != 0 {
		t.Errorf("an empty list = %+v, %v, want no limit", got.ResourceLimits, err)
	}
	_, err = e.Store.Update(e.Admin, id, image.UpdateInput{ResourceLimits: patch.Set([]image.ResourceLimit{{SlotName: "nope", Min: new("1")}})})
	wantKind(t, err, errcode.InvalidInput)
}

func TestTheLifetimeFollowsSoftDeleteRestoreAndPurge(t *testing.T) {
	e := newEnv(t)
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)

	if _, err := e.Store.Purge(e.Admin, id); err == nil {
		t.Fatal("a purge of a ready image is accepted")
	}
	d, err := e.Store.SoftDelete(e.Admin, id)
	if err != nil || d.State != lifecycle.StateDeleted {
		t.Fatalf("SoftDelete = %+v, %v", d, err)
	}
	r, err := e.Store.Restore(e.Admin, id)
	if err != nil || r.State != lifecycle.StateReady {
		t.Fatalf("Restore = %+v, %v", r, err)
	}
	if _, err := e.Store.SoftDelete(e.Admin, id); err != nil {
		t.Fatal(err)
	}
	p, err := e.Store.Purge(e.Admin, id)
	if err != nil || p.DesiredState != lifecycle.DesiredPurged {
		t.Fatalf("Purge = %+v, %v", p, err)
	}
	_, err = e.Store.Update(e.Admin, id, image.UpdateInput{Type: patch.Set(image.TypeService)})
	wantKind(t, err, errcode.Conflict)
	_, err = e.Store.Restore(e.Admin, id)
	wantKind(t, err, errcode.Conflict)
}

func TestRestoreNeedsAReadyNamespace(t *testing.T) {
	e := newEnv(t)
	ns := e.Namespace(t, "reg")
	id := e.Image(t, ns, "python", scanned)
	if _, err := e.Store.SoftDelete(e.Admin, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(t.Context(), `UPDATE container_registry_namespaces SET state = 'purging', desired_state = 'purged' WHERE id = $1`, ns.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err := e.Store.Restore(e.Admin, id)
	wantKind(t, err, errcode.Conflict)
}

func TestAnUpdateByAUserWithoutPermissionIsForbidden(t *testing.T) {
	e := newEnv(t)
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)
	_, err := e.Store.Update(e.User, id, image.UpdateInput{Type: patch.Set(image.TypeService)})
	wantKind(t, err, errcode.Forbidden)
}

func TestGlobalSearchReturnsTheReadyImagesUnlessAStateIsNamed(t *testing.T) {
	e := newEnv(t)
	ns := e.Namespace(t, "reg")
	a := e.Image(t, ns, "a", scanned)
	b := e.Image(t, ns, "b", scanned)
	if _, err := e.Store.SoftDelete(e.Admin, b); err != nil {
		t.Fatal(err)
	}

	res, err := e.Store.GlobalSearch(e.Admin, image.SearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].ID != a {
		t.Fatalf("default search = %+v, %v, want only the ready image", res, err)
	}
	deleted := lifecycle.StateDeleted
	res, err = e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{State: &query.EnumFilter[lifecycle.State]{Equals: &deleted}}})
	if err != nil || res.Total != 1 || res.Items[0].ID != b {
		t.Fatalf("deleted search = %+v, %v, want the deleted image", res, err)
	}
	agg, err := e.Store.GlobalAggregate(e.Admin, image.AggregateInput{GroupBy: []query.Group[image.GroupField]{{Field: image.GroupState}}})
	if err != nil || agg.Total.Count != 1 {
		t.Fatalf("aggregate = %+v, %v, want the ready image counted", agg, err)
	}
}

func TestSearchByLabelsAndAliases(t *testing.T) {
	e := newEnv(t)
	ns := e.Namespace(t, "reg")
	a := e.Image(t, ns, "a", scanned)
	e.Image(t, ns, "b", `{}`)
	if _, err := e.Store.AddAlias(e.Admin, image.AddAliasInput{ImageID: a, Alias: "py"}); err != nil {
		t.Fatal(err)
	}
	res, err := e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{Aliases: &image.AliasRelationFilter{Some: &image.AliasFilter{Alias: &query.StringFilter{Equals: new("py")}}}}})
	if err != nil || res.Total != 1 || res.Items[0].ID != a {
		t.Fatalf("alias search = %+v, %v", res, err)
	}
	res, err = e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{Aliases: &image.AliasRelationFilter{Exists: new(false)}}})
	if err != nil || res.Total != 1 || res.Items[0].ID == a {
		t.Fatalf("no alias search = %+v, %v", res, err)
	}
	_, err = e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{Aliases: &image.AliasRelationFilter{Some: &image.AliasFilter{}}}})
	wantKind(t, err, errcode.InvalidInput)
}

func TestAliases(t *testing.T) {
	e := newEnv(t)
	ns := e.Namespace(t, "reg")
	a := e.Image(t, ns, "a", scanned)
	b := e.Image(t, ns, "b", scanned)

	added, err := e.Store.AddAlias(e.Admin, image.AddAliasInput{ImageID: a, Alias: "py"})
	if err != nil || added.ImageID != a || added.Alias != "py" {
		t.Fatalf("AddAlias = %+v, %v", added, err)
	}
	_, err = e.Store.AddAlias(e.Admin, image.AddAliasInput{ImageID: b, Alias: "py"})
	wantKind(t, err, errcode.Conflict)
	_, err = e.Store.AddAlias(e.User, image.AddAliasInput{ImageID: b, Alias: "other"})
	wantKind(t, err, errcode.Forbidden)

	res, err := e.Store.ListAliases(e.Admin, image.AliasListInput{Images: []entity.ImageID{a, b}})
	if err != nil || len(res.Successes) != 2 {
		t.Fatalf("ListAliases = %+v, %v", res, err)
	}
	if got := res.Successes[0].Page; got.Total != 1 || got.Items[0].Alias != "py" {
		t.Errorf("aliases of a = %+v", got)
	}
	if got := res.Successes[1].Page; got.Total != 0 || len(got.Items) != 0 {
		t.Errorf("aliases of b = %+v, want none", got)
	}
	removed, err := e.Store.RemoveAlias(e.Admin, added.ID)
	if err != nil || removed.Alias != "py" || removed.ImageID != a {
		t.Fatalf("RemoveAlias = %+v, %v", removed, err)
	}
	_, err = e.Store.RemoveAlias(e.Admin, added.ID)
	wantKind(t, err, errcode.NotFound)
}

// readerOf gives each scope of its map the bits it names, and no entity any.
type readerOf struct {
	governed map[entity.RuntimeID]rbac.Permission
}

func (r readerOf) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := map[entity.RuntimeID]rbac.Permission{}
	for _, id := range ids {
		out[id] = 0
	}
	return out, nil
}

func (r readerOf) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := map[entity.RuntimeID]rbac.Permission{}
	for _, s := range q.Scopes {
		out[s] = r.governed[s]
	}
	return out, nil
}

func TestImagesOfSeveralNamespacesShowOnlyTheReadableOnes(t *testing.T) {
	pool := dbtest.New(t)
	plain := imagestoretest.New(t, pool)
	readable, hidden := plain.Namespace(t, "readable"), plain.Namespace(t, "hidden")
	a := plain.Image(t, readable, "a", scanned)
	plain.Image(t, hidden, "b", scanned)

	e := imagestoretest.NewWithReader(t, pool, readerOf{governed: map[entity.RuntimeID]rbac.Permission{readable.Runtime(): rbac.PermissionRead}})
	lists, err := e.Store.ListUnderNamespaces(e.User, image.NamespaceListInput{Namespaces: []entity.ContainerRegistryNamespaceID{readable, hidden}})
	if err != nil {
		t.Fatal(err)
	}
	if len(lists) != 2 || lists[0].NamespaceID != readable || lists[1].NamespaceID != hidden {
		t.Fatalf("lists = %+v, want one per namespace in request order", lists)
	}
	if got := lists[0].Page; got.Total != 1 || got.Items[0].ID != a {
		t.Errorf("readable = %+v, want the image a", got)
	}
	if got := lists[1].Page; got.Total != 0 || len(got.Items) != 0 {
		t.Errorf("hidden = %+v, want none", got)
	}
	// A scoped search names the namespaces in the request, so a refusal fails the request.
	_, err = e.Store.ScopedSearch(e.User, []entity.ContainerRegistryNamespaceID{readable, hidden}, image.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
	res, err := e.Store.ScopedSearch(e.User, []entity.ContainerRegistryNamespaceID{readable}, image.SearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].ID != a {
		t.Fatalf("scoped search = %+v, %v", res, err)
	}
}

func TestScopedSearchOfAMissingNamespaceIsNotFound(t *testing.T) {
	e := newEnv(t)
	missing := entity.NewID[entity.ContainerRegistryNamespaceKind](uuid.Must(uuid.NewV7()))
	_, err := e.Store.ScopedSearch(e.Admin, []entity.ContainerRegistryNamespaceID{missing}, image.SearchInput{})
	wantKind(t, err, errcode.NotFound)
	// The permission check runs first: a user without it learns nothing of the namespace.
	_, err = e.Store.ScopedSearch(e.User, []entity.ContainerRegistryNamespaceID{missing}, image.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
}

func TestUpdateChangesTheTypeOfAReadyImage(t *testing.T) {
	e := newEnv(t)
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)
	got, err := e.Store.Update(e.Admin, id, image.UpdateInput{Type: patch.Set(image.TypeService)})
	if err != nil || got.Type != image.TypeService {
		t.Fatalf("Update = %+v, %v, want the type service", got, err)
	}
}

func TestRemovingAnAliasOfAnImageWithAPurgeRequestIsAConflict(t *testing.T) {
	e := newEnv(t)
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)
	added, err := e.Store.AddAlias(e.Admin, image.AddAliasInput{ImageID: id, Alias: "py"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.SoftDelete(e.Admin, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.Purge(e.Admin, id); err != nil {
		t.Fatal(err)
	}
	_, err = e.Store.RemoveAlias(e.Admin, added.ID)
	wantKind(t, err, errcode.Conflict)
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := imagestore.SpecOf(e.Store)
	searchtest.CheckOrderIndexes(t, e.Pool, spec, orders)
}

func TestSessionOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := imagestore.SessionSpecOf(e.Store)
	searchtest.CheckOrderIndexes(t, e.Pool, spec, orders)
}

func TestGlobalSearchFillsTheResourceLimits(t *testing.T) {
	e := newEnv(t)
	if _, err := e.Pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)
	_, err := e.Store.Update(e.Admin, id, image.UpdateInput{ResourceLimits: patch.Set([]image.ResourceLimit{{SlotName: "cpu", Min: new("1"), Max: new("4.5")}})})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.Store.GlobalSearch(e.Admin, image.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != id {
		t.Fatalf("search = %+v, %v", res, err)
	}
	if got := res.Items[0].ResourceLimits; len(got) != 1 || got[0].SlotName != "cpu" || *got[0].Max != "4.5" {
		t.Errorf("resource limits = %+v, want the cpu limit", got)
	}
}

// A bulk get answers each image as a get does, in the order of the ids.
func TestBulkGetReadsAsGetDoes(t *testing.T) {
	e := newEnv(t)
	if _, err := e.Pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	ns := e.Namespace(t, "reg")
	limited, plain := e.Image(t, ns, "limited", scanned), e.Image(t, ns, "plain", `{}`)
	_, err := e.Store.Update(e.Admin, limited, image.UpdateInput{ResourceLimits: patch.Set([]image.ResourceLimit{{SlotName: "cpu", Min: new("1"), Max: new("4.5")}})})
	if err != nil {
		t.Fatal(err)
	}
	missing := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	res, err := e.Store.BulkGet(e.Admin, []entity.ImageID{plain, missing, limited})
	if err != nil {
		t.Fatal(err)
	}
	var want []image.Image
	for _, id := range []entity.ImageID{plain, limited} {
		img, err := e.Store.Get(e.Admin, id)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, img)
	}
	require.Equal(t, want, res.Successes)
	if len(res.Failed) != 1 || res.Failed[0].ID != missing {
		t.Fatalf("failed = %+v, want the missing image", res.Failed)
	}
	wantKind(t, res.Failed[0].Err, errcode.NotFound)
}

func TestNotConditionsMatchTheNullColumns(t *testing.T) {
	e := newEnv(t)
	ns := e.Namespace(t, "reg")
	tagged := e.Image(t, ns, "tagged", scanned)
	untagged := e.Image(t, ns, "untagged", scanned)
	if _, err := e.Pool.Exec(t.Context(), `UPDATE images SET tag = NULL, creator_id = NULL WHERE id = $1`, untagged.UUID()); err != nil {
		t.Fatal(err)
	}
	other := "other"
	res, err := e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{Tag: &query.StringFilter{NotEquals: &other}}})
	if err != nil || res.Total != 2 {
		t.Fatalf("tag notEquals = %+v, %v, want both images, the NULL tag included", res, err)
	}
	latest := "latest"
	res, err = e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{Tag: &query.StringFilter{NotEquals: &latest}}})
	if err != nil || res.Total != 1 || res.Items[0].ID != untagged {
		t.Fatalf("tag notEquals latest = %+v, %v, want the untagged image", res, err)
	}
	var creator uuid.UUID
	err = e.Pool.QueryRow(t.Context(), `WITH d AS (INSERT INTO domains (name, state) VALUES ('d-creator', 'ready') RETURNING id),
		up AS (INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
			VALUES ('p-creator', 0, 0, 0, 0) RETURNING name),
		rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id),
		u AS (INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
			SELECT 'creator', 'creator@example.com', d.id, 'user', up.name, false, rp.id, sp.id FROM d, up, rp, sp RETURNING id)
		UPDATE images SET creator_id = (SELECT id FROM u) WHERE id = $1 RETURNING creator_id`, tagged.UUID()).Scan(&creator)
	if err != nil {
		t.Fatal(err)
	}
	someone := uuid.Must(uuid.NewV7())
	res, err = e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{CreatorID: &query.UUIDFilter{NotEquals: &someone}}})
	if err != nil || res.Total != 2 {
		t.Fatalf("creator notEquals = %+v, %v, want both images, the NULL creator included", res, err)
	}
	res, err = e.Store.GlobalSearch(e.Admin, image.SearchInput{Filter: image.Filter{CreatorID: &query.UUIDFilter{NotEquals: &creator}}})
	if err != nil || res.Total != 1 || res.Items[0].ID != untagged {
		t.Fatalf("creator notEquals the creator = %+v, %v, want the image with no creator", res, err)
	}
}

// runningSession makes a session of the project with a kernel group of the image. The foreign keys are off
// while the rows are inserted.
func runningSession(t *testing.T, e *imagestoretest.Env, id entity.ImageID, project uuid.UUID) entity.SessionID {
	t.Helper()
	sid, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		for _, st := range []struct {
			sql  string
			args []any
		}{
			{`SET LOCAL session_replication_role = replica`, nil},
			{`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			  VALUES ($1, 's-'||$1::uuid::text, 'interactive', 0, 1, $2, $3, 'running', 'strict', '{}', 'running', now(), now())`, []any{sid, uuid.Must(uuid.NewV7()), project}},
			{`INSERT INTO kernel_groups (id, session_id, image_id, role, replica_count) VALUES ($1, $2, $3, 'main', 1)`, []any{group, sid, id.UUID()}},
		} {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.SessionKind](sid)
}

// insertUser makes a user of a new domain.
func insertUser(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	var domainID uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := pool.QueryRow(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

// provision gives the entity its permission graph node. The scopes own and govern it.
func provision(t *testing.T, pool *pgxpool.Pool, id entity.RuntimeID, scopes ...entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionIn(t.Context(), tx, id, scopes); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// grantRead gives the user a role of the scope that holds READ on images and sessions.
func grantRead(t *testing.T, pool *pgxpool.Pool, user entity.UserID, scope entity.RuntimeID) {
	t.Helper()
	var role uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(scope.Type), scope.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, subject := range []entity.Type{image.EntityType(), session.Type()} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, string(subject), int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

func userOf(user entity.UserID) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: user, Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestListSessionsFollowsTheReadOfTheImageAndOfEachSession(t *testing.T) {
	pool := dbtest.New(t)
	e := imagestoretest.New(t, pool)
	ns := e.Namespace(t, "reg")
	id := e.Image(t, ns, "python", scanned)
	other := e.Image(t, ns, "ruby", scanned)
	provision(t, pool, ns.Runtime())
	provision(t, pool, id.Runtime(), ns.Runtime())

	projectOf := func() entity.RuntimeID {
		p := entity.RuntimeID{Type: entity.ProjectKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
		provision(t, pool, p)
		return p
	}
	readableProject, hiddenProject := projectOf(), projectOf()
	visible := runningSession(t, e, id, readableProject.UUID)
	alsoVisible := runningSession(t, e, id, readableProject.UUID)
	hidden := runningSession(t, e, id, hiddenProject.UUID)
	runningSession(t, e, other, readableProject.UUID)
	provision(t, pool, visible.Runtime(), readableProject)
	provision(t, pool, hidden.Runtime(), hiddenProject)
	provision(t, pool, alsoVisible.Runtime(), readableProject)

	// A superadmin reads every session of the image, and only those.
	res, err := e.Store.ListSessions(e.Admin, id, session.SearchInput{})
	if err != nil || len(res.Items) != 3 || res.Total != 3 {
		t.Fatalf("superadmin ListSessions = %+v, %v; want the three sessions of the image", res, err)
	}

	// Without the READ of the image the list is Forbidden.
	user := insertUser(t, pool, "image-sessions-reader")
	_, err = e.Store.ListSessions(userOf(user), id, session.SearchInput{})
	wantKind(t, err, errcode.Forbidden)

	// With the READ of the image in its namespace and of the sessions of one project only the
	// sessions of that project are listed.
	grantRead(t, pool, user, ns.Runtime())
	grantRead(t, pool, user, readableProject)
	// No statement reads the sessions of the image but the ones with the permission condition.
	tracer := &kernelGroupReads{}
	cfg := pool.Config().Copy()
	cfg.ConnConfig.Tracer = tracer
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	store := imagestoretest.New(t, traced).Store

	limit := 1
	var listed []entity.SessionID
	for offset := 0; offset < 2; offset++ {
		res, err = store.ListSessions(userOf(user), id, session.SearchInput{Page: query.Page{Limit: &limit, Offset: &offset}})
		if err != nil || len(res.Items) != 1 || res.Total != 2 || res.HasNext != (offset == 0) {
			t.Fatalf("page %d of the readable sessions = %+v, %v", offset, res, err)
		}
		listed = append(listed, res.Items[0].ID)
	}
	if !slices.Contains(listed, visible) || !slices.Contains(listed, alsoVisible) {
		t.Fatalf("listed %v; want %v and %v and not %v", listed, visible, alsoVisible, hidden)
	}
	if len(tracer.sent) == 0 {
		t.Fatal("no statement read the sessions of the image")
	}
	for _, sql := range tracer.sent {
		if !strings.Contains(sql, "entity_memberships") {
			t.Errorf("sessions are read without the permission condition: %s", sql)
		}
	}
}

// kernelGroupReads keeps the statements that read the kernel groups, which relate the sessions
// to an image. The test reads one page at a time, on one goroutine.
type kernelGroupReads struct{ sent []string }

func (r *kernelGroupReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "kernel_groups") {
		r.sent = append(r.sent, d.SQL)
	}
	return ctx
}

func (*kernelGroupReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// ownerOf gives each entity of its map the bits it names, and no scope any.
type ownerOf struct {
	owned map[entity.RuntimeID]rbac.Permission
}

func (r ownerOf) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := map[entity.RuntimeID]rbac.Permission{}
	for _, id := range ids {
		out[id] = r.owned[id]
	}
	return out, nil
}

func (r ownerOf) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := map[entity.RuntimeID]rbac.Permission{}
	for _, s := range q.Scopes {
		out[s] = 0
	}
	return out, nil
}

// projectIn makes a project in the domain, and a domain when domain is the zero value.
func projectIn(t *testing.T, e *imagestoretest.Env, domain uuid.UUID, name string) (entity.ProjectID, uuid.UUID) {
	t.Helper()
	if domain == uuid.Nil {
		if err := e.Pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "d-"+name).Scan(&domain); err != nil {
			t.Fatal(err)
		}
	}
	policy := "pp-" + name
	if _, err := e.Pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.Pool.QueryRow(t.Context(), `INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ($1, '{}', '{}', $2, 'general', $3) RETURNING id`, name, policy, domain).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ProjectKind](id), domain
}

// private makes a namespace that is not public.
func private(t *testing.T, e *imagestoretest.Env, name string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	ns := e.Namespace(t, name)
	if _, err := e.Pool.Exec(t.Context(), `UPDATE container_registry_namespaces SET is_global = false WHERE id = $1`, ns.UUID()); err != nil {
		t.Fatal(err)
	}
	return ns
}

func TestSearchOfProjectReturnsThePublicProjectAndDomainImagesOnly(t *testing.T) {
	pool := dbtest.New(t)
	plain := imagestoretest.New(t, pool)
	project, domain := projectIn(t, plain, uuid.Nil, "mine")
	other, _ := projectIn(t, plain, uuid.Nil, "other")
	sibling, _ := projectIn(t, plain, domain, "sibling")

	public := plain.Namespace(t, "public")
	ofProject, ofDomain := private(t, plain, "of-project"), private(t, plain, "of-domain")
	ofOther, ofElse := private(t, plain, "of-other"), private(t, plain, "of-else")
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_container_registry_relations (project_id, namespace_id, is_default) VALUES ($1, $2, false), ($3, $4, false)`,
		project.UUID(), ofProject.UUID(), other.UUID(), ofOther.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO domain_container_registry_relations (domain_id, namespace_id) VALUES ($1, $2)`, domain, ofDomain.UUID()); err != nil {
		t.Fatal(err)
	}
	a := plain.Image(t, public, "a", scanned)
	b := plain.Image(t, ofProject, "b", scanned)
	c := plain.Image(t, ofDomain, "c", scanned)
	plain.Image(t, ofOther, "d", scanned)
	plain.Image(t, ofElse, "e", scanned)

	e := imagestoretest.NewWithReader(t, pool, ownerOf{owned: map[entity.RuntimeID]rbac.Permission{project.Runtime(): rbac.PermissionRead, sibling.Runtime(): rbac.PermissionRead}})
	res, err := e.Store.SearchOfProject(e.User, project, image.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	var got []entity.ImageID
	for _, img := range res.Items {
		got = append(got, img.ID)
	}
	if res.Total != 3 || len(got) != 3 || !slices.Contains(got, a) || !slices.Contains(got, b) || !slices.Contains(got, c) {
		t.Errorf("images = %v (total %d), want the public, project and domain images a, b, c", got, res.Total)
	}
	// A project of the same domain sees the domain and public images, not the project's.
	res, err = e.Store.SearchOfProject(e.User, sibling, image.SearchInput{})
	if err != nil || res.Total != 2 {
		t.Errorf("sibling = %+v, %v, want the public and domain images", res, err)
	}
	// A project the caller may not read is refused, whatever its images are.
	_, err = e.Store.SearchOfProject(e.User, other, image.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
}

func TestSearchOfProjectShowsTheReadyAndOwnCustomizedImagesOnly(t *testing.T) {
	pool := dbtest.New(t)
	plain := imagestoretest.New(t, pool)
	project, _ := projectIn(t, plain, uuid.Nil, "custom")
	me, other := insertUser(t, pool, "me"), insertUser(t, pool, "other")
	ns := plain.Namespace(t, "public")
	shared := plain.Image(t, ns, "shared", scanned)
	mine := plain.Image(t, ns, "mine", scanned)
	theirs := plain.Image(t, ns, "theirs", scanned)
	gone := plain.Image(t, ns, "gone", scanned)
	if _, err := plain.Store.SoftDelete(plain.Admin, gone); err != nil {
		t.Fatal(err)
	}
	for img, creator := range map[entity.ImageID]entity.UserID{mine: me, theirs: other} {
		if _, err := pool.Exec(t.Context(), `UPDATE images SET customized = true, creator_id = $2 WHERE id = $1`, img.UUID(), creator.UUID()); err != nil {
			t.Fatal(err)
		}
	}

	e := imagestoretest.NewWithReader(t, pool, ownerOf{owned: map[entity.RuntimeID]rbac.Permission{project.Runtime(): rbac.PermissionRead}})
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: me, Role: rbac.User}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))

	res, err := e.Store.SearchOfProject(ctx, project, image.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	var got []entity.ImageID
	for _, img := range res.Items {
		got = append(got, img.ID)
	}
	if res.Total != 2 || !slices.Contains(got, shared) || !slices.Contains(got, mine) {
		t.Errorf("images = %v (total %d), want the ready shared image and the caller's customized image, not the deleted or another user's", got, res.Total)
	}
}

func TestSearchOfAMissingProjectHasNoProjectOrDomainImages(t *testing.T) {
	e := newEnv(t)
	public := e.Image(t, e.Namespace(t, "public"), "a", scanned)
	hidden := private(t, e, "hidden")
	e.Image(t, hidden, "b", scanned)
	missing := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	res, err := e.Store.SearchOfProject(e.Admin, missing, image.SearchInput{})
	if err != nil || res.Total != 1 || res.Items[0].ID != public {
		t.Errorf("missing project = %+v, %v, want the public image only", res, err)
	}
	_, err = e.Store.SearchOfProject(e.User, missing, image.SearchInput{})
	wantKind(t, err, errcode.Forbidden)
}

func TestReadsReturnTheEntrypointAndCmd(t *testing.T) {
	e := newEnv(t)
	id := e.Image(t, e.Namespace(t, "reg"), "python", scanned)
	check := func(entrypoint, cmd []string) {
		t.Helper()
		got, err := e.Store.Get(e.Admin, id)
		require.NoError(t, err)
		found, err := e.Store.GlobalSearch(e.Admin, image.SearchInput{})
		require.NoError(t, err)
		require.Len(t, found.Items, 1)
		for _, img := range []image.Image{got, found.Items[0]} {
			require.Equal(t, entrypoint, img.Entrypoint)
			require.Equal(t, cmd, img.Cmd)
		}
	}
	// A row no scan has written since the columns were added.
	check(nil, nil)

	_, err := e.Pool.Exec(t.Context(), `UPDATE images SET entrypoint = '{}', cmd = '{run,--all}' WHERE id = $1`, id.UUID())
	require.NoError(t, err)
	check([]string{}, []string{"run", "--all"})
}
