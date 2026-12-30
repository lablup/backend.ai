package userstore

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/user/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	// Pools is the primary pool, which every write uses, and the standby pool a read
	// declared ReadStandby may use.
	Pools   *db.Pools
	Gate    *rbacstore.Gate
	Audit   audit.Recorder
	Graph   *graph.Writer
	History *history.Writer
	// Positions records the write positions after the commit of a write.
	Positions *writepos.Recorder
	// Wakeup is told after the commit of a request that a reconciler has to act on.
	Wakeup standard.Waker
	// Hasher hashes the password of a create and a reset.
	Hasher user.PasswordHasher
}

// Store runs the operations of the user entity. Build it with New.
type Store struct {
	std      standard.Env
	rows     userRows
	global   entity.RuntimeID
	public   entity.RuntimeID
	gate     *rbacstore.Gate
	graph    *graph.Writer
	roster   *pipeline.Roster
	history  *history.Writer
	uses     *ingressuse.Writer
	hasher   user.PasswordHasher
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[user.User]
	orders   search.OrderMap[user.OrderField]
	// candidates list the related rows of a scoped search.
	candidates candidates
}

// New returns the Store. It builds the sqlc queries and the searcher of the table.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("user store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("user store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("user store: Audit is required")
	case d.Graph == nil:
		return nil, errors.New("user store: Graph is required")
	case d.History == nil:
		return nil, errors.New("user store: History is required")
	case d.Positions == nil:
		return nil, errors.New("user store: Positions is required")
	case d.Hasher == nil:
		return nil, errors.New("user store: Hasher is required")
	case d.Wakeup == nil:
		return nil, errors.New("user store: Wakeup is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.Users,
		Entity:    user.Type(),
		ID:        schema.UsersID,
		CreatedAt: schema.UsersCreatedAt,
	})
	if err != nil {
		return nil, err
	}
	cands, err := newCandidates()
	if err != nil {
		return nil, err
	}
	env := pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}
	s := &Store{
		std:        standard.Env{Pipeline: env, History: d.History, Wakeup: d.Wakeup},
		global:     d.Gate.GlobalID(),
		public:     d.Gate.PublicID(),
		gate:       d.Gate,
		graph:      d.Graph,
		roster:     pipeline.NewRoster(d.Graph),
		history:    d.History,
		hasher:     d.Hasher,
		q:          sqlgen.New(),
		uses:       ingressuse.New(),
		spec:       spec,
		searcher:   search.New(spec, userScanner{}),
		candidates: cands,
		orders: search.OrderMap[user.OrderField]{
			user.OrderCreatedAt: search.Col(schema.UsersCreatedAt),
			user.OrderUpdatedAt: search.Col(schema.UsersUpdatedAt),
			user.OrderUsername:  search.Col(schema.UsersUsername),
			user.OrderEmail:     search.Col(schema.UsersEmail),
		},
	}
	s.rows = userRows{s: s}
	return s, nil
}

// toUser converts a row of a query. The row types of the queries have the same fields.
func toUser(r sqlgen.GetUserRow) user.User {
	u := user.User{
		ID:               r.ID,
		Username:         r.Username,
		Email:            r.Email,
		Role:             user.Role(r.Role),
		DomainID:         r.DomainID,
		ResourcePolicyID: r.ResourcePolicyID,
		StoragePolicyID:  r.StoragePolicyID,
		StorageProfileID: r.StorageProfileID,
		SessionProfileID: r.SessionProfileID,
		IsActive:         r.IsActive,
		EmailVerified:    r.EmailVerified,
		AllowedClientIPs: r.AllowedClientIps,
		TOTP:             user.TOTP{Activated: r.TotpActivated},
		DesiredState:     lifecycle.DesiredState(r.DesiredState.String),
		State:            lifecycle.State(r.State),
		CreatedAt:        r.CreatedAt.Time,
		UpdatedAt:        r.UpdatedAt.Time,
	}
	if r.Password.Valid {
		u.Password = &user.Password{ChangeRequired: r.NeedPasswordChange, ChangedAt: r.PasswordChangedAt.Time}
	}
	if r.TotpActivatedAt.Valid {
		t := r.TotpActivatedAt.Time
		u.TOTP.ActivatedAt = &t
	}
	u.FullName, u.Description, u.IntegrationName = optText(r.FullName), optText(r.Description), optText(r.IntegrationName)
	u.ContainerUID, u.ContainerMainGID = optInt(r.ContainerUid), optInt(r.ContainerMainGid)
	return u
}

func optText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

func optInt(i pgtype.Int4) *int32 {
	if !i.Valid {
		return nil
	}
	v := i.Int32
	return &v
}

// searchColumns are the columns userScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.UsersID, schema.UsersUsername, schema.UsersEmail, schema.UsersPassword, schema.UsersNeedPasswordChange,
		schema.UsersPasswordChangedAt, schema.UsersFullName, schema.UsersDescription, schema.UsersIntegrationName,
		schema.UsersRole, schema.UsersDomainID, schema.UsersResourcePolicyID, schema.UsersStoragePolicyID,
		schema.UsersStorageProfileID, schema.UsersSessionProfileID, schema.UsersIsActive, schema.UsersEmailVerified,
		schema.UsersAllowedClientIps, schema.UsersTotpActivated, schema.UsersTotpActivatedAt,
		schema.UsersContainerUid, schema.UsersContainerMainGid,
		schema.UsersDesiredState, schema.UsersState, schema.UsersCreatedAt, schema.UsersUpdatedAt,
	}
}

// userScanner reads a row of users. The password hash is read to tell whether there is one
// and is not kept.
type userScanner struct{}

func (userScanner) Scan(r search.Row) (user.User, error) {
	var u user.User
	var password, desired *string
	var needChange bool
	var changedAt time.Time
	var role, state string
	if err := r.Scan(&u.ID, &u.Username, &u.Email, &password, &needChange, &changedAt, &u.FullName, &u.Description,
		&u.IntegrationName, &role, &u.DomainID, &u.ResourcePolicyID, &u.StoragePolicyID, &u.StorageProfileID,
		&u.SessionProfileID, &u.IsActive, &u.EmailVerified, &u.AllowedClientIPs, &u.TOTP.Activated, &u.TOTP.ActivatedAt,
		&u.ContainerUID, &u.ContainerMainGID, &desired, &state, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return user.User{}, err
	}
	if password != nil {
		u.Password = &user.Password{ChangeRequired: needChange, ChangedAt: changedAt}
	}
	if desired != nil {
		u.DesiredState = lifecycle.DesiredState(*desired)
	}
	u.Role, u.State = user.Role(role), lifecycle.State(state)
	return u, nil
}
