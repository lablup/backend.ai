package credentialstore

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/credential"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/credential/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a credential: the row, the node and the owner scope
// (the global scope when the input has none). Record writes the first state after the graph rows.
type createSpec struct {
	s        *Store
	in       credential.CreateInput
	settings []byte
	secret   string
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (credential.Credential, error) {
	got, err := c.s.q.CreateCredential(ctx, tx, sqlgen.CreateCredentialParams{
		Name: c.in.Name, Type: c.in.Type, Settings: c.settings, Secret: c.secret,
	})
	if err != nil {
		return credential.Credential{}, db.TranslateError(err, credential.Type(), errcode.Create)
	}
	return c.s.credentialOf(ctx, got, nil)
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, v credential.Credential) error {
	return c.s.history.RecordState(ctx, tx, history.StateChange{Target: v.ID.Runtime(), To: v.State})
}

func (createSpec) Target(v credential.Credential) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(credential.Credential) []entity.RuntimeID {
	if c.in.Scope == nil {
		return []entity.RuntimeID{c.s.global}
	}
	return []entity.RuntimeID{c.in.Scope.Runtime()}
}

func (c createSpec) Preconditions() []row.Precondition {
	if c.in.Scope == nil {
		return nil
	}
	return []row.Precondition{&ownerReady{s: c.s, scope: *c.in.Scope}}
}

// ownerReady refuses a create whose owner is not ready. It reads the state of the owner with
// FOR NO KEY UPDATE, so the purge of the owner waits for the create.
type ownerReady struct {
	s     *Store
	scope credential.Scope
}

func (p *ownerReady) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	var state string
	var err error
	id := p.scope.Runtime().UUID
	switch p.scope.Kind {
	case credential.ScopeDomain:
		state, err = p.s.q.DomainState(ctx, tx, entity.NewID[entity.DomainKind](id))
	case credential.ScopeProject:
		state, err = p.s.q.ProjectState(ctx, tx, entity.NewID[entity.ProjectKind](id))
	case credential.ScopeUser:
		state, err = p.s.q.UserState(ctx, tx, entity.NewID[entity.UserKind](id))
	default:
		return true, nil
	}
	if err != nil {
		return false, db.TranslateError(err, credential.Type(), errcode.Create)
	}
	return lifecycle.State(state) != lifecycle.StateReady, nil
}

func (*ownerReady) Err() error { return credential.OwnerNotReady() }

// updateSpec is the row.Updater of the fields a user edits. A credential whose purge is
// requested is not updated: the guard names the conflict. A secret that names some of its
// fields is merged into the stored one under the lock of the row.
type updateSpec struct {
	s  *Store
	id entity.CredentialID
	in credential.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[credential.Credential], error) {
	var none row.Updated[credential.Credential]
	cur, found, err := db.Optional(u.s.q.LockCredential(ctx, tx, u.id))
	if err != nil {
		return none, db.TranslateError(err, credential.Type(), errcode.Update)
	}
	if !found || cur.DesiredState.Valid || lifecycle.State(cur.State) == lifecycle.StatePurging {
		return none, nil
	}
	kind, ok, err := credential.KindOf(cur.Type)
	if err != nil || !ok {
		return none, errcode.NewEntity(credential.Type(), errcode.Update, errcode.Internal).WithMsg("the credential has an unknown kind")
	}
	p := sqlgen.UpdateCredentialParams{ID: u.id}
	if v, ok := u.in.Name.Get(); ok {
		p.Name = pgtype.Text{String: v, Valid: true}
	}
	if raw, ok := u.in.Settings.Get(); ok {
		s, err := kind.CheckSettings(errcode.Update, raw)
		if err != nil {
			return none, err
		}
		p.Settings = s.JSON()
	}
	if u.in.Secret != nil {
		stored, err := u.mergedSecret(ctx, kind, cur.Secret)
		if err != nil {
			return none, err
		}
		p.Secret = pgtype.Text{String: stored, Valid: true}
	}
	got, err := u.s.q.UpdateCredential(ctx, tx, p)
	if err != nil {
		return none, db.TranslateError(err, credential.Type(), errcode.Update)
	}
	registry, err := u.s.registryOf(ctx, tx, u.id, errcode.Update)
	if err != nil {
		return none, err
	}
	v, err := u.s.credentialOf(ctx, got, registry)
	if err != nil {
		return none, err
	}
	return row.Updated[credential.Credential]{Value: v, Change: row.Changed}, nil
}

// mergedSecret applies the patch to the stored secret and returns the stored form of the result.
func (u updateSpec) mergedSecret(ctx context.Context, kind credential.Kind, stored string) (string, error) {
	plain, err := u.s.secrets.Decrypt(ctx, stored)
	if err != nil {
		return "", err
	}
	merged, err := kind.MergeSecret(json.RawMessage(plain), u.in.Secret)
	if err != nil {
		return "", err
	}
	return u.s.secrets.Encrypt(ctx, string(merged))
}

func (u updateSpec) Guards() []row.Guard { return []row.Guard{notPurged{s: u.s, id: u.id}} }

// notPurged holds for a credential whose purge is neither requested nor under way, and for a
// row that does not exist.
type notPurged struct {
	s  *Store
	id entity.CredentialID
}

func (g notPurged) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.s.q.GetCredential(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, credential.Type(), errcode.Update)
	}
	return !found || (!cur.DesiredState.Valid && lifecycle.State(cur.State) != lifecycle.StatePurging), nil
}

func (notPurged) Err() error { return credential.Conflicts().Update() }

// noLifetime is the soft delete and the restore a credential does not have.
type noLifetime struct{}

func (noLifetime) Update(context.Context, pgx.Tx) (row.Updated[credential.Credential], error) {
	return row.Updated[credential.Credential]{}, nil
}

func (noLifetime) Guards() []row.Guard { return nil }

// purgeRequestSpec is the row.PurgeRequester of a credential: one statement that sets
// desired_state of a ready credential. A credential whose purge is requested is returned as it
// is, Unchanged; a credential under purge is a conflict.
type purgeRequestSpec struct {
	s  *Store
	id entity.CredentialID
}

func (p purgeRequestSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[credential.Credential], error) {
	var none row.Updated[credential.Credential]
	got, found, err := db.Optional(p.s.q.RequestPurgeCredential(ctx, tx, p.id))
	if err != nil {
		return none, db.TranslateError(err, credential.Type(), errcode.Purge)
	}
	change := row.Changed
	if !found {
		if got, found, err = db.Optional(p.s.q.GetCredential(ctx, tx, p.id)); err != nil {
			return none, db.TranslateError(err, credential.Type(), errcode.Purge)
		}
		if !found {
			return none, nil
		}
		if lifecycle.DesiredState(got.DesiredState.String) != lifecycle.DesiredPurged {
			return none, credential.Conflicts().Purge()
		}
		change = row.Unchanged
	}
	registry, err := p.s.registryOf(ctx, tx, p.id, errcode.Purge)
	if err != nil {
		return none, err
	}
	v, err := p.s.credentialOf(ctx, got, registry)
	return row.Updated[credential.Credential]{Value: v, Change: change}, err
}

func (purgeRequestSpec) Guards() []row.Guard { return nil }
