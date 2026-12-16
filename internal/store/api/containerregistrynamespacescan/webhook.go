package scanstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// Receive handles a Harbor webhook. It takes no user: a secret that is missing or differs from
// the stored hash, a namespace with no hash and a namespace that does not exist are all
// unauthorized. An event whose namespace differs from the row's is invalid input, and an event
// other than PUSH_ARTIFACT is ignored. The check runs as a public read. The write of a scan for
// each pushed tag needs a write with no user, which pipeline does not have, so a verified
// push answers NotImplemented.
func (s *Store) Receive(ctx context.Context, in registrynamespace.WebhookInput) error {
	_, err := pipeline.ReadPublic(ctx, s.env, webhookRead{s: s, in: in})
	return err
}

// webhookRead is the check of a webhook.
type webhookRead struct {
	s  *Store
	in registrynamespace.WebhookInput
}

func (webhookRead) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType: registrynamespace.ScanType(), Permission: rbac.PermissionRead,
		ActionName: "receive_container_registry_namespace_webhook", CodeOperation: errcode.Create,
	}
}

func (webhookRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r webhookRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (struct{}, error) {
	in := r.in
	target, found, err := db.Optional(r.s.q.GetWebhookTarget(ctx, tx, in.NamespaceID))
	if err != nil {
		return struct{}{}, db.TranslateError(err, registrynamespace.ScanType(), errcode.Create)
	}
	if !found || !registrynamespace.SupportsWebhook(target.Type) || !registrynamespace.SecretMatches(in.Secret, target.WebhookSecretHash) {
		return struct{}{}, registrynamespace.WebhookUnauthorized()
	}
	if in.Event.Namespace != target.Namespace {
		return struct{}{}, registrynamespace.WebhookNamespaceMismatch()
	}
	if !in.Event.IsPush() {
		return struct{}{}, nil
	}
	return struct{}{}, registrynamespace.WebhookWriteMissing()
}

// historyOf is the first state row of a scan.
func historyOf(v registrynamespace.Scan) history.StateChange {
	return history.StateChange{Target: scanTarget(v.ID), To: lifecycle.State(v.State)}
}
