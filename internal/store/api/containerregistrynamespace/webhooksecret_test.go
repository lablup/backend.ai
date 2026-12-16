package namespacestore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

func TestIssueWebhookSecretStoresOnlyTheHash(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	issued, err := e.store.IssueWebhookSecret(e.admin, ns)
	if err != nil {
		t.Fatal(err)
	}
	if len(issued.Secret) != 64 || !issued.Namespace.HasWebhookSecret || issued.Namespace.ID != ns {
		t.Fatalf("issued = %+v", issued)
	}
	var hash []byte
	if err := e.pool.QueryRow(t.Context(), `SELECT webhook_secret_hash FROM container_registry_namespaces WHERE id = $1`, ns.UUID()).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !registrynamespace.HashMatches(registrynamespace.HashSecret(issued.Secret), hash) || string(hash) == issued.Secret {
		t.Fatalf("the stored hash %x does not belong to the secret", hash)
	}
}

func TestIssueWebhookSecretErrors(t *testing.T) {
	e := newEnv(t)
	docker := e.newNamespaceOfType(t, "d.example.com", "docker")
	_, err := e.store.IssueWebhookSecret(e.admin, docker)
	wantKind(t, "a type with no webhook", err, errcode.InvalidInput)
	ns := e.newNamespace(t, "a.example.com")
	if _, err := e.store.IssueWebhookSecret(e.user, ns); err == nil {
		t.Error("a user with no UPDATE issued a secret")
	}
	e.requestNamespacePurge(t, ns)
	_, err = e.store.IssueWebhookSecret(e.admin, ns)
	wantKind(t, "a purged namespace", err, errcode.Conflict)
}

func TestQuotaTargetNamesTheRegistryNamespace(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	e.audits.reset()
	target, err := e.store.QuotaTarget(e.admin, ns)
	if err != nil || target.Type != "harbor2" || target.URL != "https://a.example.com" || target.Namespace != "library" {
		t.Fatalf("QuotaTarget() = %+v, %v", target, err)
	}
	if len(e.audits.actions()) != 0 {
		t.Errorf("a read recorded %v", e.audits.actions())
	}
	docker := e.newNamespaceOfType(t, "d.example.com", "docker")
	_, err = e.store.QuotaTarget(e.admin, docker)
	wantKind(t, "a type with no quota", err, errcode.Conflict)
}

func TestQuotaTargetCarriesTheLoginOfTheNamespace(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "login.example.com")
	target, err := e.store.QuotaTarget(e.admin, ns)
	if err != nil || !target.Credential.IsZero() {
		t.Fatalf("a namespace no credential serves has the login %v, err = %v", target.Credential, err)
	}
	var cred uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO credentials (name, type, settings, secret) VALUES ($1, 'basic', '{"username":"admin"}', '{"password":"pw"}') RETURNING id`,
		"cred-"+uuid.Must(uuid.NewV7()).String()).Scan(&cred); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO container_registry_credentials (credential_id, registry_id)
		SELECT $1, registry_id FROM container_registry_namespaces WHERE id = $2`, cred, ns.UUID()); err != nil {
		t.Fatal(err)
	}
	target, err = e.store.QuotaTarget(e.admin, ns)
	if err != nil {
		t.Fatal(err)
	}
	if c := target.Credential; c.Kind != registryclient.KindBasic || c.Username != "admin" || c.Secret != "pw" {
		t.Fatalf("login = %+v", c)
	}
}

func TestChangeQuotaIsAuditedAndRefusesAPurgedNamespace(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	e.audits.reset()
	if _, err := e.store.ChangeQuota(e.user, ns, registrynamespace.QuotaChange{LimitBytes: 1}); err == nil {
		t.Error("a user with no UPDATE changed a quota")
	}
	refused := len(e.audits.actions())
	e.audits.reset()
	target, err := e.store.ChangeQuota(e.admin, ns, registrynamespace.QuotaChange{LimitBytes: 1024})
	if err != nil || target.Namespace != "library" {
		t.Fatalf("ChangeQuota() = %+v, %v", target, err)
	}
	if got := e.audits.actions(); len(got) != 1 {
		t.Fatalf("audit entries of the change = %v, want one (the refused attempt wrote %d)", got, refused)
	}
	if _, err := e.store.ChangeQuota(e.admin, ns, registrynamespace.QuotaChange{Delete: true}); err != nil {
		t.Fatalf("ChangeQuota(delete) = %v", err)
	}
	details := e.audits.descriptions()
	if len(details) != 2 || !strings.Contains(details[0], "set the quota to 1024 bytes") || !strings.Contains(details[1], "delete the quota") {
		t.Fatalf("audit descriptions = %q", details)
	}
	e.requestNamespacePurge(t, ns)
	_, err = e.store.ChangeQuota(e.admin, ns, registrynamespace.QuotaChange{LimitBytes: 1})
	wantKind(t, "a namespace whose purge is requested", err, errcode.Conflict)
}
