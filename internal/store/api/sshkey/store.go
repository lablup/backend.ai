package sshkeystore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sshkey"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/sshkey/internal/sqlgen"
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

// Store runs the operations of the SSH keys. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	spec     *search.Spec
	searcher *search.Searcher[sshkey.SSHKey]
	orders   search.OrderMap[sshkey.OrderField]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("ssh key store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("ssh key store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("ssh key store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("ssh key store: Positions is required")
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.SSHKeypairs,
		Entity:    sshkey.Type(),
		ID:        schema.SSHKeypairsID,
		CreatedAt: schema.SSHKeypairsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.SSHKeypairsUserID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions},
		q:        sqlgen.New(),
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[sshkey.OrderField]{
			sshkey.OrderCreatedAt: search.Col(schema.SSHKeypairsCreatedAt),
			sshkey.OrderUpdatedAt: search.Col(schema.SSHKeypairsUpdatedAt),
		},
	}, nil
}

func keyID(id uuid.UUID) entity.SSHKeyID { return entity.NewFieldID[entity.SSHKeyKind](id) }

// columns are the columns scanner reads, in order. The private key is not among them.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SSHKeypairsID, schema.SSHKeypairsUserID, schema.SSHKeypairsPublicKey, schema.SSHKeypairsIsDefault,
		schema.SSHKeypairsCreatedAt, schema.SSHKeypairsUpdatedAt,
	}
}

// scanner reads the columns of columns().
type scanner struct{}

func (scanner) Scan(r search.Row) (sshkey.SSHKey, error) {
	var k sshkey.SSHKey
	var id uuid.UUID
	if err := r.Scan(&id, &k.UserID, &k.PublicKey, &k.IsDefault, &k.CreatedAt, &k.UpdatedAt); err != nil {
		return sshkey.SSHKey{}, err
	}
	k.ID = keyID(id)
	return k, nil
}

func (s *Store) searchQuery(in sshkey.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	where, err := filterCond(in.Filter)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: where, Order: order, Page: in.Page, Columns: columns(), Skip: in.Skip}, nil
}

// ScopedSearch reads the keys of the users of in.UserIDs. The permission is the READ of each
// user, or the global read of the keys when it does not pass (rbac.FieldRequirement). It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, in sshkey.ScopedSearchInput) (query.Result[sshkey.SSHKey], error) {
	if err := in.Validate(); err != nil {
		return query.Result[sshkey.SSHKey]{}, err
	}
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in.SearchInput, owners: in.UserIDs})
}

// MySearch reads the keys of the acting user.
func (s *Store) MySearch(ctx context.Context, in sshkey.SearchInput) (query.Result[sshkey.SSHKey], error) {
	u, ok := requestUser(ctx)
	if !ok {
		return query.Result[sshkey.SSHKey]{}, noActor(errcode.Search)
	}
	return s.ScopedSearch(ctx, sshkey.ScopedSearchInput{UserIDs: []entity.UserID{u}, SearchInput: in})
}

type searchRead struct {
	s      *Store
	in     sshkey.SearchInput
	owners []entity.UserID
}

func (r searchRead) Requirement() rbac.Requirement {
	req := rbac.FieldRequirement{Global: sshkey.SearchOperation()}
	for _, o := range r.owners {
		req.Owners = append(req.Owners, rbac.SingleRequirement{Op: sshkey.ScopedSearchOperation(), ID: o.Runtime()})
	}
	return req
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[sshkey.SSHKey], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[sshkey.SSHKey]{}, err
	}
	scopes := make([]entity.RuntimeID, len(r.owners))
	for i, o := range r.owners {
		scopes[i] = o.Runtime()
	}
	return r.s.searcher.Scoped(ctx, tx, scopes, q)
}

