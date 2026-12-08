package domainstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
)

func TestCreateWritesTheDomainTheNodeAndThePresetRoles(t *testing.T) {
	e := newEnv(t)
	e.addPreset(t, "admin", map[string][]int16{"domain": {1, 2}, "project": {1}})

	d, err := e.store.Create(e.admin, domain.CreateInput{Name: "team", Description: new("the team")})
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "team" || d.Description == nil || *d.Description != "the team" || d.IsDefault ||
		d.DesiredState != lifecycle.NoRequest || d.State != lifecycle.StateReady || d.CreatedAt.IsZero() || !d.UpdatedAt.Equal(d.CreatedAt) {
		t.Errorf("domain = %+v", d)
	}
	if d.ID.UUID().Version() != 7 {
		t.Errorf("id version = %d, want 7", d.ID.UUID().Version())
	}

	st := e.stored(t, d.ID)
	if st.desired != "" || st.state != "ready" || st.deleted {
		t.Errorf("stored = %+v", st)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type = 'domain' AND entity_id = $1`, d.ID.UUID()); n != 1 {
		t.Errorf("graph nodes = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM roles WHERE scope_type = 'domain' AND scope_id = $1 AND status = 'active'`, d.ID.UUID()); n != 1 {
		t.Errorf("preset roles = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM permissions p JOIN roles r ON r.id = p.role_id WHERE r.scope_id = $1`, d.ID.UUID()); n != 3 {
		t.Errorf("role permissions = %d, want 3", n)
	}
	adminUser, _ := rbac.PrincipalFrom(e.admin)
	var from *string
	var to, actorType string
	var actorID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT from_state, to_state, actor_type, actor_id FROM transition_history WHERE target_id = $1 AND category = 'state'`, d.ID.UUID()).Scan(&from, &to, &actorType, &actorID); err != nil {
		t.Fatalf("a create records the first state: %v", err)
	}
	if from != nil || to != "ready" || actorType != "user" || actorID != adminUser.UserID.UUID() {
		t.Errorf("first state = %v -> %s by %s %s, want NULL -> ready by the creator", from, to, actorType, actorID)
	}
	if n := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1`, d.ID.UUID()); n != 1 {
		t.Errorf("a create writes the first state only, got %d rows", n)
	}

	got := e.audits(t)
	if len(got) != 1 || got[0].action != "create_domain" || got[0].result != audit.Succeeded ||
		len(got[0].targets) != 1 || got[0].targets[0] != "domain:"+d.ID.String() {
		t.Errorf("audit = %+v", got)
	}
}

