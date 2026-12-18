package usertokenstore

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/usertoken/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store runs the operations of the user tokens. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[usertoken.Token]
	orders   search.OrderMap[usertoken.OrderField]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("user token store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("user token store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("user token store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("user token store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.UserTokens,
		Entity:    usertoken.Type(),
		ID:        schema.UserTokensID,
		CreatedAt: schema.UserTokensCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.UserTokensUserID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[usertoken.OrderField]{
			usertoken.OrderCreatedAt: search.Col(schema.UserTokensCreatedAt),
		},
	}, nil
}

func tokenID(id uuid.UUID) entity.UserTokenID {
	return entity.NewFieldID[entity.UserTokenKind](id)
}

// columns are the columns scanner reads, in order. The token hash is not among them.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.UserTokensID, schema.UserTokensUserID, schema.UserTokensKind, schema.UserTokensName,
		schema.UserTokensExpiresAt, schema.UserTokensLastUsedAt, schema.UserTokensRevokedAt, schema.UserTokensCreatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (usertoken.Token, error) {
	var t usertoken.Token
	var id uuid.UUID
	var kind string
	if err := r.Scan(&id, &t.UserID, &kind, &t.Name, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.CreatedAt); err != nil {
		return usertoken.Token{}, err
	}
	t.ID, t.Kind = tokenID(id), usertoken.Kind(kind)
	return t, nil
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// tokenOf converts a row of user_tokens.
func tokenOf(r sqlgen.GetUserTokenRow) usertoken.Token {
	return usertoken.Token{
		ID: tokenID(r.ID), UserID: r.UserID, Kind: usertoken.Kind(r.Kind), Name: r.Name,
		ExpiresAt: r.ExpiresAt.Time, LastUsedAt: timePtr(r.LastUsedAt), RevokedAt: timePtr(r.RevokedAt), CreatedAt: r.CreatedAt.Time,
	}
}

func (s *Store) searchQuery(in usertoken.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: columns(), Skip: in.Skip}, nil
}

// GlobalSearch reads one page of the tokens of every user. The gate is the global READ of the
// tokens.
func (s *Store) GlobalSearch(ctx context.Context, in usertoken.SearchInput) (query.Result[usertoken.Token], error) {
	if err := denyActingAs(ctx, errcode.Search); err != nil {
		return query.Result[usertoken.Token]{}, err
	}
	return pipeline.Read(ctx, s.env, globalRead{s: s, in: in})
}

type globalRead struct {
	s  *Store
	in usertoken.SearchInput
}

func (globalRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: usertoken.SearchOperation()}
}

func (globalRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r globalRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[usertoken.Token], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[usertoken.Token]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}

// ScopedSearch reads the tokens of the users of in.UserIDs. The permission is the READ of each
// user, or the global read of the tokens when it does not pass (rbac.FieldRequirement). A user
// who may not read another user is refused.
func (s *Store) ScopedSearch(ctx context.Context, in usertoken.ScopedSearchInput) (query.Result[usertoken.Token], error) {
	if err := denyActingAs(ctx, errcode.Search); err != nil {
		return query.Result[usertoken.Token]{}, err
	}
	if err := in.Validate(); err != nil {
		return query.Result[usertoken.Token]{}, err
	}
	return pipeline.Read(ctx, s.env, scopedRead{s: s, in: in.SearchInput, owners: in.UserIDs})
}

// MySearch reads the tokens of the acting user.
func (s *Store) MySearch(ctx context.Context, in usertoken.SearchInput) (query.Result[usertoken.Token], error) {
	u, ok := requestUser(ctx)
	if !ok {
		return query.Result[usertoken.Token]{}, noActor(errcode.Search)
	}
	return s.ScopedSearch(ctx, usertoken.ScopedSearchInput{UserIDs: []entity.UserID{u}, SearchInput: in})
}

type scopedRead struct {
	s      *Store
	in     usertoken.SearchInput
	owners []entity.UserID
}

func (r scopedRead) Requirement() rbac.Requirement {
	req := rbac.FieldRequirement{Global: usertoken.SearchOperation()}
	for _, o := range r.owners {
		req.Owners = append(req.Owners, rbac.SingleRequirement{Op: usertoken.ScopedSearchOperation(), ID: o.Runtime()})
	}
	return req
}

func (scopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[usertoken.Token], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[usertoken.Token]{}, err
	}
	scopes := make([]entity.RuntimeID, len(r.owners))
	for i, o := range r.owners {
		scopes[i] = o.Runtime()
	}
	return r.s.searcher.Scoped(ctx, tx, scopes, q)
}

// tokenOwner is the user of a token and the system role of the user.
type tokenOwner struct {
	ID   entity.RuntimeID
	Role string
}

// ownerIn reads the user of a token and the system role of the user in the transaction. A token
// that does not exist has the zero entity.RuntimeID.
func (s *Store) ownerIn(ctx context.Context, tx pgx.Tx, id entity.UserTokenID, op errcode.Operation) (tokenOwner, error) {
	rows, err := s.q.ListUserTokenOwners(ctx, tx, []uuid.UUID{id.UUID()})
	if err != nil {
		return tokenOwner{}, db.TranslateError(err, usertoken.Type(), op)
	}
	if len(rows) == 0 {
		return tokenOwner{}, nil
	}
	return tokenOwner{ID: rows[0].UserID.Runtime(), Role: rows[0].Role}, nil
}
