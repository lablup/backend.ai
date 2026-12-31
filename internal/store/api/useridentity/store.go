package useridentitystore

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/useridentity/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// UserCreator makes the user of a first login in the transaction of the caller. userstore.Store
// implements it (CreateLoginUser).
type UserCreator interface {
	CreateLoginUser(ctx context.Context, tx pgx.Tx, in user.CreateInput) (user.User, error)
}

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools *db.Pools
	Audit audit.Recorder
	// Positions records the write position of a login after its commit.
	Positions *writepos.Recorder
	Graph     *graph.Writer
	Users     UserCreator
	// RefreshToken encrypts `user_identities.refresh_token`. Its associated data has the id of
	// the row (secretcol.NewRowBound).
	RefreshToken *secretcol.Column
}

// Store runs the operations of the external identities. Build it with New.
type Store struct {
	env     pipeline.Env
	roster  *pipeline.Roster
	graph   *graph.Writer
	users   UserCreator
	refresh *secretcol.Column
	q       *sqlgen.Queries
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("user identity store: Pools is required")
	case d.Audit == nil:
		return nil, errors.New("user identity store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("user identity store: Positions is required")
	case d.Graph == nil:
		return nil, errors.New("user identity store: Graph is required")
	case d.Users == nil:
		return nil, errors.New("user identity store: Users is required")
	case d.RefreshToken == nil || !d.RefreshToken.RowBound():
		return nil, errors.New("user identity store: RefreshToken is required and tied to its row")
	}
	return &Store{
		env:     pipeline.Env{Pools: d.Pools, Audit: d.Audit, Positions: d.Positions},
		roster:  pipeline.NewRoster(d.Graph),
		graph:   d.Graph,
		users:   d.Users,
		refresh: d.RefreshToken,
		q:       sqlgen.New(),
	}, nil
}

// Resolve implements useridentity.Resolver. A user created inactive for the approval of an
// administrator stays: the call returns ErrApprovalPending (a UserError) after the commit.
func (s *Store) Resolve(ctx context.Context, in useridentity.ResolveInput) (useridentity.Result, error) {
	if err := in.Identity.Validate(); err != nil {
		return useridentity.Result{}, err
	}
	out, err := pipeline.WriteAsLogin(ctx, s.env, &resolveWrite{s: s, in: in})
	if err != nil {
		return useridentity.Result{}, err
	}
	if out.pending {
		return useridentity.Result{}, &useridentity.UserError{Err: useridentity.ErrApprovalPending, UserID: out.result.UserID}
	}
	return out.result, nil
}

// Link implements useridentity.Resolver.
func (s *Store) Link(ctx context.Context, in useridentity.LinkInput) (useridentity.Result, error) {
	if err := in.Identity.Validate(); err != nil {
		return useridentity.Result{}, err
	}
	out, err := pipeline.WriteAsLogin(ctx, s.env, &linkWrite{s: s, in: in})
	if err != nil {
		return useridentity.Result{}, err
	}
	return out.result, nil
}

// outcome is what a write returns: the result, and whether the user it made waits for approval.
type outcome struct {
	result  useridentity.Result
	pending bool
	// audits are the entries of the changes the write made to the entities: none for a login that
	// changed nothing.
	audits []pipeline.LoginAudit
}

// record is what the committed write is about: the user of the result, whose write position
// moves, and the audit entry.
func (o outcome) record() pipeline.LoginRecord {
	return pipeline.LoginRecord{User: o.result.UserID, Audits: o.audits}
}

// identityType is the entity type of the errors of the statements on the instance and its identities.
func identityType() entity.Type { return entity.AuthProviderKind{}.Type() }

// fail turns the error of a statement into one the Resolver defines: a unique violation is
// ErrConflict and any other error is an internal failure, never a 404, 409 or 400 of the store.
func fail(err error, t entity.Type, op errcode.Operation) error {
	switch {
	case err == nil:
		return nil
	case db.UniqueViolated(err):
		return useridentity.ErrConflict
	}
	return errcode.NewEntity(t, op, errcode.Internal).Wrap(err)
}

// lock takes the advisory lock of a key until the end of the transaction. A part is length
// prefixed in the key, so two lists of parts never make one key.
func (s *Store) lock(ctx context.Context, tx pgx.Tx, kind string, parts ...string) error {
	key := kind
	for _, p := range parts {
		key += fmt.Sprintf("/%d:%s", len(p), p)
	}
	return fail(s.q.LockKey(ctx, tx, key), identityType(), errcode.Update)
}

// lockEmail takes the advisory lock of an email address (user.EmailLockKey).
func (s *Store) lockEmail(ctx context.Context, tx pgx.Tx, email string) error {
	return fail(s.q.LockKey(ctx, tx, user.EmailLockKey(email)), identityType(), errcode.Update)
}

