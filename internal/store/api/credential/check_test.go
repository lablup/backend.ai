package credentialstore_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// servedCredential makes a credential that serves a new harbor2 server.
func servedCredential(t *testing.T, e env) (entity.CredentialID, entity.ContainerRegistryID) {
	t.Helper()
	v, err := e.store.Create(e.admin, basicInput("check-"+suffix()))
	if err != nil {
		t.Fatal(err)
	}
	registry := insertRegistry(t, e, "harbor2")
	if _, err := e.store.Link(e.admin, credential.Link{CredentialID: v.ID, RegistryID: registry}); err != nil {
		t.Fatal(err)
	}
	return v.ID, registry
}

func insertNamespace(t *testing.T, e env, registry entity.ContainerRegistryID, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO container_registry_namespaces (registry_id, namespace) VALUES ($1, $2) RETURNING id`, registry.UUID(), name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func reached(t *testing.T, e env, cred entity.CredentialID) []string {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT n.namespace FROM container_registry_credential_namespaces cn
		JOIN container_registry_namespaces n ON n.id = cn.namespace_id WHERE cn.credential_id = $1 ORDER BY n.namespace`, cred.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		out = append(out, name)
	}
	return out
}

func kindOf(t *testing.T, err error) errcode.Kind {
	t.Helper()
	k, ok := errcode.KindOf(err)
	if !ok {
		t.Fatalf("err = %v has no kind", err)
	}
	return k
}

func TestCheckTargetReturnsTheServerAndTheLogin(t *testing.T) {
	e := newEnv(t)
	cred, registry := servedCredential(t, e)
	target, err := e.store.CheckTarget(e.admin, cred)
	if err != nil {
		t.Fatal(err)
	}
	if target.Registry != registry || target.Type != "harbor2" || target.URL != "https://x" {
		t.Errorf("target = %+v", target)
	}
	if c := target.Credential; c.Kind != registryclient.KindBasic || c.Username != "robot" || c.Secret != "hunter2" {
		t.Errorf("login = %+v", c)
	}
}

func TestCheckTargetErrors(t *testing.T) {
	e := newEnv(t)
	cred, _ := servedCredential(t, e)
	if _, err := e.store.CheckTarget(e.user, cred); err == nil {
		t.Error("a user with no UPDATE checked a credential")
	}
	unserved, err := e.store.Create(e.admin, basicInput("unserved-"+suffix()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CheckTarget(e.admin, unserved.ID); err == nil || kindOf(t, err) != errcode.Conflict {
		t.Errorf("a credential that serves no server: err = %v", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE credentials SET desired_state = 'purged' WHERE id = $1`, cred.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CheckTarget(e.admin, cred); err == nil || kindOf(t, err) != errcode.Conflict {
		t.Errorf("a credential under purge: err = %v", err)
	}
}

func TestReplaceAccessKeepsTheNamespacesTheRegistryNamed(t *testing.T) {
	e := newEnv(t)
	cred, registry := servedCredential(t, e)
	insertNamespace(t, e, registry, "library")
	insertNamespace(t, e, registry, "ml")
	old := insertNamespace(t, e, registry, "old")
	purging := insertNamespace(t, e, registry, "purging")
	if _, err := e.pool.Exec(t.Context(), `UPDATE container_registry_namespaces SET desired_state = 'purged' WHERE id = $1`, purging); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO container_registry_credential_namespaces (credential_id, namespace_id) VALUES ($1, $2)`, cred.UUID(), old); err != nil {
		t.Fatal(err)
	}
	other := insertRegistry(t, e, "harbor2")
	insertNamespace(t, e, other, "library")

	got, err := e.store.ReplaceAccess(e.admin, cred, checkedOf(t, e, cred), []string{"library", "ml", "purging", "nothing"})
	if err != nil || got.ID != cred {
		t.Fatalf("ReplaceAccess() = %+v, %v", got, err)
	}
	if want := []string{"library", "ml"}; !slices.Equal(reached(t, e, cred), want) {
		t.Fatalf("reached = %v, want %v", reached(t, e, cred), want)
	}
	if _, err := e.store.ReplaceAccess(e.admin, cred, checkedOf(t, e, cred), nil); err != nil || len(reached(t, e, cred)) != 0 {
		t.Fatalf("an empty answer left %v (%v)", reached(t, e, cred), err)
	}
}

func TestReplaceAccessErrors(t *testing.T) {
	e := newEnv(t)
	cred, registry := servedCredential(t, e)
	if _, err := e.store.ReplaceAccess(e.user, cred, checkedOf(t, e, cred), nil); err == nil {
		t.Error("a user with no UPDATE replaced the access")
	}
	other := insertRegistry(t, e, "harbor2")
	checked := checkedOf(t, e, cred)
	if _, err := e.store.ReplaceAccess(e.admin, cred, credential.Checked{Registry: other, UpdatedAt: checked.UpdatedAt}, nil); err == nil || kindOf(t, err) != errcode.Conflict {
		t.Errorf("a credential that serves another server than the checked one: err = %v", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE credentials SET updated_at = updated_at + interval '1 second' WHERE id = $1`, cred.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceAccess(e.admin, cred, checked, nil); err == nil || kindOf(t, err) != errcode.Conflict {
		t.Errorf("a credential changed since the check: err = %v", err)
	}
	unserved, err := e.store.Create(e.admin, basicInput("unserved-"+suffix()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceAccess(e.admin, unserved.ID, credential.Checked{Registry: registry}, nil); err == nil || kindOf(t, err) != errcode.Conflict {
		t.Errorf("a credential that serves no server: err = %v", err)
	}
}

// checkedOf is what a check of the credential reads.
func checkedOf(t *testing.T, e env, id entity.CredentialID) credential.Checked {
	t.Helper()
	target, err := e.store.CheckTarget(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	return credential.Checked{Registry: target.Registry, UpdatedAt: target.CredentialUpdatedAt}
}
