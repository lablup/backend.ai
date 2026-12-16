package namespacestore_test

import (
	"errors"
	"testing"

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
	if !registrynamespace.SecretMatches(issued.Secret, hash) || string(hash) == issued.Secret {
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

func TestQuotaCallsTheRegistryAfterTheGate(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	q, err := e.store.GetQuota(e.admin, ns)
	if err != nil || q.LimitBytes != nil {
		t.Fatalf("GetQuota() = %+v, %v", q, err)
	}
	q, err = e.store.SetQuota(e.admin, ns, 1<<30)
	if err != nil || q.LimitBytes == nil || *q.LimitBytes != 1<<30 {
		t.Fatalf("SetQuota() = %+v, %v", q, err)
	}
	q, err = e.store.GetQuota(e.admin, ns)
	if err != nil || q.LimitBytes == nil || *q.LimitBytes != 1<<30 {
		t.Fatalf("GetQuota() = %+v, %v", q, err)
	}
	q, err = e.store.DeleteQuota(e.admin, ns)
	if err != nil || q.LimitBytes != nil {
		t.Fatalf("DeleteQuota() = %+v, %v", q, err)
	}
	if q, err = e.store.GetQuota(e.admin, ns); err != nil || q.LimitBytes != nil {
		t.Fatalf("GetQuota() after delete = %+v, %v", q, err)
	}
}

func TestQuotaErrors(t *testing.T) {
	e := newEnv(t)
	ns := e.newNamespace(t, "a.example.com")
	docker := e.newNamespaceOfType(t, "d.example.com", "docker")
	_, err := e.store.GetQuota(e.admin, docker)
	wantKind(t, "a type with no quota", err, errcode.Conflict)
	_, err = e.store.SetQuota(e.admin, ns, 0)
	wantKind(t, "a limit of 0", err, errcode.InvalidInput)
	if _, err := e.store.SetQuota(e.user, ns, 10); err == nil {
		t.Error("a user with no UPDATE set a quota")
	}
	e.registry.FailQuota(registryclient.Target{Type: "harbor2", URL: "https://a.example.com", Namespace: "library"}, errors.New("harbor down"))
	_, err = e.store.GetQuota(e.admin, ns)
	wantKind(t, "a registry that fails", err, errcode.Internal)
}
