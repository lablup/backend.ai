package scanstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// Receive handles a Harbor webhook. It takes no user: the secret in the Authorization header
// is the proof, and it is unauthorized when it is missing or when no namespace of a harbor2
// server that carries the project of the event has a stored hash it matches. The proof is read
// first (pipeline.ReadPublic), and only a match writes; the write reads the namespace again and
// is unauthorized when its hash or project no longer match. An event other than PUSH_ARTIFACT is
// ignored. A push makes one scan with a reference for each tag, as the worker
// (pipeline.WriteAsWorker), and wakes the Machine after the commit. A namespace or server that
// is not ready is a conflict, and an event of more than registrynamespace.MaxWebhookReferences
// tags is invalid.
func (s *Store) Receive(ctx context.Context, in registrynamespace.WebhookInput) error {
	id, err := pipeline.ReadPublic(ctx, s.env, webhookAuth{s: s, in: in})
	if err != nil {
		return err
	}
	if !in.Event.IsPush() {
		return nil
	}
	refs := in.Event.References()
	if len(refs) > registrynamespace.MaxWebhookReferences {
		return registrynamespace.WebhookTooMany()
	}
	proof := webhookProof{hash: registrynamespace.HashSecret(in.Secret), project: in.Event.Namespace}
	made, err := pipeline.WriteAsWorker(ctx, s.env, webhookWrite{s: s, id: id, refs: refs, proof: proof})
	if err != nil {
		return err
	}
	if made > 0 {
		s.wake.Notify(registrynamespace.ScanType())
	}
	return nil
}

// webhookAuth is the read that finds the namespace of the secret of a webhook.
type webhookAuth struct {
	s  *Store
	in registrynamespace.WebhookInput
}

func (webhookAuth) Operation() rbac.Operation {
	return rbac.Operation{
		EntityType:    registrynamespace.ScanType(),
		Permission:    rbac.PermissionRead,
		ActionName:    "authenticate_webhook",
		CodeOperation: errcode.Create,
	}
}

// ReadTarget is the primary, so a secret that was just issued matches.
func (webhookAuth) ReadTarget() db.ReadTarget { return db.ReadPrimary }

// Read returns the namespace the event is for: the one of the project of the event whose stored
// hash the secret matches. It compares every candidate, so the time does not tell which one
// matched.
func (w webhookAuth) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (entity.ContainerRegistryNamespaceID, error) {
	var matched entity.ContainerRegistryNamespaceID
	if w.in.Event.Namespace == "" || w.in.Secret == "" {
		return matched, registrynamespace.WebhookUnauthorized()
	}
	candidates, err := w.s.q.ListWebhookTargets(ctx, tx, w.in.Event.Namespace)
	if err != nil {
		return matched, db.TranslateError(err, registrynamespace.ScanType(), errcode.Create)
	}
	hash := registrynamespace.HashSecret(w.in.Secret)
	found := false
	for _, c := range candidates {
		if registrynamespace.HashMatches(hash, c.WebhookSecretHash) && !found {
			matched, found = c.ID, true
		}
	}
	if !found {
		return matched, registrynamespace.WebhookUnauthorized()
	}
	return matched, nil
}

// webhookWrite is the write of Receive. It returns the number of scans it made.
type webhookWrite struct {
	s     *Store
	id    entity.ContainerRegistryNamespaceID
	refs  []string
	proof webhookProof
}

func (w webhookWrite) Write(ctx context.Context, tx pgx.Tx) (int, error) {
	for _, ref := range w.refs {
		if _, err := w.s.requestProved(ctx, tx, scanCall{id: w.id, reference: &ref, proof: &w.proof}); err != nil {
			return 0, err
		}
	}
	return len(w.refs), nil
}

// historyOf is the first state row of a scan.
func historyOf(v registrynamespace.Scan) history.StateChange {
	return history.StateChange{Target: scanTarget(v.ID), To: lifecycle.State(v.State)}
}
