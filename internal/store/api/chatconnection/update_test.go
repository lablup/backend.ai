package chatconnectionstore_test

import (
	"context"
	"fmt"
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

// Another user, a superadmin and a monitor do not change the connection, and an id of another
// user is answered as an id of no row.
func TestNoOtherUserChangesAConnection(t *testing.T) {
	e := newEnv(t)
	u := owner(t, e.pool, "chat-upd-owner")
	other := owner(t, e.pool, "chat-upd-other")
	created, err := e.store.Create(actorCtx(u, rbac.User), create("one"))
	if err != nil {
		t.Fatal(err)
	}
	before := storedRow(t, e, created.ID).key
	missing := entity.NewFieldID[chatconnection.Kind](uuid.Must(uuid.NewV7()))
	name := "taken-over"
	in := chatconnection.UpdateInput{Name: &name}
	for _, c := range []struct {
		role rbac.SystemRole
		want errcode.Kind
	}{{rbac.User, errcode.InvalidInput}, {rbac.Superadmin, errcode.NotFound}, {rbac.Monitor, errcode.InvalidInput}} {
		ctx := actorCtx(other, c.role)
		for label, id := range map[string]chatconnection.ID{"another user": created.ID, "no row": missing} {
			_, err := e.store.Update(ctx, id, in)
			wantKind(t, fmt.Sprintf("%v: Update of %s", c.role, label), err, c.want)
			_, err = e.store.Purge(ctx, id)
			wantKind(t, fmt.Sprintf("%v: Purge of %s", c.role, label), err, c.want)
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
