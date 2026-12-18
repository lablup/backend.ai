package loginstore

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools *db.Pools
}

// Store runs the operations of the login. Build it with New.
type Store struct {
	pools *db.Pools
	env   pipeline.Env
	q     *sqlgen.Queries
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	if d.Pools == nil {
		return nil, errors.New("login store: Pools is required")
	}
	return &Store{pools: d.Pools, env: pipeline.Env{Pools: d.Pools}, q: sqlgen.New()}, nil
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

type instanceRow interface {
	sqlgen.ListEnabledAuthProvidersRow | sqlgen.LookupAuthProviderBySlugRow | sqlgen.LookupAuthProviderByIDRow
}

func instanceOf[R instanceRow](r R) (login.Instance, error) {
	v := sqlgen.ListEnabledAuthProvidersRow(r)
	settings, err := entityext.NewSettings(v.Settings)
	if err != nil {
		return login.Instance{}, fmt.Errorf("the settings of the instance %q: %w", v.Slug, err)
	}
	return login.Instance{
		ID: v.ID, Slug: v.Slug, Name: v.Name, Kind: v.Kind, Enabled: v.Enabled,
		RequireSecondFactor: v.RequireSecondFactor, EmailDomains: v.EmailDomains, Settings: settings,
	}, nil
}

// Instances lists the instances that are enabled, in the order of their rank.
func (s *Store) Instances(ctx context.Context) ([]login.Instance, error) {
	rows, err := s.q.ListEnabledAuthProviders(ctx, s.pools.Primary())
	if err != nil {
		return nil, fmt.Errorf("login store: list the instances: %w", err)
	}
	out := make([]login.Instance, 0, len(rows))
	for _, r := range rows {
		inst, err := instanceOf(r)
		if err != nil {
			return nil, fmt.Errorf("login store: %w", err)
		}
		out = append(out, inst)
	}
	return out, nil
}

// InstanceBySlug reads an instance, enabled or not.
func (s *Store) InstanceBySlug(ctx context.Context, slug string) (login.Instance, bool, error) {
	rows, err := s.q.LookupAuthProviderBySlug(ctx, s.pools.Primary(), slug)
	if err != nil {
		return login.Instance{}, false, fmt.Errorf("login store: read an instance: %w", err)
	}
	if len(rows) == 0 {
		return login.Instance{}, false, nil
	}
	inst, err := instanceOf(rows[0])
	if err != nil {
		return login.Instance{}, false, fmt.Errorf("login store: %w", err)
	}
	return inst, true, nil
}

// InstanceByID reads an instance, enabled or not.
func (s *Store) InstanceByID(ctx context.Context, id entity.AuthProviderID) (login.Instance, bool, error) {
	rows, err := s.q.LookupAuthProviderByID(ctx, s.pools.Primary(), id)
	if err != nil {
		return login.Instance{}, false, fmt.Errorf("login store: read an instance: %w", err)
	}
	if len(rows) == 0 {
		return login.Instance{}, false, nil
	}
	inst, err := instanceOf(rows[0])
	if err != nil {
		return login.Instance{}, false, fmt.Errorf("login store: %w", err)
	}
	return inst, true, nil
}

type userRow interface {
	sqlgen.LookupLoginUserByNameRow | sqlgen.LookupLoginUserByIDRow
}

func factsOf[R userRow](r R) login.Facts {
	v := sqlgen.LookupLoginUserByNameRow(r)
	f := login.Facts{
		ID: v.ID, DomainID: v.DomainID, IsSuperadmin: v.Role == login.Superadmin,
		Active: v.Active.Bool, NeedPasswordChange: v.NeedPasswordChange, TOTPActivated: v.TotpActivated,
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

// UserByName reads the user whose email or username is name, compared as it is stored. The email
// wins when two users match.
func (s *Store) UserByName(ctx context.Context, name string) (login.Facts, bool, error) {
	rows, err := s.q.LookupLoginUserByName(ctx, s.pools.Primary(), name)
	if err != nil {
		return login.Facts{}, false, fmt.Errorf("login store: read a user by name: %w", err)
	}
	if len(rows) == 0 {
		return login.Facts{}, false, nil
	}
	return factsOf(rows[0]), true, nil
}

// UserByID reads a user.
func (s *Store) UserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error) {
	rows, err := s.q.LookupLoginUserByID(ctx, s.pools.Primary(), id)
	if err != nil {
		return login.Facts{}, false, fmt.Errorf("login store: read a user: %w", err)
	}
	if len(rows) == 0 {
		return login.Facts{}, false, nil
	}
	return factsOf(rows[0]), true, nil
}
