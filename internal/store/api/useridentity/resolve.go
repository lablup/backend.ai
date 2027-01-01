package useridentitystore

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/useridentity/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// resolveWrite is the write of Resolve.
type resolveWrite struct {
	s  *Store
	in useridentity.ResolveInput
}

// Record implements pipeline.LoginWriter.
func (w *resolveWrite) Record(o outcome) pipeline.LoginRecord { return o.record() }

func (w *resolveWrite) Write(ctx context.Context, tx pgx.Tx) (outcome, error) {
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
		return outcome{}, fail(err, identityType(), errcode.Read)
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
	confirmed, err := s.confirmEmail(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	synced, err := s.sync(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	return outcome{result: useridentity.Result{Kind: useridentity.KindExisting, UserID: m.user}, audits: append(confirmed, synced...)}, nil
}

// trustedEmail links the user that has the verified email of the identity.
func (w *resolveWrite) trustedEmail(ctx context.Context, tx pgx.Tx, p useridentity.Provider) (outcome, error) {
	s, id := w.s, w.in.Identity
	if !p.TrustsEmail(id) {
		return outcome{}, useridentity.ErrDenied
	}
	if err := s.lockEmail(ctx, tx, id.Profile.Email); err != nil {
		return outcome{}, err
	}
	owners, err := s.q.FindUsersByEmail(ctx, tx, id.Profile.Email)
	if err != nil {
		return outcome{}, fail(err, user.Type(), errcode.Read)
	}
	switch len(owners) {
	case 0:
		return outcome{}, useridentity.ErrDenied
	case 1:
	default:
		// uq_users_email is on the exact value: users that differ in case are not one account.
		return outcome{}, useridentity.ErrConflict
	}
	owner := owners[0]
	// The lock comes first: every read of the account below sees what is committed.
	locked, found, err := db.Optional(s.q.LockEmailAccount(ctx, tx, sqlgen.LockEmailAccountParams{Email: id.Profile.Email, ID: owner}))
	if err != nil {
		return outcome{}, fail(err, user.Type(), errcode.Read)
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
	identified, err := s.q.HasExternalIdentity(ctx, tx, owner)
	if err != nil {
		return outcome{}, fail(err, identityType(), errcode.Read)
	}
	takeOver, err := useridentity.EmailAccount{
		ID: owner, EmailMatches: locked.EmailMatches, OwnershipVerified: locked.EmailOwnershipVerified, HasExternalIdentity: identified,
	}.LinkByEmail()
	if err != nil {
		return outcome{}, err
	}
	m := member{p: p, id: id, user: owner, domain: acc.DomainID}
	var takenOver []pipeline.LoginAudit
	if takeOver {
		had := credentials{password: locked.HasPassword, totp: locked.HasTotp}
		if takenOver, err = s.takeOver(ctx, tx, m, had); err != nil {
			return outcome{}, err
		}
	}
	row, err := s.link(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	confirmed, err := s.confirmEmail(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	synced, err := s.sync(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	audits := append(append([]pipeline.LoginAudit{linkAudit(m, row)}, takenOver...), confirmed...)
	return outcome{result: useridentity.Result{Kind: useridentity.KindLinked, UserID: owner}, audits: append(audits, synced...)}, nil
}

// credentials is what the row of the account held before the take over.
type credentials struct{ password, totp bool }

// takeOver removes what let anyone into the account before the link: the password, the TOTP key,
// the SSH keys, the login sessions, the CLI and personal tokens, the app access tokens and the
// logins in progress. The ownership of the email becomes verified. It returns the audit entry of the change,
// which names only what was there to remove.
func (s *Store) takeOver(ctx context.Context, tx pgx.Tx, m member, had credentials) ([]pipeline.LoginAudit, error) {
	if err := s.q.TakeOverAccount(ctx, tx, m.user); err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	sessions, err := s.q.RevokeAccountLoginSessions(ctx, tx, m.user)
	if err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	tokens, err := s.q.RevokeAccountTokens(ctx, tx, m.user)
	if err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	keys, err := s.q.DeleteAccountSSHKeys(ctx, tx, m.user)
	if err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	appTokens, err := s.q.DeleteAccountAppAccessTokens(ctx, tx, &m.user)
	if err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	challenges, err := s.q.DeleteAccountLoginChallenges(ctx, tx, &m.user)
	if err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	if err := s.q.InsertAccountRevokedHistory(ctx, tx, sqlgen.InsertAccountRevokedHistoryParams{
		UserID: m.user, DomainID: &m.domain, Reason: "ended by the first link of an external identity by email", Count: int32(sessions),
	}); err != nil {
		return nil, fail(err, user.Type(), errcode.Update)
	}
	done := []string{"verified the ownership of the email"}
	if had.password {
		done = append(done, "removed the password")
	}
	if had.totp {
		done = append(done, "removed the TOTP key")
	}
	for _, c := range []struct {
		what  string
		count int64
	}{
		{"deleted SSH keys", keys},
		{"revoked login sessions", sessions},
		{"revoked tokens", tokens},
		{"deleted logins in progress", challenges},
	} {
		if c.count > 0 {
			done = append(done, fmt.Sprintf("%s: %d", c.what, c.count))
		}
	}
	for _, id := range appTokens {
		done = append(done, "deleted ingress access token "+id.String())
	}
	return []pipeline.LoginAudit{{
		Operation: user.UpdateOperation().Operation,
		Kind:      audit.KindSingleEntity,
		Targets:   []entity.RuntimeID{m.user.Runtime()},
		Detail:    "took over the account by the link of the login method instance " + m.p.Slug + ": " + strings.Join(done, ", "),
	}}, nil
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
	if err := s.lockEmail(ctx, tx, nu.Email); err != nil {
		return outcome{}, err
	}
	taken, err := s.q.NameTaken(ctx, tx, sqlgen.NameTakenParams{Username: nu.Username, Email: nu.Email})
	if err != nil {
		return outcome{}, fail(err, user.Type(), errcode.Read)
	}
	if taken {
		return outcome{}, useridentity.ErrConflict
	}
	u, err := s.users.CreateLoginUser(ctx, tx, createInput(p, nu))
	if err != nil {
		return outcome{}, refused(err)
	}
	m := member{p: p, id: id, user: u.ID, domain: u.DomainID}
	if _, err := s.link(ctx, tx, m); err != nil {
		return outcome{}, err
	}
	synced, err := s.sync(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	return outcome{
		result:  useridentity.Result{Kind: useridentity.KindCreated, UserID: u.ID},
		pending: !nu.Active,
		audits:  append([]pipeline.LoginAudit{createAudit(p, u)}, synced...),
	}, nil
}

// refused is the error of the creation of the user: a unique violation (the translated one keeps
// the driver error) is ErrConflict. A rejection of the input (InvalidInput, NotFound, a Conflict
// that is no unique violation: a domain that is not ready, a value that does not fit) is ErrDenied
// with the reason in the message. Any other is an internal failure.
func refused(err error) error {
	if db.UniqueViolated(err) {
		return useridentity.ErrConflict
	}
	switch {
	case errcode.IsRejection(err):
		return fmt.Errorf("%w: %v", useridentity.ErrDenied, err)
	}
	return errcode.NewEntity(user.Type(), errcode.Create, errcode.Internal).Wrap(err)
}

// createInput is the input of the creation of a user with the values of the template.
func createInput(p useridentity.Provider, nu useridentity.NewUser) user.CreateInput {
	in := user.CreateInput{
		DomainID:               *p.Template.DomainID,
		Email:                  nu.Email,
		Username:               nu.Username,
		IsActive:               &nu.Active,
		EmailVerified:          &nu.EmailVerified,
		EmailOwnershipVerified: &nu.EmailOwnershipVerified,
		ResourcePolicyID:       p.Template.ResourcePolicyID,
	}
	if nu.FullName != "" {
		in.FullName = &nu.FullName
	}
	return in
}

// createAudit is the entry of the creation. The new user is the requester and the user it acted
// as (pipeline.WriteAsLogin): the first login is what made it.
func createAudit(p useridentity.Provider, u user.User) pipeline.LoginAudit {
	return pipeline.LoginAudit{
		Operation: user.CreateOperation().Operation,
		Kind:      audit.KindScope,
		Targets:   []entity.RuntimeID{u.ID.Runtime()},
		Scopes:    []entity.RuntimeID{u.DomainID.Runtime()},
		Detail:    "first login through the login method instance " + p.Slug,
	}
}

// linkWrite is the write of Link.
type linkWrite struct {
	s  *Store
	in useridentity.LinkInput
}

// Record implements pipeline.LoginWriter.
func (w *linkWrite) Record(o outcome) pipeline.LoginRecord { return o.record() }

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
		return outcome{}, fail(err, identityType(), errcode.Read)
	}
	acc, err := s.account(ctx, tx, p.ID, w.in.User)
	if err != nil {
		return outcome{}, err
	}
	m := member{p: p, id: id, user: w.in.User, domain: acc.DomainID, acc: acc}
	if found {
		return w.again(ctx, tx, m, linked)
	}
	if err := acc.CheckLinkable(); err != nil {
		return outcome{}, err
	}
	row, err := s.link(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	return w.done(ctx, tx, m, outcome{result: useridentity.Result{Kind: useridentity.KindLinked}, audits: []pipeline.LoginAudit{linkAudit(m, row)}})
}

// again is a Link of an identity that is linked already: to the same user it is a login, to
// another user it is rejected.
func (w *linkWrite) again(ctx context.Context, tx pgx.Tx, m member, linked sqlgen.LockUserIdentityRow) (outcome, error) {
	if linked.UserID != m.user {
		return outcome{}, useridentity.ErrDenied
	}
	if err := m.acc.CheckLogin(); err != nil {
		return outcome{}, err
	}
	if err := w.s.touch(ctx, tx, linked.ID, m.id); err != nil {
		return outcome{}, err
	}
	return w.done(ctx, tx, m, outcome{result: useridentity.Result{Kind: useridentity.KindExisting}})
}

// done confirms the email, syncs the memberships and completes o with the user and the entries
// of both.
func (w *linkWrite) done(ctx context.Context, tx pgx.Tx, m member, o outcome) (outcome, error) {
	confirmed, err := w.s.confirmEmail(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	synced, err := w.s.sync(ctx, tx, m)
	if err != nil {
		return outcome{}, err
	}
	o.result.UserID = m.user
	o.audits = append(append(o.audits, confirmed...), synced...)
	return o, nil
}