// ownersIn reads the user of each key of ids in the transaction, in order. A key that does not
// exist has the zero entity.RuntimeID.
func (s *Store) ownersIn(ctx context.Context, tx pgx.Tx, ids []entity.SSHKeyID, op errcode.Operation) ([]entity.RuntimeID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := s.q.ListSSHKeyOwners(ctx, tx, raw)
	if err != nil {
		return nil, db.TranslateError(err, sshkey.Type(), op)
	}
	byID := make(map[entity.SSHKeyID]entity.RuntimeID, len(rows))
	for _, r := range rows {
		byID[keyID(r.ID)] = r.UserID.Runtime()
	}
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = byID[id]
	}
	return out, nil
}

// ownerIn is the user of the key id, or NotFound.
func (s *Store) ownerIn(ctx context.Context, tx pgx.Tx, id entity.SSHKeyID, op errcode.Operation) ([]entity.RuntimeID, error) {
	owners, err := s.ownersIn(ctx, tx, []entity.SSHKeyID{id}, op)
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		return nil, errcode.NewEntity(sshkey.Type(), op, errcode.NotFound)
	}
	return owners, nil
}

// Get returns a key. The gate is the READ of its user, so a key of a user the acting user
// cannot read is as if it did not exist.
func (s *Store) Get(ctx context.Context, id entity.SSHKeyID) (sshkey.SSHKey, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

type getRead struct {
	s  *Store
	id entity.SSHKeyID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: sshkey.GetOperation()}
}

func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ownerIn(ctx, tx, r.id, errcode.Read)
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sshkey.SSHKey, error) {
	got, err := r.s.q.GetSSHKey(ctx, tx, r.id.UUID())
	if err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Read)
	}
	return keyOf(sqlgen.CreateSSHKeyRow(got)), nil
}

// BulkGet reads each key of ids. One whose user the acting user cannot read, or that does not
// exist, is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.SSHKeyID) (query.Partial[entity.SSHKeyID, sshkey.SSHKey], error) {
	if err := sshkey.ValidateBulkIDs(ids); err != nil {
		return query.Partial[entity.SSHKeyID, sshkey.SSHKey]{}, err
	}
	return pipeline.ReadBulk(ctx, s.env, bulkGetRead{s: s, ids: ids})
}

type bulkGetRead struct {
	s   *Store
	ids []entity.SSHKeyID
}

func (bulkGetRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: sshkey.BulkGetOperation(), Kind: rbac.BulkFieldOwners}
}

func (bulkGetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRead) Items() []entity.SSHKeyID { return r.ids }

// Targets is not called: the users are read by FieldOwners.
func (bulkGetRead) Targets(entity.SSHKeyID) []entity.RuntimeID { return nil }

func (r bulkGetRead) FieldOwners(ctx context.Context, tx pgx.Tx, ids []entity.SSHKeyID) ([]entity.RuntimeID, error) {
	return r.s.ownersIn(ctx, tx, ids, errcode.Read)
}

func (r bulkGetRead) Read(ctx context.Context, tx pgx.Tx, id entity.SSHKeyID) (sshkey.SSHKey, error) {
	got, err := r.s.q.GetSSHKey(ctx, tx, id.UUID())
	if err != nil {
		return sshkey.SSHKey{}, db.TranslateError(err, sshkey.Type(), errcode.Read)
	}
	return keyOf(sqlgen.CreateSSHKeyRow(got)), nil
}

// keyOf converts a row of ssh_keypairs.
func keyOf(r sqlgen.CreateSSHKeyRow) sshkey.SSHKey {
	return sshkey.SSHKey{
		ID: keyID(r.ID), UserID: r.UserID, PublicKey: r.PublicKey, IsDefault: r.IsDefault,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

// userReady fails with a conflict when the user is not ready. A user that does not exist is
// NotFound.
func (s *Store) userReady(ctx context.Context, tx pgx.Tx, id entity.UserID, op errcode.Operation) error {
	state, err := s.q.LockUserState(ctx, tx, id)
	if err != nil {
		return db.TranslateError(err, sshkey.Type(), op)
	}
	if lifecycle.State(state) != lifecycle.StateReady {
		return sshkey.UserNotReady(op)
	}
	return nil
}
