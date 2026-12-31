package loginstore

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Instances lists the instances that are enabled, in the order of their rank. An instance whose
// secret is not decrypted is left out with a warning.
func (s *Store) Instances(ctx context.Context) ([]login.Instance, error) {
	return read(ctx, s, "list the instances", listInstances{s: s})
}

type listInstances struct {
	publicRead
	s *Store
}

func (r listInstances) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]login.Instance, error) {
	rows, err := r.s.q.ListEnabledAuthProviders(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make([]login.Instance, 0, len(rows))
	for _, row := range rows {
		inst, err := instanceOf(ctx, r.s.providerSecret, row)
		if err != nil {
			// One instance whose secret is not read must not take the login screen down.
			slog.WarnContext(ctx, "an instance is left out of the list: its secret is not decrypted", "slug", row.Slug, "error", err)
			continue
		}
		out = append(out, inst)
	}
	return out, nil
}

// InstanceBySlug reads an instance, enabled or not.
func (s *Store) InstanceBySlug(ctx context.Context, slug string) (login.Instance, bool, error) {
	r, err := read(ctx, s, "read an instance", instanceBySlug{s: s, slug: slug})
	return r.v, r.ok, err
}

type instanceBySlug struct {
	publicRead
	s    *Store
	slug string
}

func (r instanceBySlug) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (found[login.Instance], error) {
	rows, err := r.s.q.LookupAuthProviderBySlug(ctx, tx, r.slug)
	if err != nil || len(rows) == 0 {
		return found[login.Instance]{}, err
	}
	inst, err := instanceOf(ctx, r.s.providerSecret, rows[0])
	if err != nil {
		return found[login.Instance]{}, err
	}
	return found[login.Instance]{v: inst, ok: true}, nil
}

// InstanceByID reads an instance, enabled or not.
func (s *Store) InstanceByID(ctx context.Context, id entity.AuthProviderID) (login.Instance, bool, error) {
	r, err := read(ctx, s, "read an instance", instanceByID{s: s, id: id})
	return r.v, r.ok, err
}

type instanceByID struct {
	publicRead
	s  *Store
	id entity.AuthProviderID
}

func (r instanceByID) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (found[login.Instance], error) {
	rows, err := r.s.q.LookupAuthProviderByID(ctx, tx, r.id)
	if err != nil || len(rows) == 0 {
		return found[login.Instance]{}, err
	}
	inst, err := instanceOf(ctx, r.s.providerSecret, rows[0])
	if err != nil {
		return found[login.Instance]{}, err
	}
	return found[login.Instance]{v: inst, ok: true}, nil
}

// UserByName reads the user a name stands for (login.PickUser): the email or the username as it
// is stored, else the one user whose email is the name in lower case. A name that two users match
// in lower case only is no user.
func (s *Store) UserByName(ctx context.Context, name string) (login.Facts, bool, error) {
	r, err := read(ctx, s, "read a user by name", userByName{s: s, name: name})
	return r.v, r.ok, err
}

type userByName struct {
	publicRead
	s    *Store
	name string
}

func (r userByName) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (found[login.Facts], error) {
	rows, err := r.s.q.LookupLoginUserByName(ctx, tx, r.name)
	if err != nil || len(rows) == 0 {
		return found[login.Facts]{}, err
	}
	candidates := make([]login.Candidate, len(rows))
	for i, row := range rows {
		candidates[i] = candidateOf(row)
	}
	facts, ok := login.PickUser(candidates)
	return found[login.Facts]{v: facts, ok: ok}, nil
}

// UserByID reads a user.
func (s *Store) UserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error) {
	r, err := read(ctx, s, "read a user", userByID{s: s, id: id})
	return r.v, r.ok, err
}

type userByID struct {
	publicRead
	s  *Store
	id entity.UserID
}

func (r userByID) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (found[login.Facts], error) {
	return r.s.userFacts(ctx, tx, r.id)
}

// OwnUserByID is UserByID for a signed-in user that reads itself, as a pipeline.Read with the READ
// of the user (SelfOnly): any other user is Forbidden, except for a superadmin.
func (s *Store) OwnUserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error) {
	r, err := pipeline.Read(ctx, s.env, ownUserByID{s: s, id: id})
	if err != nil {
		return login.Facts{}, false, fmt.Errorf("login store: read the acting user: %w", err)
	}
	return r.v, r.ok, nil
}

type ownUserByID struct {
	s  *Store
	id entity.UserID
}

func (r ownUserByID) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: login.ReadTOTPUserOperation(), ID: r.id.Runtime()}
}

func (ownUserByID) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r ownUserByID) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (found[login.Facts], error) {
	return r.s.userFacts(ctx, tx, r.id)
}

