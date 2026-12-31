package deploymentrevisionpresetstore_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	deploymentrevisionpresetstore "github.com/lablup/backend.ai/internal/store/api/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func createInput(f fixture, name string) deploymentrevisionpreset.CreateInput {
	return deploymentrevisionpreset.CreateInput{
		RuntimeVariantID: f.variant, Name: name, ImageID: f.image,
		Slots:  []deploymentrevisionpreset.Slot{{Name: "cpu", Quantity: "4"}, {Name: "mem", Quantity: "8.5"}},
		Values: []deploymentrevisionpreset.Value{{RuntimeVariantPresetID: f.str, Value: "x"}, {RuntimeVariantPresetID: f.number, Value: "3"}},
	}
}

func nameIs(s string) deploymentrevisionpreset.Filter {
	return deploymentrevisionpreset.Filter{Name: &query.StringFilter{Equals: &s}}
}

// An admin creates a preset, and an ordinary user reads it in the public search.
func TestAdminCreatesAndUserReadsPublicSearch(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v1")
	created, err := e.store.Create(e.admin, createInput(f, "small"))
	if err != nil {
		t.Fatal(err)
	}
	if created.Rank != deploymentrevisionpreset.RankStep || len(created.Slots) != 2 || len(created.Values) != 2 {
		t.Fatalf("created = %+v", created)
	}
	if created.ClusterMode != deploymentrevisionpreset.ClusterSingleNode || created.Defaults.Strategy != deploymentrevisionpreset.StrategyRolling || created.Defaults.ReplicaCount != 1 {
		t.Fatalf("defaults = %+v", created)
	}
	res, err := e.store.PublicSearch(e.reader, deploymentrevisionpreset.SearchInput{Filter: nameIs("small")})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != created.ID || len(res.Items[0].Slots) != 2 || len(res.Items[0].Values) != 2 {
		t.Fatalf("PublicSearch by a reader = %+v, %v", res, err)
	}
	if _, err := e.store.PublicSearch(e.user, deploymentrevisionpreset.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("PublicSearch by a user with no role = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, deploymentrevisionpreset.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.Create(e.user, createInput(f, "denied")); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
}

func TestRankStepsAndNameConflict(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v2")
	first, err := e.store.Create(e.admin, createInput(f, "a"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.store.Create(e.admin, createInput(f, "b"))
	if err != nil {
		t.Fatal(err)
	}
	if second.Rank != first.Rank+deploymentrevisionpreset.RankStep {
		t.Fatalf("ranks = %d, %d", first.Rank, second.Rank)
	}
	if _, err := e.store.Create(e.admin, createInput(f, "a")); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
}

func TestCreateChecksValuesAndSlots(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v3")
	in := createInput(f, "bad-value")
	in.Values = []deploymentrevisionpreset.Value{{RuntimeVariantPresetID: f.number, Value: "many"}}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an int value that is text = %v, want InvalidInput", err)
	}
	other := e.seed(t, "v3-other")
	in = createInput(f, "foreign-value")
	in.Values = []deploymentrevisionpreset.Value{{RuntimeVariantPresetID: other.str, Value: "x"}}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a value of another runtime variant = %v, want InvalidInput", err)
	}
	in = createInput(f, "bad-slot")
	in.Slots = []deploymentrevisionpreset.Slot{{Name: "no-such-slot", Quantity: "1"}}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an unknown slot = %v, want InvalidInput", err)
	}
}

// The strategy is checked with the rules of a deployment strategy.
func TestCreateChecksTheStrategy(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v7")
	in := createInput(f, "bad-strategy")
	in.Defaults.Strategy = ptr("all-at-once")
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an unknown strategy = %v, want InvalidInput", err)
	}
}

