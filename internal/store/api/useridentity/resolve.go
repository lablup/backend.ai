package useridentitystore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/useridentity/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// resolveWrite is the write of Resolve.
type resolveWrite struct {
	s       *Store
	in      useridentity.ResolveInput
	started time.Time
}

func (w *resolveWrite) Write(ctx context.Context, tx pgx.Tx) (outcome, error) {
	w.started = time.Now()
	s, id := w.s, w.in.Identity
	p, err := s.provider(ctx, tx, w.in.Provider)
	if err != nil {
		return outcome{}, err
	}
	if err := s.lock(ctx, tx, "identity", p.ID.String(), id.Issuer, id.Subject); err != nil {
		return outcome{}, err
	}
	linked, found, err := db.Optional(s.q.LockUserIdentity(ctx, tx, sqlgen.LockUserIdentityParams{
		AuthProviderID: p.ID, Issuer: id.Issuer, Subject: id.Subject,
	}))
	if err != nil {
		return outcome{}, db.TranslateError(err, user.Type(), errcode.Read)
	}
	if found {
		return w.existing(ctx, tx, member{p: p, id: id, user: linked.UserID}, linked.ID)
	}
	switch p.Provisioning {
	case useridentity.Deny:
		return outcome{}, useridentity.ErrDenied
	case useridentity.ReauthLink:
		prompt := useridentity.Prompt{Issuer: id.Issuer, AccountName: id.AccountName()}
		return outcome{result: useridentity.Result{Kind: useridentity.KindLinkRequired, Account: prompt}}, nil
	case useridentity.TrustedEmailLink:
		return w.trustedEmail(ctx, tx, p)
	case useridentity.Create:
		return w.create(ctx, tx, p)
	}
	return outcome{}, useridentity.ErrDenied
}

