package namespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// IssueWebhookSecret makes a webhook secret of 256 bits for the namespace, stores its SHA-256
// hash in place of an earlier one and returns the secret, shown once. The gate is the UPDATE
// of the namespace. A type that receives no webhook is invalid input, and a namespace whose
// purge is requested or under way is a conflict.
func (s *Store) IssueWebhookSecret(ctx context.Context, id entity.ContainerRegistryNamespaceID) (registrynamespace.IssuedSecret, error) {
	return pipeline.Write(ctx, s.std.Pipeline, issueSecretWrite{s: s, id: id})
}

// issueSecretWrite is the write of IssueWebhookSecret.
type issueSecretWrite struct {
	s  *Store
	id entity.ContainerRegistryNamespaceID
}

func (w issueSecretWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: registrynamespace.IssueWebhookSecretOperation(), ID: w.id.Runtime()}
}

func (w issueSecretWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (registrynamespace.IssuedSecret, error) {
	typ, found, err := db.Optional(w.s.q.GetContainerRegistryTypeOfNamespace(ctx, tx, w.id))
	if err != nil {
		return registrynamespace.IssuedSecret{}, db.TranslateError(err, registrynamespace.Type(), errcode.Update)
	}
	if !found {
		return registrynamespace.IssuedSecret{}, errcode.NewEntity(registrynamespace.Type(), errcode.Update, errcode.NotFound)
	}
	if !registrynamespace.SupportsWebhook(typ) {
		return registrynamespace.IssuedSecret{}, registrynamespace.NoWebhook(typ)
	}
	secret, err := registrynamespace.NewWebhookSecret(w.s.random)
	if err != nil {
		return registrynamespace.IssuedSecret{}, err
	}
	r, found, err := db.Optional(w.s.q.IssueContainerRegistryNamespaceWebhookSecret(ctx, tx, sqlgen.IssueContainerRegistryNamespaceWebhookSecretParams{
		ID: w.id, WebhookSecretHash: secret.Hash,
	}))
	if err != nil {
		return registrynamespace.IssuedSecret{}, db.TranslateError(err, registrynamespace.Type(), errcode.Update)
	}
	if !found {
		return registrynamespace.IssuedSecret{}, registrynamespace.Conflicts().Update()
	}
	v, err := toNamespace(sqlgen.GetContainerRegistryNamespaceRow(r))
	if err != nil {
		return registrynamespace.IssuedSecret{}, err
	}
	return registrynamespace.IssuedSecret{Secret: secret.Value, Namespace: v}, nil
}
