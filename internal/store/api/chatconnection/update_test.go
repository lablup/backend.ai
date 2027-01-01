package chatconnectionstore_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

const newKey = "OTHER-KEY-value"

func keyInput(k string) patch.Value[*chatconnection.APIKey] {
	return chatconnection.APIKeyPatch(patch.Set(k))
}

// stored is the columns of a row the tests compare.
type stored struct{ base, key, name string }

func storedRow(t *testing.T, e *env, id chatconnection.ID) stored {
	t.Helper()
	var r stored
	err := e.pool.QueryRow(t.Context(), `SELECT base_url, coalesce(api_key, ''), name FROM chat_connections WHERE id = $1`, id.UUID()).Scan(&r.base, &r.key, &r.name)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func plaintext(t *testing.T, e *env, id chatconnection.ID, stored string) string {
	t.Helper()
	col, err := secretcol.NewRowBound(e.secrets, schema.ChatConnectionsAPIKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := col.DecryptFor(t.Context(), id.UUID(), stored)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func noSecretIn(t *testing.T, where, text string) {
	t.Helper()
	for _, s := range []string{plainKey, newKey, "bai-enc:"} {
		if strings.Contains(text, s) {
			t.Errorf("%s holds %q: %s", where, s, text)
		}
	}
}

func TestTheOwnerUpdatesAndPurges(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-upd")
	ctx := actorCtx(u, rbac.User)
	created, err := e.store.Create(ctx, create("one"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(ctx, create("taken")); err != nil {
		t.Fatal(err)
	}
	before := storedRow(t, e, created.ID).key

	name, path := "renamed", "https://LLM.example.com:443/v2/"
	got, err := e.store.Update(ctx, created.ID, chatconnection.UpdateInput{Name: &name, BaseURL: &path, Model: patch.Set("m")})
	if err != nil || got.Name != name || got.BaseURL != "https://LLM.example.com:443/v2" || !got.HasAPIKey || got.Model == nil || *got.Model != "m" || !got.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	if storedRow(t, e, created.ID).key != before {
		t.Errorf("an update with no apiKey changed the stored key")
	}
	same, err := e.store.Update(ctx, created.ID, chatconnection.UpdateInput{})
	if err != nil || !same.UpdatedAt.Equal(got.UpdatedAt) {
		t.Errorf("empty Update = %+v, %v", same, err)
	}

	moved := "https://other.example.com"
	_, refused := e.store.Update(ctx, created.ID, chatconnection.UpdateInput{Name: &name, BaseURL: &moved})
	wantKind(t, "Update of the address with no apiKey", refused, errcode.InvalidInput)
	if r := storedRow(t, e, created.ID); r.base != got.BaseURL || r.key != before {
		t.Errorf("the refused update changed the row: %q", r.base)
	}
	taken := "taken"
	_, conflict := e.store.Update(ctx, created.ID, chatconnection.UpdateInput{Name: &taken})
	wantKind(t, "Update to a used name", conflict, errcode.Conflict)

	res, err := e.store.Update(ctx, created.ID, chatconnection.UpdateInput{BaseURL: &moved, APIKey: keyInput(newKey), Model: patch.Null[string]()})
	if err != nil || res.BaseURL != moved || !res.HasAPIKey || res.Model != nil {
		t.Fatalf("Update with a new key = %+v, %v", res, err)
	}
	if key := storedRow(t, e, created.ID).key; !strings.HasPrefix(key, "bai-enc:1:config:v1:") || plaintext(t, e, created.ID, key) != newKey {
		t.Errorf("the new key is not stored encrypted for the row")
	}
	again := "https://third.example.com"
	res, err = e.store.Update(ctx, created.ID, chatconnection.UpdateInput{BaseURL: &again, APIKey: chatconnection.APIKeyPatch(patch.Null[string]())})
	if err != nil || res.HasAPIKey || res.BaseURL != again {
		t.Fatalf("Update with a null key = %+v, %v", res, err)
	}
	// With no saved key the address changes alone.
	res, err = e.store.Update(ctx, created.ID, chatconnection.UpdateInput{BaseURL: &moved})
	if err != nil || res.BaseURL != moved || res.HasAPIKey {
		t.Fatalf("Update of the address with no saved key = %+v, %v", res, err)
	}

	purged, err := e.store.Purge(ctx, created.ID)
	if err != nil || purged.ID != created.ID || purged.BaseURL != moved {
		t.Fatalf("Purge = %+v, %v", purged, err)
	}
	_, err = e.store.Get(ctx, created.ID)
	wantKind(t, "Get after the purge", err, errcode.InvalidInput)
	_, err = e.store.Purge(ctx, created.ID)
	wantKind(t, "Purge again", err, errcode.InvalidInput)

	noSecretIn(t, "the audit entries", e.audit.text())
	noSecretIn(t, "the errors", fmt.Sprint(refused, conflict))
}

// holds reports whether the gate passes the update of the user target for the user actor.
func holds(t *testing.T, e *env, actor, target entity.UserID) bool {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	op := rbac.SingleOp{Operation: rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: rbac.PermissionUpdate, CodeOperation: errcode.Update}}
	return gate.Single(actorCtx(actor, rbac.User), tx, op, target.Runtime()) == nil
}

// Another user, one who may update the user of the connection, a superadmin and a monitor do
// not change it. Each gets for its id the answer of an id of no row, and the audit entry names
// its user.
func TestNoOtherUserChangesAConnection(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-upd-owner")
	other := owner(t, e.pool, "chat-upd-other")
	admin := owner(t, e.pool, "chat-upd-domain-admin")
	grant(t, e.pool, roleGrant{holder: admin, scope: u, permission: rbac.PermissionUpdate})
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	if !holds(t, e, admin, u) {
		t.Fatal("the domain admin does not hold the update of the user")
	}
	before := storedRow(t, e, created.ID).key
	missing := entity.NewFieldID[chatconnection.Kind](uuid.Must(uuid.NewV7()))
	name := "taken-over"
	writes := map[string]func(context.Context, chatconnection.ID) error{
		"Update": func(ctx context.Context, id chatconnection.ID) error {
			_, err := e.store.Update(ctx, id, chatconnection.UpdateInput{Name: &name})
			return err
		},
		"Purge": func(ctx context.Context, id chatconnection.ID) error {
			_, err := e.store.Purge(ctx, id)
			return err
		},
	}
	for _, c := range []struct {
		label  string
		actor  entity.UserID
		role   rbac.SystemRole
		want   errcode.Kind
		result audit.Result
	}{
		{"user", other, rbac.User, errcode.InvalidInput, audit.Refused},
		{"domain admin", admin, rbac.User, errcode.InvalidInput, audit.Refused},
		{"monitor", other, rbac.Monitor, errcode.InvalidInput, audit.Refused},
		{"superadmin", other, rbac.Superadmin, errcode.NotFound, audit.Failed},
	} {
		ctx := actorCtx(c.actor, c.role)
		for write, run := range writes {
			step := c.label + ": " + write
			ofOther := run(ctx, created.ID)
			entry := e.audit.entries[len(e.audit.entries)-1]
			if entry.Result != c.result || !slices.Equal(entry.Targets, []entity.RuntimeID{u.Runtime()}) {
				t.Errorf("%s of another user: audit result %d targets %v", step, entry.Result, entry.Targets)
			}
			ofNone := run(ctx, missing)
			entry = e.audit.entries[len(e.audit.entries)-1]
			if entry.Result != audit.Failed || len(entry.Targets) != 0 {
				t.Errorf("%s of no row: audit result %d targets %v", step, entry.Result, entry.Targets)
			}
			wantKind(t, step+" of another user", ofOther, c.want)
			wantKind(t, step+" of no row", ofNone, c.want)
			if ofOther == nil || ofNone == nil || ofOther.Error() != ofNone.Error() {
				t.Errorf("%s: another user = %v, no row = %v", step, ofOther, ofNone)
			}
		}
	}
	if r := storedRow(t, e, created.ID); r.name != "one" || r.key != before {
		t.Errorf("the row changed: name %q", r.name)
	}
}

func TestARequestThatActsAsAnotherUserChangesNothing(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-upd-actas-owner")
	admin := insertUser(t, e.pool, "chat-upd-actas-admin")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := actingCtx(requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}, requestctx.ActorUser{ID: u, Role: rbac.User})
	name := "taken-over"
	_, err = e.store.Update(ctx, created.ID, chatconnection.UpdateInput{Name: &name, APIKey: keyInput(newKey)})
	wantKind(t, "Update", err, errcode.Forbidden)
	_, err = e.store.Purge(ctx, created.ID)
	wantKind(t, "Purge", err, errcode.Forbidden)
	entries := e.audit.entries[1:]
	if len(entries) != 2 || entries[0].Result != audit.Refused || entries[1].Result != audit.Refused {
		t.Errorf("audit = %s, want two refusals", e.audit.text())
	}
	noSecretIn(t, "the audit entries", e.audit.text())
	if n := storedRow(t, e, created.ID).name; n != "one" {
		t.Errorf("the row changed: name %q", n)
	}
}

// The address rule is decided on the locked row: a change of the address that waits for a
// change which saves a key sees that key, and does not move it to the new address.
func TestAnAddressChangeDoesNotMoveAKeySavedAtOnce(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-upd-race")
	ctx := actorCtx(u, rbac.User)
	in := create("one")
	in.APIKey = nil
	created, err := e.store.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	// The other change holds the row with its key not yet committed.
	tx, err := e.pool.BeginTx(t.Context(), pgx.TxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `UPDATE chat_connections SET api_key = 'saved' WHERE id = $1`, created.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	moved := "https://other.example.com"
	done := make(chan error, 1)
	go func() {
		_, err := e.store.Update(ctx, created.ID, chatconnection.UpdateInput{BaseURL: &moved})
		done <- err
	}()
	waitForLock(t, e)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantKind(t, "Update of the address", <-done, errcode.InvalidInput)
	if r := storedRow(t, e, created.ID); r.base != "https://llm.example.com/v1" || r.key != "saved" {
		t.Errorf("the key moved to %q", r.base)
	}
}

// waitForLock returns once a connection of the database waits for a lock.
func waitForLock(t *testing.T, e *env) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var waiting bool
		err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			t.Fatalf("wait for the lock: %v", err)
		}
		if waiting {
			return
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("no connection waited for a lock")
		}
	}
}

func TestAPurgeOfTheUserDeletesItsConnections(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-upd-cascade")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	exec(t, e.pool, `DELETE FROM users WHERE id = $1`, u.UUID())
	var left int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM chat_connections WHERE id = $1`, created.ID.UUID()).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d connections of a deleted user are left", left)
	}
}
