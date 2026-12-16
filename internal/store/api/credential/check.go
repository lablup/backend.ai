package credentialstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registryclient"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/credential/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// CheckTarget decides the check of a credential and returns the server it serves with its
// login, for the call to the registry. The gate is the UPDATE of the credential. A credential
// that serves no server, whose purge is requested or under way, or whose server's is, is a
// conflict. It makes no call to the registry and records no audit entry.
func (s *Store) CheckTarget(ctx context.Context, id entity.CredentialID) (registryclient.Target, error) {
	return pipeline.Read(ctx, s.std.Pipeline, checkRead{s: s, id: id})
}

// checkRead is the read of CheckTarget.
type checkRead struct {
	s  *Store
	id entity.CredentialID
}

func (r checkRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: credential.CheckOperation(), ID: r.id.Runtime()}
}

func (checkRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r checkRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (registryclient.Target, error) {
	code := credential.CheckOperation().CodeOperation
	cred, found, err := db.Optional(r.s.q.GetCredential(ctx, tx, r.id))
	if err != nil {
		return registryclient.Target{}, db.TranslateError(err, credential.Type(), code)
	}
	if !found {
		return registryclient.Target{}, credential.CredentialNotFound(code, r.id)
	}
	if err := credential.CheckCredentialLinkable(code, lifecycle.State(cred.State), lifecycle.DesiredState(cred.DesiredState.String)); err != nil {
		return registryclient.Target{}, err
	}
	server, found, err := db.Optional(r.s.q.GetCredentialServer(ctx, tx, r.id))
	if err != nil {
		return registryclient.Target{}, db.TranslateError(err, credential.Type(), code)
	}
	if !found {
		return registryclient.Target{}, credential.ServesNothing()
	}
	if err := credential.CheckRegistryLinkable(code, lifecycle.State(server.State), lifecycle.DesiredState(server.DesiredState.String)); err != nil {
		return registryclient.Target{}, err
	}
	settings, err := entityext.NewSettings(server.Settings)
	if err != nil {
		return registryclient.Target{}, err
	}
	secretJSON, err := r.s.secrets.Decrypt(ctx, cred.Secret)
	if err != nil {
		return registryclient.Target{}, fmt.Errorf("decrypt the credential %s: %w", r.id, err)
	}
	login, err := registryclient.NewCredential(cred.Type, cred.Settings, json.RawMessage(secretJSON))
	if err != nil {
		return registryclient.Target{}, fmt.Errorf("the credential %s: %w", r.id, err)
	}
	return registryclient.Target{Registry: server.ID, CredentialUpdatedAt: cred.UpdatedAt.Time, Type: server.Type, URL: server.Url, SSLVerify: server.SslVerify, ServerSettings: settings, Credential: login}, nil
}

// ReplaceAccess replaces the namespaces the credential reaches with the namespaces of the
// server the check read, and returns the credential. A credential that serves another server
// by now, or was changed since the check, is a conflict. A name no namespace of the server
// has, and a namespace whose purge is requested, are left out. The gate is the UPDATE of the
// credential, and the audit entry names the credential.
func (s *Store) ReplaceAccess(ctx context.Context, id entity.CredentialID, checked credential.Checked, names []string) (credential.Credential, error) {
	return pipeline.Write(ctx, s.std.Pipeline, replaceAccess{s: s, id: id, checked: checked, names: names})
}

// replaceAccess is the write of ReplaceAccess.
type replaceAccess struct {
	s       *Store
	id      entity.CredentialID
	checked credential.Checked
	names   []string
}

func (w replaceAccess) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: credential.CheckOperation(), ID: w.id.Runtime()}
}

func (w replaceAccess) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (credential.Credential, error) {
	code := errcode.Update
	cred, found, err := db.Optional(w.s.q.LockCredential(ctx, tx, w.id))
	if err != nil {
		return credential.Credential{}, db.TranslateError(err, credential.Type(), code)
	}
	if !found {
		return credential.Credential{}, credential.CredentialNotFound(code, w.id)
	}
	if err := credential.CheckCredentialLinkable(code, lifecycle.State(cred.State), lifecycle.DesiredState(cred.DesiredState.String)); err != nil {
		return credential.Credential{}, err
	}
	server, found, err := db.Optional(w.s.q.GetCredentialServer(ctx, tx, w.id))
	if err != nil {
		return credential.Credential{}, db.TranslateError(err, credential.Type(), code)
	}
	if !found {
		return credential.Credential{}, credential.ServesNothing()
	}
	if server.ID != w.checked.Registry || !cred.UpdatedAt.Time.Equal(w.checked.UpdatedAt) {
		return credential.Credential{}, credential.ServerChanged()
	}
	if err := w.s.q.DeleteCredentialAccess(ctx, tx, w.id); err != nil {
		return credential.Credential{}, db.TranslateError(err, credential.Type(), code)
	}
	if len(w.names) > 0 {
		if _, err := w.s.q.InsertCredentialAccess(ctx, tx, sqlgen.InsertCredentialAccessParams{CredentialID: w.id, RegistryID: server.ID, Names: w.names}); err != nil {
			return credential.Credential{}, db.TranslateError(err, credential.Type(), code)
		}
	}
	return w.s.rows.Read(ctx, tx, w.id, code)
}

func (w replaceAccess) AuditTargets(credential.Credential) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}
