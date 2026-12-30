package entitysharestore_test

import (
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/migrations"
)

// deploymentWithIngress adds a deployment and its ingress to the permission graph.
func (f *fixture) deploymentWithIngress(t *testing.T) (entity.RuntimeID, entity.RuntimeID) {
	t.Helper()
	deployment := entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: uuid.Must(uuid.NewV7())}
	ingress := entity.RuntimeID{Type: "ingress", UUID: uuid.Must(uuid.NewV7())}
	addNode(t, f.pool, deployment)
	addNode(t, f.pool, ingress)
	exec(t, f.pool, `INSERT INTO ingresses (id, entity_type, entity_id) VALUES ($1, 'deployment', $2)`, ingress.UUID, deployment.UUID)
	return deployment, ingress
}

func (f *fixture) offerOf(t *testing.T, target entity.RuntimeID, cap rbac.Permission) entityshare.EntityShare {
	t.Helper()
	got, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: target, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &cap,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return got
}

// held decides one operation on an ingress for the recipient.
func (f *fixture) held(t *testing.T, ingress entity.RuntimeID, bit rbac.Permission) error {
	t.Helper()
	tx, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	op := rbac.SingleOp{Operation: rbac.Operation{EntityType: ingress.Type, Permission: bit, ActionName: "use_ingress", CodeOperation: errcode.Read}}
	return f.gate.Single(actorCtx(f.recipient, rbac.User), tx, op, ingress)
}

// upgrade runs the statements of the migration that gives the permissions on `ingress` over the
// rows of the test.
func (f *fixture) upgrade(t *testing.T) {
	t.Helper()
	names, err := fs.Glob(migrations.Files, "*_ingress_permissions.sql")
	if err != nil || len(names) != 1 {
		t.Fatalf("files: %v, %v", names, err)
	}
	body, err := fs.ReadFile(migrations.Files, names[0])
	if err != nil {
		t.Fatal(err)
	}
	exec(t, f.pool, string(body))
}

func TestUpgradedSharesOfADeploymentOpenItsIngress(t *testing.T) {
	f := newFixture(t)
	// A hand-made role of the personal project with UPDATE on deployments.
	grant(t, f.pool, f.recipient, role{f.personal, entity.DeploymentKind{}.Type(), rbac.PermissionUpdate})
	updated, updatedIngress := f.deploymentWithIngress(t)
	read, readIngress := f.deploymentWithIngress(t)
	for _, s := range []entityshare.EntityShare{
		f.offerOf(t, updated, rbac.PermissionRead|rbac.PermissionUpdate),
		f.offerOf(t, read, rbac.PermissionRead),
	} {
		if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), s.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.held(t, updatedIngress, rbac.PermissionRead); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("READ before the upgrade = %v, want Forbidden", err)
	}

	f.upgrade(t)

	for _, bit := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
		if err := f.held(t, updatedIngress, bit); err != nil {
			t.Errorf("bit %d of the ingress shared with UPDATE: %v", bit, err)
		}
		if err := f.held(t, readIngress, bit); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("bit %d of the ingress shared with READ = %v, want Forbidden", bit, err)
		}
	}
	if err := f.held(t, updatedIngress, rbac.PermissionHardDelete); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("HARD_DELETE = %v, want Forbidden", err)
	}
}

// An accepted share of main names the user and the email, and the ingress already has a pending
// offer to that email: the user keeps the access.
func TestUpgradedAcceptedShareWithAnEmailKeepsTheAccessBesideAnOfferToTheEmail(t *testing.T) {
	f := newFixture(t)
	grant(t, f.pool, f.recipient, role{f.personal, entity.DeploymentKind{}.Type(), rbac.PermissionUpdate})
	deployment, ingress := f.deploymentWithIngress(t)
	accepted := f.offerOf(t, deployment, rbac.PermissionRead|rbac.PermissionUpdate)
	if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), accepted.ID); err != nil {
		t.Fatal(err)
	}
	const email = "es-recipient@example.com"
	exec(t, f.pool, `UPDATE entity_shares SET recipient_email = $2 WHERE id = $1`, accepted.ID.UUID(), email)
	address := email
	if _, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: ingress, Recipient: entityshare.Recipient{Email: &address},
	}); err != nil {
		t.Fatal(err)
	}

	f.upgrade(t)
	f.upgrade(t)

	if err := f.held(t, ingress, rbac.PermissionUpdate); err != nil {
		t.Errorf("UPDATE of the ingress: %v", err)
	}
	var got string
	err := f.pool.QueryRow(t.Context(), `SELECT string_agg(concat_ws(' ', status, recipient_entity_type, recipient_email), ', ' ORDER BY status)
		FROM entity_shares WHERE target_entity_type = 'ingress'`).Scan(&got)
	if err != nil {
		t.Fatal(err)
	}
	if want := "accepted user, pending " + email; got != want {
		t.Errorf("shares of the ingress = %q, want %q", got, want)
	}
}

func TestUpgradedPendingShareStaysPendingAndCanBeAccepted(t *testing.T) {
	f := newFixture(t)
	grant(t, f.pool, f.recipient, role{f.personal, entity.DeploymentKind{}.Type(), rbac.PermissionUpdate})
	deployment, ingress := f.deploymentWithIngress(t)
	expires := time.Now().Add(time.Hour).Truncate(time.Microsecond)
	update := rbac.PermissionUpdate
	if _, err := f.store.Create(actorCtx(f.sharer, rbac.Superadmin), entityshare.CreateInput{
		Target: deployment, Recipient: entityshare.Recipient{User: &f.recipient}, Cap: &update, ExpiresAt: &expires,
	}); err != nil {
		t.Fatal(err)
	}

	f.upgrade(t)

	res, err := f.store.MySearch(actorCtx(f.recipient, rbac.User), entityshare.MySearchInput{Sides: []entityshare.Side{entityshare.SideRecipient}})
	if err != nil {
		t.Fatal(err)
	}
	var got []entityshare.EntityShare
	for _, s := range res.Items {
		if s.Target == ingress {
			got = append(got, s)
		}
	}
	if len(got) != 1 || got[0].Status != entityshare.StatusPending || got[0].ExpiresAt == nil || !got[0].ExpiresAt.Equal(expires) ||
		got[0].Cap == nil || *got[0].Cap != rbac.PermissionRead|rbac.PermissionUpdate {
		t.Fatalf("received shares of the ingress = %+v, want one pending with the expiry", got)
	}
	if _, err := f.store.Accept(actorCtx(f.recipient, rbac.User), got[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := f.held(t, ingress, rbac.PermissionUpdate); err != nil {
		t.Errorf("UPDATE after the accept: %v", err)
	}
	if _, err := f.store.Revoke(actorCtx(f.sharer, rbac.Superadmin), got[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := f.held(t, ingress, rbac.PermissionUpdate); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("UPDATE after the revoke = %v, want Forbidden", err)
	}
}
