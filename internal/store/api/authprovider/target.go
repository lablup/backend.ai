package authproviderstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// TestTarget decides the connection test of an instance and returns what the plugin of its kind
// is configured with, the secret decrypted. The gate is the UPDATE of the instance, and the
// audit entry names the instance. It makes no call outside: the caller connects after the
// transaction commits.
func (s *Store) TestTarget(ctx context.Context, id entity.AuthProviderID) (authprovider.TestTarget, error) {
	return pipeline.Write(ctx, s.std.Pipeline, testWrite{s: s, id: id})
}

// testWrite is the write of TestTarget. The audit entry names the instance of the requirement.
type testWrite struct {
	s  *Store
	id entity.AuthProviderID
}

func (w testWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: authprovider.TestOperation(), ID: w.id.Runtime()}
}

func (w testWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (authprovider.TestTarget, error) {
	got, err := w.s.q.GetAuthProvider(ctx, tx, w.id)
	if err != nil {
		return authprovider.TestTarget{}, db.TranslateError(err, authprovider.Type(), errcode.Update)
	}
	plain, err := w.s.decryptSecret(ctx, got.Secret)
	if err != nil {
		return authprovider.TestTarget{}, errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	return authprovider.TestTarget{Kind: got.Kind, Slug: got.Slug, Settings: got.Settings, Secret: plain}, nil
}