// provider reads the instance and its policy. An instance that is missing or disabled is ErrDenied.
func (s *Store) provider(ctx context.Context, tx pgx.Tx, id entity.AuthProviderID) (useridentity.Provider, error) {
	r, found, err := db.Optional(s.q.GetLoginProvider(ctx, tx, id))
	if err != nil {
		return useridentity.Provider{}, fail(err, identityType(), errcode.Read)
	}
	if !found || !r.Enabled {
		return useridentity.Provider{}, useridentity.ErrDenied
	}
	p := useridentity.Provider{
		ID:              r.ID,
		Slug:            r.Slug,
		Enabled:         r.Enabled,
		Provisioning:    useridentity.Provisioning(r.Provisioning),
		RequireApproval: r.RequireApproval,
		TrustEmail:      r.TrustEmail,
		EmailDomains:    r.EmailDomains,
		GroupClaim:      r.GroupClaim.String,
		Template:        useridentity.Template{DomainID: r.CreateDomainID, ResourcePolicyID: r.CreateResourcePolicyID},
	}
	return p, nil
}

// member is who the writes of one call are about: the instance, the identity and the user.
type member struct {
	p    useridentity.Provider
	id   useridentity.Identity
	user entity.UserID
	// domain is the domain of the user.
	domain entity.DomainID
	// acc is the account of the user, where the write read it.
	acc useridentity.Account
}

// account reads the facts of a user the decision uses. A user that does not exist is ErrDenied.
func (s *Store) account(ctx context.Context, tx pgx.Tx, provider entity.AuthProviderID, id entity.UserID) (useridentity.Account, error) {
	r, found, err := db.Optional(s.q.GetAccount(ctx, tx, sqlgen.GetAccountParams{AuthProviderID: provider, ID: id}))
	if err != nil {
		return useridentity.Account{}, fail(err, user.Type(), errcode.Read)
	}
	if !found {
		return useridentity.Account{}, useridentity.ErrDenied
	}
	return useridentity.Account{
		ID:             r.ID,
		DomainID:       r.DomainID,
		Superadmin:     user.Role(r.Role) == user.RoleSuperadmin,
		Active:         r.IsActive,
		Ready:          r.State == "ready",
		HasIdentity:    r.HasIdentity,
		AwaitsApproval: r.AwaitsApproval,
	}, nil
}

// token returns the stored form of a refresh token for the row of the identity. No token is NULL.
func (s *Store) token(ctx context.Context, row uuid.UUID, plain string) (pgtype.Text, error) {
	if plain == "" {
		return pgtype.Text{}, nil
	}
	enc, err := s.refresh.EncryptFor(ctx, row, plain)
	if err != nil {
		return pgtype.Text{}, errcode.NewEntity(user.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	return pgtype.Text{String: enc, Valid: true}, nil
}

// link writes the identity of the user and returns the id of its row.
func (s *Store) link(ctx context.Context, tx pgx.Tx, m member) (uuid.UUID, error) {
	row, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("make the id of the identity: %w", err)
	}
	token, err := s.token(ctx, row, m.id.RefreshToken)
	if err != nil {
		return uuid.Nil, err
	}
	err = s.q.InsertUserIdentity(ctx, tx, sqlgen.InsertUserIdentityParams{
		ID: row, AuthProviderID: m.p.ID, Issuer: m.id.Issuer, Subject: m.id.Subject, UserID: m.user, RefreshToken: token,
	})
	return row, fail(err, identityType(), errcode.Create)
}

// linkAudit is the entry of the link of an identity to a user.
func linkAudit(m member, row uuid.UUID) pipeline.LoginAudit {
	return pipeline.LoginAudit{
		Operation: user.UpdateOperation().Operation,
		Kind:      audit.KindSingleEntity,
		Targets:   []entity.RuntimeID{m.user.Runtime()},
		Detail:    fmt.Sprintf("linked the identity %s of the login method instance %s", row, m.p.Slug),
	}
}

// confirmEmail records that the user owns its email address when the IdP sends that address as
// verified. It returns the audit entry of the change, or nothing when nothing changed.
func (s *Store) confirmEmail(ctx context.Context, tx pgx.Tx, m member) ([]pipeline.LoginAudit, error) {
	if !m.id.Profile.EmailVerified {
		return nil, nil
	}
	n, err := s.q.ConfirmEmailOwnership(ctx, tx, sqlgen.ConfirmEmailOwnershipParams{ID: m.user, Email: m.id.Profile.Email})
	if err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	if n == 0 {
		return nil, nil
	}
	return []pipeline.LoginAudit{{
		Operation: user.UpdateOperation().Operation,
		Kind:      audit.KindSingleEntity,
		Targets:   []entity.RuntimeID{m.user.Runtime()},
		Detail:    "verified the ownership of the email by the login method instance " + m.p.Slug,
	}}, nil
}

// touch records a login of a linked identity: the refresh token it brought replaces the stored one.
func (s *Store) touch(ctx context.Context, tx pgx.Tx, row uuid.UUID, id useridentity.Identity) error {
	token, err := s.token(ctx, row, id.RefreshToken)
	if err != nil {
		return err
	}
	err = s.q.TouchUserIdentity(ctx, tx, sqlgen.TouchUserIdentityParams{ID: row, RefreshToken: token})
	return fail(err, identityType(), errcode.Update)
}
