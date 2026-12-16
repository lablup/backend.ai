package scanstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// Receive handles a Harbor webhook. It takes no user: the secret in the Authorization header
// is the proof, and it is unauthorized when it is missing or when no namespace of a harbor2
// server that carries the project of the event has a stored hash it matches. An event other
// than PUSH_ARTIFACT is ignored. A push makes one scan with a reference for each tag, as the
// worker, and wakes the Machine after the commit. A namespace or server that is not ready is a
// conflict, and an event of more than registrynamespace.MaxWebhookReferences tags is invalid.
func (s *Store) Receive(ctx context.Context, in registrynamespace.WebhookInput) error {
	made, err := pipeline.WriteAsWorker(ctx, s.env, webhookWrite{s: s, in: in})
	if err != nil {
		return err
	}
	if made > 0 {
		s.wake.Notify(registrynamespace.ScanType())
	}
	return nil
}

// webhookWrite is the write of Receive. It returns the number of scans it made.
type webhookWrite struct {
	s  *Store
	in registrynamespace.WebhookInput
}

func (w webhookWrite) Write(ctx context.Context, tx pgx.Tx) (int, error) {
	id, err := w.authenticate(ctx, tx)
	if err != nil {
		return 0, err
	}
	if !w.in.Event.IsPush() {
		return 0, nil
	}
	refs := w.in.Event.References()
	if len(refs) > registrynamespace.MaxWebhookReferences {
		return 0, registrynamespace.WebhookTooMany()
	}
	for _, ref := range refs {
		if _, err := w.s.request(ctx, tx, id, &ref); err != nil {
			return 0, err
		}
	}
	return len(refs), nil
}

// authenticate returns the namespace the event is for: the one of the project of the event
// whose stored hash the secret matches. It compares every candidate, so the time does not tell
// which one matched.
func (w webhookWrite) authenticate(ctx context.Context, tx pgx.Tx) (entity.ContainerRegistryNamespaceID, error) {
	var matched entity.ContainerRegistryNamespaceID
	if w.in.Event.Namespace == "" {
		return matched, registrynamespace.WebhookUnauthorized()
	}
	candidates, err := w.s.q.ListWebhookTargets(ctx, tx, w.in.Event.Namespace)
	if err != nil {
		return matched, db.TranslateError(err, registrynamespace.ScanType(), errcode.Create)
	}
	found := false
	for _, c := range candidates {
		if registrynamespace.SecretMatches(w.in.Secret, c.WebhookSecretHash) && !found {
			matched, found = c.ID, true
		}
	}
	if !found {
		return matched, registrynamespace.WebhookUnauthorized()
	}
	return matched, nil
}

// historyOf is the first state row of a scan.
func historyOf(v registrynamespace.Scan) history.StateChange {
	return history.StateChange{Target: scanTarget(v.ID), To: lifecycle.State(v.State)}
}