// userFacts reads the user in the transaction.
func (s *Store) userFacts(ctx context.Context, tx pgx.Tx, id entity.UserID) (found[login.Facts], error) {
	rows, err := s.q.LookupLoginUserByID(ctx, tx, id)
	if err != nil || len(rows) == 0 {
		return found[login.Facts]{}, err
	}
	return found[login.Facts]{v: factsOf(rows[0]), ok: true}, nil
}

// PeekChallenge reads a challenge that has not expired and belongs to the login-start cookie,
// without using it.
func (s *Store) PeekChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error) {
	r, err := read(ctx, s, "read a challenge", peekChallenge{s: s, ref: ref, now: now})
	return r.v, r.ok, err
}

type peekChallenge struct {
	publicRead
	s   *Store
	ref login.ChallengeRef
	now time.Time
}

func (r peekChallenge) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (found[login.Challenge], error) {
	rows, err := r.s.q.GetLoginChallenge(ctx, tx, sqlgen.GetLoginChallengeParams{
		TokenHash: r.ref.TokenHash, StartCookieHash: r.ref.StartCookieHash, Now: timestamp(r.now),
	})
	if err != nil || len(rows) == 0 {
		return found[login.Challenge]{}, err
	}
	row := rows[0]
	ch, err := r.s.challengeOf(ctx, challengeRow{ID: row.ID, Provider: row.AuthProviderID, User: row.UserID, Status: row.Status, Carry: row.Carry})
	return found[login.Challenge]{v: ch, ok: err == nil}, err
}

// LookupSession reads the session of a token hash and its user on the primary, so a revoke
// applies to the next request. The bool is false when no such session exists.
func (s *Store) LookupSession(ctx context.Context, tokenHash []byte) (login.SessionCredential, bool, error) {
	r, err := read(ctx, s, "read a session", lookupSession{s: s, hash: tokenHash})
	return r.v, r.ok, err
}

type lookupSession struct {
	publicRead
	s    *Store
	hash []byte
}

func (r lookupSession) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (found[login.SessionCredential], error) {
	rows, err := r.s.q.LookupLoginSessionByToken(ctx, tx, r.hash)
	if err != nil || len(rows) == 0 {
		return found[login.SessionCredential]{}, err
	}
	return found[login.SessionCredential]{ok: true, v: sessionCredentialOf(rows[0])}, nil
}

// LookupSessionByID reads a session and its user on the primary, so a revoke applies to the next
// request. The bool is false when no such session exists.
func (s *Store) LookupSessionByID(ctx context.Context, id entity.LoginSessionID) (login.SessionCredential, bool, error) {
	r, err := read(ctx, s, "read a session", lookupSessionByID{s: s, id: id})
	return r.v, r.ok, err
}

type lookupSessionByID struct {
	publicRead
	s  *Store
	id entity.LoginSessionID
}

func (r lookupSessionByID) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) (found[login.SessionCredential], error) {
	rows, err := r.s.q.LookupLoginSessionByID(ctx, tx, r.id.UUID())
	if err != nil || len(rows) == 0 {
		return found[login.SessionCredential]{}, err
	}
	return found[login.SessionCredential]{ok: true, v: sessionCredentialOf(sqlgen.LookupLoginSessionByTokenRow(rows[0]))}, nil
}

func sessionCredentialOf(row sqlgen.LookupLoginSessionByTokenRow) login.SessionCredential {
	return login.SessionCredential{
		ID: sessionID(row.ID), UserID: row.UserID, Active: row.SessionActive, ExpiresAt: row.ExpiresAt.Time,
		LastAccessedAt: timePtr(row.LastAccessedAt), UserRole: row.Role, DomainID: row.DomainID, UserActive: row.UserActive, UserReady: row.UserReady, UserEmailVerified: row.UserEmailVerified,
		CreatedAt: row.CreatedAt.Time,
	}
}

// ActiveSessions lists the active sessions of the user, the newest first. The client address is
// masked as the history masks it.
func (s *Store) ActiveSessions(ctx context.Context, user entity.UserID, now time.Time) ([]login.SessionSummary, error) {
	return read(ctx, s, "list the sessions", activeSessions{s: s, user: user, now: now})
}

type activeSessions struct {
	publicRead
	s    *Store
	user entity.UserID
	now  time.Time
}

func (r activeSessions) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Public) ([]login.SessionSummary, error) {
	policies, err := r.s.policies(ctx, tx)
	if err != nil {
		return nil, err
	}
	return r.s.sessions(ctx, tx, sqlgen.ListActiveLoginSessionsParams{UserID: r.user, Now: timestamp(r.now)}, policies)
}
