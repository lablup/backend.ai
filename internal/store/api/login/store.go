package loginstore

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/store/api/login/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools *db.Pools
	// Positions records the write position of a user whose data a login changed.
	Positions *writepos.Recorder
}

// Store runs the operations of the login. Build it with New.
type Store struct {
	env pipeline.Env
	pos *writepos.Recorder
	q   *sqlgen.Queries
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	if d.Pools == nil {
		return nil, errors.New("login store: Pools is required")
	}
	if d.Positions == nil {
		return nil, errors.New("login store: Positions is required")
	}
	return &Store{env: pipeline.Env{Pools: d.Pools}, pos: d.Positions, q: sqlgen.New()}, nil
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
	return read(ctx, s, "list the instances", func(ctx context.Context, tx pgx.Tx) ([]login.Instance, error) {
		rows, err := s.q.ListEnabledAuthProviders(ctx, tx)
		if err != nil {
			return nil, err
		}
		out := make([]login.Instance, 0, len(rows))
		for _, r := range rows {
			inst, err := instanceOf(r)
			if err != nil {
				return nil, err
			}
			out = append(out, inst)
		}
		return out, nil
	})
}

// InstanceBySlug reads an instance, enabled or not.
func (s *Store) InstanceBySlug(ctx context.Context, slug string) (login.Instance, bool, error) {
	r, err := read(ctx, s, "read an instance", func(ctx context.Context, tx pgx.Tx) (found[login.Instance], error) {
		rows, err := s.q.LookupAuthProviderBySlug(ctx, tx, slug)
		if err != nil || len(rows) == 0 {
			return found[login.Instance]{}, err
		}
		inst, err := instanceOf(rows[0])
		return found[login.Instance]{v: inst, ok: true}, err
	})
	return r.v, r.ok, err
}

// InstanceByID reads an instance, enabled or not.
func (s *Store) InstanceByID(ctx context.Context, id entity.AuthProviderID) (login.Instance, bool, error) {
	r, err := read(ctx, s, "read an instance", func(ctx context.Context, tx pgx.Tx) (found[login.Instance], error) {
		rows, err := s.q.LookupAuthProviderByID(ctx, tx, id)
		if err != nil || len(rows) == 0 {
			return found[login.Instance]{}, err
		}
		inst, err := instanceOf(rows[0])
		return found[login.Instance]{v: inst, ok: true}, err
	})
	return r.v, r.ok, err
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
	r, err := read(ctx, s, "read a user by name", func(ctx context.Context, tx pgx.Tx) (found[login.Facts], error) {
		rows, err := s.q.LookupLoginUserByName(ctx, tx, name)
		if err != nil || len(rows) == 0 {
			return found[login.Facts]{}, err
		}
		return found[login.Facts]{v: factsOf(rows[0]), ok: true}, nil
	})
	return r.v, r.ok, err
}

// UserByID reads a user.
func (s *Store) UserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error) {
	r, err := read(ctx, s, "read a user", func(ctx context.Context, tx pgx.Tx) (found[login.Facts], error) {
		rows, err := s.q.LookupLoginUserByID(ctx, tx, id)
		if err != nil || len(rows) == 0 {
			return found[login.Facts]{}, err
		}
		return found[login.Facts]{v: factsOf(rows[0]), ok: true}, nil
	})
	return r.v, r.ok, err
}