// existing is the login of the user the identity is linked to; row is the id of the identity.
func (w *resolveWrite) existing(ctx context.Context, tx pgx.Tx, m member, row uuid.UUID) (outcome, error) {
	s := w.s
	acc, err := s.account(ctx, tx, m.p.ID, m.user)
	if err != nil {
		return outcome{}, err
	}
	if err := acc.CheckLogin(); err != nil {
		return outcome{}, err
	}
	m.domain = acc.DomainID
	if err := s.touch(ctx, tx, row, m.id); err != nil {
		return outcome{}, err
	}
	if err := s.sync(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	return outcome{result: useridentity.Result{Kind: useridentity.KindExisting, UserID: m.user}}, nil
}

// trustedEmail links the user that has the verified email of the identity.
func (w *resolveWrite) trustedEmail(ctx context.Context, tx pgx.Tx, p useridentity.Provider) (outcome, error) {
	s, id := w.s, w.in.Identity
	if !p.TrustsEmail(id) {
		return outcome{}, useridentity.ErrDenied
	}
	owner, found, err := db.Optional(s.q.FindUserByEmail(ctx, tx, id.Profile.Email))
	if err != nil {
		return outcome{}, db.TranslateError(err, user.Type(), errcode.Read)
	}
	if !found {
		return outcome{}, useridentity.ErrDenied
	}
	acc, err := s.account(ctx, tx, p.ID, owner)
	if err != nil {
		return outcome{}, err
	}
	if err := acc.CheckLinkable(); err != nil {
		return outcome{}, err
	}
	m := member{p: p, id: id, user: owner, domain: acc.DomainID}
	if err := s.link(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	if err := s.sync(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	return outcome{result: useridentity.Result{Kind: useridentity.KindLinked, UserID: owner}}, nil
}

// create makes the user of a first login. A username or an email that belongs to a user is a
// conflict and creates nothing.
func (w *resolveWrite) create(ctx context.Context, tx pgx.Tx, p useridentity.Provider) (outcome, error) {
	s, id := w.s, w.in.Identity
	nu, err := p.NewUser(id)
	if err != nil {
		return outcome{}, err
	}
	if err := s.lock(ctx, tx, "username", nu.Username); err != nil {
		return outcome{}, err
	}
	if err := s.lock(ctx, tx, "email", nu.Email); err != nil {
		return outcome{}, err
	}
	taken, err := s.q.NameTaken(ctx, tx, sqlgen.NameTakenParams{Username: nu.Username, Email: nu.Email})
	if err != nil {
		return outcome{}, db.TranslateError(err, user.Type(), errcode.Read)
	}
	if taken {
		return outcome{}, useridentity.ErrConflict
	}
	u, err := s.users.CreateLoginUser(ctx, tx, createInput(p, id, nu))
	if err != nil {
		return outcome{}, err
	}
	m := member{p: p, id: id, user: u.ID, domain: u.DomainID}
	if err := s.link(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	if err := w.record(ctx, tx, p.Slug, u); err != nil {
		return outcome{}, err
	}
	if err := s.sync(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	return outcome{result: useridentity.Result{Kind: useridentity.KindCreated, UserID: u.ID}, pending: !nu.Active}, nil
}

// createInput is the input of the creation of an administrator with the values of the template.
func createInput(p useridentity.Provider, id useridentity.Identity, nu useridentity.NewUser) user.CreateInput {
	in := user.CreateInput{
		DomainID:         *p.Template.DomainID,
		Email:            nu.Email,
		Username:         nu.Username,
		Role:             user.Role(nu.Role),
		IsActive:         nu.Active,
		EmailVerified:    id.Profile.EmailVerified,
		ResourcePolicyID: p.Template.ResourcePolicyID,
	}
	if nu.FullName != "" {
		in.FullName = &nu.FullName
	}
	return in
}

// record writes the audit entry of the creation. The new user is the requester and the user it
// acted as: the first login is what made it.
func (w *resolveWrite) record(ctx context.Context, tx pgx.Tx, slug string, u user.User) error {
	requestID, ok := requestctx.RequestIDFrom(ctx)
	if !ok {
		return errcode.NewSystem("audit", errcode.Create, errcode.Internal).WithMsg("the request has no request id")
	}
	clientIP, ok := requestctx.ClientIPFrom(ctx)
	if !ok {
		return errcode.NewSystem("audit", errcode.Create, errcode.Internal).WithMsg("the request has no client address")
	}
	actionID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return w.s.audit.Record(ctx, tx, audit.Entry{
		Operation:   user.CreateOperation().Operation,
		Kind:        audit.KindScope,
		ActionID:    actionID,
		StartedAt:   w.started,
		Duration:    time.Since(w.started),
		Requester:   u.ID,
		ActedAs:     u.ID,
		RequestID:   requestID,
		ClientIP:    clientIP,
		Targets:     []entity.RuntimeID{u.ID.Runtime()},
		Scopes:      []entity.RuntimeID{u.DomainID.Runtime()},
		Result:      audit.Succeeded,
		Description: "Success (first login through the login method instance " + slug + ")",
	})
}

// linkWrite is the write of Link.
type linkWrite struct {
	s  *Store
	in useridentity.LinkInput
}

func (w *linkWrite) Write(ctx context.Context, tx pgx.Tx) (outcome, error) {
	s, id := w.s, w.in.Identity
	p, err := s.provider(ctx, tx, w.in.Provider)
	if err != nil {
		return outcome{}, err
	}
	if p.Provisioning != useridentity.ReauthLink {
		return outcome{}, useridentity.ErrDenied
	}
	if err := s.lock(ctx, tx, "identity", p.ID.String(), id.Issuer, id.Subject); err != nil {
		return outcome{}, err
	}
	linked, found, err := db.Optional(s.q.LockUserIdentity(ctx, tx, sqlgen.LockUserIdentityParams{
		AuthProviderID: p.ID, Issuer: id.Issuer, Subject: id.Subject,
	}))
	if err != nil {
		return outcome{}, db.TranslateError(err, user.Type(), errcode.Read)
	}
	acc, err := s.account(ctx, tx, p.ID, w.in.User)
	if err != nil {
		return outcome{}, err
	}
	m := member{p: p, id: id, user: w.in.User, domain: acc.DomainID}
	if found {
		return w.again(ctx, tx, m, linked)
	}
	if err := acc.CheckLinkable(); err != nil {
		return outcome{}, err
	}
	if err := s.link(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	return w.done(ctx, tx, m, useridentity.KindLinked)
}

// again is a Link of an identity that is linked already: to the same user it is a login, to
// another user it is rejected.
func (w *linkWrite) again(ctx context.Context, tx pgx.Tx, m member, linked sqlgen.LockUserIdentityRow) (outcome, error) {
	if linked.UserID != m.user {
		return outcome{}, useridentity.ErrDenied
	}
	acc, err := w.s.account(ctx, tx, m.p.ID, m.user)
	if err != nil {
		return outcome{}, err
	}
	if err := acc.CheckLogin(); err != nil {
		return outcome{}, err
	}
	if err := w.s.touch(ctx, tx, linked.ID, m.id); err != nil {
		return outcome{}, err
	}
	return w.done(ctx, tx, m, useridentity.KindExisting)
}

func (w *linkWrite) done(ctx context.Context, tx pgx.Tx, m member, kind useridentity.Kind) (outcome, error) {
	if err := w.s.sync(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	return outcome{result: useridentity.Result{Kind: kind, UserID: m.user}}, nil
}