func TestUpdateReplacesChildrenAndPurgeDeletes(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v4")
	created, err := e.store.Create(e.admin, createInput(f, "u"))
	if err != nil {
		t.Fatal(err)
	}
	desc := "updated"
	updated, err := e.store.Update(e.admin, created.ID, deploymentrevisionpreset.UpdateInput{
		Description: patch.Set(desc),
		Slots:       []deploymentrevisionpreset.Slot{{Name: "cpu", Quantity: "2"}},
		Values:      []deploymentrevisionpreset.Value{},
		Defaults:    deploymentrevisionpreset.UpdateDefaults{ReplicaCount: ptr(int32(2))},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Description == nil || *updated.Description != desc || len(updated.Slots) != 1 || len(updated.Values) != 0 ||
		updated.Defaults.ReplicaCount != 2 || updated.Defaults.IngressFrontends != nil {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.store.Update(e.admin, created.ID, deploymentrevisionpreset.UpdateInput{
		Defaults: deploymentrevisionpreset.UpdateDefaults{Strategy: ptr("canary"), StrategySettings: []byte(`{"step_weight": 500}`)},
	}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a canary weight over 100 = %v, want InvalidInput", err)
	}
	purged, err := e.store.Purge(e.admin, created.ID)
	if err != nil || purged.ID != created.ID {
		t.Fatalf("Purge = %+v, %v", purged, err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
	var slots int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM deployment_revision_preset_resource_slots WHERE deployment_revision_preset_id = $1`, created.ID.UUID()).Scan(&slots); err != nil || slots != 0 {
		t.Fatalf("slots after the purge: %d, %v", slots, err)
	}
}

// The ingress frontends of a preset keep null, an empty list and a list apart.
func TestThePresetKeepsItsIngressFrontends(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v8")
	var group uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = 'public'`).Scan(&group); err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[ingressgatewaygroupentity.Kind](group)
	list := []deploymentrevisionpreset.IngressFrontend{{GroupID: id}, {GroupID: id, TargetPort: ptr(int32(8000))}}
	for name, c := range map[string][]deploymentrevisionpreset.IngressFrontend{"null": nil, "empty": {}, "list": list} {
		in := createInput(f, "frontends-"+name)
		in.Defaults.IngressFrontends = c
		created, err := e.store.Create(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		read, err := e.store.Get(e.admin, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		found, err := e.store.PublicSearch(e.reader, deploymentrevisionpreset.SearchInput{Filter: nameIs("frontends-" + name)})
		if err != nil || len(found.Items) != 1 {
			t.Fatalf("%s: search = %+v, %v", name, found, err)
		}
		for of, got := range map[string][]deploymentrevisionpreset.IngressFrontend{
			"created": created.Defaults.IngressFrontends, "read": read.Defaults.IngressFrontends,
			"search": found.Items[0].Defaults.IngressFrontends,
		} {
			if !reflect.DeepEqual(got, c) {
				t.Errorf("%s %s: frontends = %#v, want %#v", name, of, got, c)
			}
		}
	}

	created, err := e.store.Create(e.admin, createInput(f, "frontends-update"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		set  patch.Value[[]deploymentrevisionpreset.IngressFrontend]
		want []deploymentrevisionpreset.IngressFrontend
	}{
		{"set", patch.Set(list), list},
		{"left out", patch.Value[[]deploymentrevisionpreset.IngressFrontend]{}, list},
		{"emptied", patch.Set([]deploymentrevisionpreset.IngressFrontend{}), []deploymentrevisionpreset.IngressFrontend{}},
		{"cleared", patch.Null[[]deploymentrevisionpreset.IngressFrontend](), nil},
	} {
		got, err := e.store.Update(e.admin, created.ID, deploymentrevisionpreset.UpdateInput{
			Description: patch.Set(c.name), Defaults: deploymentrevisionpreset.UpdateDefaults{IngressFrontends: c.set}})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Defaults.IngressFrontends, c.want) {
			t.Errorf("%s: frontends = %#v, want %#v", c.name, got.Defaults.IngressFrontends, c.want)
		}
	}

	missing := createInput(f, "frontends-missing")
	missing.Defaults.IngressFrontends = []deploymentrevisionpreset.IngressFrontend{{GroupID: entity.NewID[ingressgatewaygroupentity.Kind](uuid.Must(uuid.NewV7()))}}
	missing.Defaults.IngressFrontends = append([]deploymentrevisionpreset.IngressFrontend{{GroupID: id}}, missing.Defaults.IngressFrontends...)
	_, err = e.store.Create(e.admin, missing)
	var fields entityext.FieldErrors
	if !errors.Is(err, errcode.InvalidInput) || !errors.As(err, &fields) || fields[0].Path != "deployment_defaults.ingress_frontends[1]" {
		t.Fatalf("a group that does not exist = %+v, %v", fields, err)
	}
}

func ptr[T any](v T) *T { return &v }

// The presets a model card fits are those whose every slot meets the least quantity of the card.
func TestAvailableSearchMeetsTheRequirements(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v5")
	small, err := e.store.Create(e.admin, createInput(f, "small"))
	if err != nil {
		t.Fatal(err)
	}
	big := createInput(f, "big")
	big.Slots = []deploymentrevisionpreset.Slot{{Name: "cpu", Quantity: "16"}, {Name: "mem", Quantity: "64"}}
	bigPreset, err := e.store.Create(e.admin, big)
	if err != nil {
		t.Fatal(err)
	}
	card := seedModelCard(t, e, "card-v5", map[string]string{"cpu": "8", "mem": "32"})
	res, err := e.store.AvailableSearch(e.admin, card, deploymentrevisionpreset.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != bigPreset.ID {
		t.Fatalf("available = %+v, want only %s (not %s)", res.Items, bigPreset.ID, small.ID)
	}
	free := seedModelCard(t, e, "card-v5-free", nil)
	res, err = e.store.AvailableSearch(e.admin, free, deploymentrevisionpreset.SearchInput{})
	if err != nil || res.Total < 2 {
		t.Fatalf("a card with no requirement = %+v, %v, want every preset", res, err)
	}
}

// seedModelCard inserts a model card of a model-store project with the least quantities.
func seedModelCard(t *testing.T, e *env, name string, requirements map[string]string) entity.ModelCardID {
	t.Helper()
	ctx := t.Context()
	var domain, project, folder, card uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "d-"+name).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('p', 0, 0, 0) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO projects (name, domain_id, type, resource_policy, total_resource_slots, allowed_vfolder_hosts)
		VALUES ($1, $2, 'model-store', 'p', '{}', '{}') RETURNING id`, "p-"+name, domain).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('folder', $1, '/mnt/folder', 'user:x', 'model', false, 'rw', 'ready') RETURNING id`, project).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO model_cards (name, project_id, vfolder_id, access_level) VALUES ($1, $2, $3, 'internal') RETURNING id`, name, project, folder).Scan(&card); err != nil {
		t.Fatal(err)
	}
	for slot, quantity := range requirements {
		if _, err := e.pool.Exec(ctx, `INSERT INTO model_card_resource_requirements (model_card_id, resource_slot_type_id, min_quantity)
			SELECT $1, id, $3::numeric FROM resource_slot_types WHERE slot_name = $2`, card, slot, quantity); err != nil {
			t.Fatal(err)
		}
	}
	return entity.NewID[entity.ModelCardKind](card)
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := deploymentrevisionpresetstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// The model card READ is a reference of the available search: a user who may read the public
// scope and not the card is refused, and one who may read both reads the presets.
func TestAvailableSearchNeedsTheReadOfTheModelCard(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v8")
	preset, err := e.store.Create(e.admin, createInput(f, "small"))
	if err != nil {
		t.Fatal(err)
	}
	card := seedModelCard(t, e, "card-ref", nil)
	publicRead := map[entity.RuntimeID]rbac.Permission{e.public: rbac.PermissionRead}
	in := deploymentrevisionpreset.SearchInput{Filter: nameIs("small")}

	refused := e.withReader(t, grants{governed: publicRead})
	if _, err := refused.store.AvailableSearch(e.user, card, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a user with no READ of the card = %v, want Forbidden", err)
	}
	allowed := e.withReader(t, grants{governed: publicRead, owned: map[entity.RuntimeID]rbac.Permission{card.Runtime(): rbac.PermissionRead}})
	res, err := allowed.store.AvailableSearch(e.user, card, in)
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != preset.ID {
		t.Fatalf("a user with the READ of the card = %+v, %v, want the preset", res, err)
	}
}

// With no order the available presets come by rank ascending.
func TestAvailableSearchOrdersByRankByDefault(t *testing.T) {
	e := newEnv(t)
	f := e.seed(t, "v6")
	for _, name := range []string{"z", "y", "x"} {
		if _, err := e.store.Create(e.admin, createInput(f, name)); err != nil {
			t.Fatal(err)
		}
	}
	card := seedModelCard(t, e, "card-rank", nil)
	res, err := e.store.AvailableSearch(e.admin, card, deploymentrevisionpreset.SearchInput{Filter: deploymentrevisionpreset.Filter{RuntimeVariantID: &query.UUIDFilter{Equals: ptr(f.variant.UUID())}}})
	if err != nil || len(res.Items) != 3 {
		t.Fatalf("available = %+v, %v", res, err)
	}
	for i := 1; i < len(res.Items); i++ {
		if res.Items[i-1].Rank >= res.Items[i].Rank {
			t.Fatalf("ranks are not ascending: %+v", res.Items)
		}
	}
}
