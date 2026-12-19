package loginstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools *db.Pools
	// Gate gives ReadPublic the public scope.
	Gate *rbacstore.Gate
	// Audit writes the audit entry of a login write.
	Audit audit.Recorder
	// Positions records the write position of the user of a login write.
	Positions *writepos.Recorder
	// Carry encrypts `login_challenges.carry`. Its associated data has the id of the row
	// (secretcol.NewRowBound).
	Carry *secretcol.Column
	// TOTPKey encrypts `users.totp_key`.
	TOTPKey *secretcol.Column
	// ProviderSecret decrypts `auth_providers.secret`.
	ProviderSecret *secretcol.Column
	// IDToken encrypts `login_sessions.id_token`. Its associated data has the id of the row.
	IDToken *secretcol.Column
}

// Store runs the operations of the login. Build it with New.
type Store struct {
	env     pipeline.Env
	q       *sqlgen.Queries
	carry   *secretcol.Column
	totpKey *secretcol.Column
	// providerSecret and idToken are the secret columns of an instance and of a session. The
	// carry and the ID token are tied to their row.
	providerSecret, idToken *secretcol.Column
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	if d.Pools == nil {
		return nil, errors.New("login store: Pools is required")
	}
	if d.Gate == nil {
		return nil, errors.New("login store: Gate is required")
	}
	if d.Audit == nil {
		return nil, errors.New("login store: Audit is required")
	}
	if d.Positions == nil {
		return nil, errors.New("login store: Positions is required")
	}
	switch {
	case d.Carry == nil || !d.Carry.RowBound():
		return nil, errors.New("login store: Carry is required and tied to its row")
	case d.TOTPKey == nil || d.TOTPKey.RowBound():
		return nil, errors.New("login store: TOTPKey is required and not tied to a row")
	case d.ProviderSecret == nil || d.ProviderSecret.RowBound():
		return nil, errors.New("login store: ProviderSecret is required and not tied to a row")
	case d.IDToken == nil || !d.IDToken.RowBound():
		return nil, errors.New("login store: IDToken is required and tied to its row")
	}
	return &Store{
		env: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, q: sqlgen.New(),
		carry: d.Carry, totpKey: d.TOTPKey, providerSecret: d.ProviderSecret, idToken: d.IDToken,
	}, nil
}

// found is the result of a read that may match no row.
type found[T any] struct {
	v  T
	ok bool
}

func timestamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

func sessionID(id uuid.UUID) entity.LoginSessionID {
	return entity.NewFieldID[entity.LoginSessionKind](id)
}

// inet is the address as an inet column holds it: an IPv4-mapped IPv6 address is the IPv4 one.
func inet(a *netip.Addr) *netip.Addr {
	if a == nil {
		return nil
	}
	v := a.Unmap()
	return &v
}

// instanceRow is a row of the reads of the instances.
type instanceRow interface {
	sqlgen.ListEnabledAuthProvidersRow | sqlgen.LookupAuthProviderBySlugRow | sqlgen.LookupAuthProviderByIDRow
}

// instanceOf makes the instance of a row, with its secret decrypted.
func instanceOf[R instanceRow](ctx context.Context, col *secretcol.Column, r R) (login.Instance, error) {
	v := sqlgen.ListEnabledAuthProvidersRow(r)
	inst := login.Instance{
		ID: v.ID, Slug: v.Slug, Name: v.Name, Kind: v.Kind, Enabled: v.Enabled,
		RequireSecondFactor: v.RequireSecondFactor, AllowedACRs: v.AllowedAcrs, EmailDomains: v.EmailDomains, Settings: v.Settings,
	}
	if v.Secret.Valid {
		plain, err := col.Decrypt(ctx, v.Secret.String)
		if err != nil {
			return login.Instance{}, fmt.Errorf("decrypt the secret of the instance %q: %w", v.Slug, err)
		}
		inst.Secret = json.RawMessage(plain)
	}
	return inst, nil
}

func candidateOf(r sqlgen.LookupLoginUserByNameRow) login.Candidate {
	facts := factsOf(sqlgen.LookupLoginUserByIDRow{
		ID: r.ID, DomainID: r.DomainID, Email: r.Email, Role: r.Role, Password: r.Password, Active: r.Active, Ready: r.Ready,
		EmailVerified: r.EmailVerified, NeedPasswordChange: r.NeedPasswordChange, TotpActivated: r.TotpActivated, MaxConcurrentLogins: r.MaxConcurrentLogins,
	})
	return login.Candidate{Facts: facts, ExactEmail: r.ExactEmail, ExactUsername: r.ExactUsername}
}

func factsOf(v sqlgen.LookupLoginUserByIDRow) login.Facts {
	f := login.Facts{
		ID: v.ID, DomainID: v.DomainID, Email: v.Email, IsSuperadmin: v.Role == login.Superadmin,
		Active: v.Active, Ready: v.Ready, EmailVerified: v.EmailVerified, NeedPasswordChange: v.NeedPasswordChange, TOTPActivated: v.TotpActivated,
	}
	if v.Password.Valid {
		hash := v.Password.String
		f.PasswordHash = &hash
	}
	if v.MaxConcurrentLogins.Valid {
		n := v.MaxConcurrentLogins.Int32
		f.MaxConcurrentLogins = &n
	}
	return f
}