func TestCreateWithoutDescriptionStoresNull(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "plain")
	if d.Description != nil {
		t.Errorf("description = %q, want nil", *d.Description)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	e.create(t, "taken")
	baseRoles := e.count(t, `SELECT count(*) FROM virtual_entities`)

	cases := []struct {
		name  string
		input domain.CreateInput
		code  string
	}{
		{"name in use", domain.CreateInput{Name: "taken"}, "domain_create_conflict"},
		{"description of 513 characters", domain.CreateInput{Name: "long", Description: ptr(strings.Repeat("a", 513))}, "domain_create_bad-request"},
		{"NUL in the description", domain.CreateInput{Name: "nul", Description: ptr("a\x00b")}, "domain_create_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.store.Create(e.admin, c.input)
			wantCode(t, err, c.code)
		})
	}
	if n := e.count(t, `SELECT count(*) FROM domains`); n != 1 {
		t.Errorf("domains = %d, want 1: a failed create writes nothing", n)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities`); n != baseRoles {
		t.Errorf("graph nodes = %d, want %d", n, baseRoles)
	}
	// The failures are audited, and the audit rows commit although the writes do not.
	rows := e.audits(t)
	if len(rows) != 4 {
		t.Fatalf("audit rows = %d, want 4", len(rows))
	}
	for _, r := range rows[1:] {
		if r.result != audit.Failed || r.err == "" || len(r.targets) != 0 {
			t.Errorf("failed create audit = %+v", r)
		}
	}
}

func TestCreateIsForTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	_, err := e.store.Create(e.user, domain.CreateInput{Name: "x"})
	wantCode(t, err, "domain_create_forbidden")
	if n := e.count(t, `SELECT count(*) FROM domains`); n != 0 {
		t.Errorf("domains = %d", n)
	}
	rows := e.audits(t)
	if len(rows) != 1 || rows[0].result != audit.Refused {
		t.Errorf("audit = %+v, want one refusal", rows)
	}

	_, err = e.store.Create(t.Context(), domain.CreateInput{Name: "x"})
	wantCode(t, err, "domain_create_unauthorized")
}

func TestGet(t *testing.T) {
	e := newEnv(t)
	ready := e.create(t, "ready")
	deleted := e.create(t, "deleted")
	e.setLife(t, deleted.ID, lifeDeleted)
	purged := e.create(t, "purged")
	e.setLife(t, purged.ID, lifePurged)

	for _, c := range []struct {
		id   entity.DomainID
		want life
	}{{ready.ID, lifeReady}, {deleted.ID, lifeDeleted}, {purged.ID, lifePurged}} {
		got, err := e.store.Get(e.admin, c.id)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != c.id || lifeOf(got) != c.want {
			t.Errorf("Get(%s) = %+v, want %s", c.id, got, c.want)
		}
	}

	_, err := e.store.Get(e.admin, entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())))
	wantCode(t, err, "domain_read_not-found")
	_, err = e.store.Get(e.user, ready.ID)
	wantCode(t, err, "domain_read_forbidden")
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	d, err := e.store.Create(e.admin, domain.CreateInput{Name: "before", Description: ptr("first")})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		in       domain.UpdateInput
		wantName string
		wantDesc *string
		changed  bool
	}{
		{"name and description", domain.UpdateInput{Name: patch.Set(entity.DomainName("after")), Description: patch.Set("second")}, "after", ptr("second"), true},
		{"a field left out stays", domain.UpdateInput{Description: patch.Set("third")}, "after", ptr("third"), true},
		{"null clears the description", domain.UpdateInput{Description: patch.Null[string]()}, "after", nil, true},
		{"only the name", domain.UpdateInput{Name: patch.Set(entity.DomainName("last"))}, "last", nil, true},
		{"no field changes nothing", domain.UpdateInput{}, "last", nil, false},
	}
	prev := e.stored(t, d.ID).updatedAt
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := e.store.Update(e.admin, d.ID, c.in)
			if err != nil {
				t.Fatal(err)
			}
			if string(got.Name) != c.wantName || !equalPtr(got.Description, c.wantDesc) {
				t.Errorf("got name %q description %v, want %q %v", got.Name, got.Description, c.wantName, c.wantDesc)
			}
			if lifeOf(got) != lifeReady {
				t.Errorf("an update changed the lifetime: %+v", got)
			}
			now := e.stored(t, d.ID).updatedAt
			if c.changed == !now.After(prev) {
				t.Errorf("updated_at moved = %v, want %v", now.After(prev), c.changed)
			}
			prev = now
		})
	}
	if n := e.count(t, `SELECT count(*) FROM transition_history WHERE `+notCreation); n != 0 {
		t.Errorf("an update writes no request history, got %d rows", n)
	}
}

func TestUpdateOfADeletedDomainIsAllowed(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "old")
	e.setLife(t, d.ID, lifeDeleted)
	got, err := e.store.Update(e.admin, d.ID, domain.UpdateInput{Description: patch.Set("kept")})
	if err != nil {
		t.Fatal(err)
	}
	if lifeOf(got) != lifeDeleted || got.Description == nil || *got.Description != "kept" {
		t.Errorf("got %+v", got)
	}
}

func TestUpdateErrors(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "target")
	e.create(t, "other")
	purged := e.create(t, "gone")
	e.setLife(t, purged.ID, lifePurged)
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))

	cases := []struct {
		name string
		id   entity.DomainID
		in   domain.UpdateInput
		code string
	}{
		{"missing domain", missing, domain.UpdateInput{Description: patch.Set("x")}, "domain_update_not-found"},
		{"missing domain without a field", missing, domain.UpdateInput{}, "domain_update_not-found"},
		{"purged domain", purged.ID, domain.UpdateInput{Description: patch.Set("x")}, "domain_update_conflict"},
		{"purged domain without a field", purged.ID, domain.UpdateInput{}, "domain_update_conflict"},
		{"name in use", d.ID, domain.UpdateInput{Name: patch.Set(entity.DomainName("other"))}, "domain_update_conflict"},
		{"null name", d.ID, domain.UpdateInput{Name: patch.Null[entity.DomainName]()}, "domain_update_bad-request"},
		{"description of 513 characters", d.ID, domain.UpdateInput{Description: patch.Set(strings.Repeat("a", 513))}, "domain_update_bad-request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.store.Update(e.admin, c.id, c.in)
			wantCode(t, err, c.code)
		})
	}
	got, err := e.store.Get(e.admin, d.ID)
	if err != nil || got.Name != "target" {
		t.Errorf("a failed update changed the domain: %+v, %v", got, err)
	}

	_, err = e.store.Update(e.user, d.ID, domain.UpdateInput{Description: patch.Set("x")})
	wantCode(t, err, "domain_update_forbidden")
}

func ptr[T any](v T) *T { return &v }

func equalPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
