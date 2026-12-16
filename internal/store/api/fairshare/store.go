package fairsharestore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/fairshare/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pools     *db.Pools
	Gate      *rbacstore.Gate
	Audit     audit.Recorder
	Positions *writepos.Recorder
}

// Store holds the stores of the three kinds of fair share. Build it with New.
type Store struct {
	domains  *DomainStore
	projects *ProjectStore
	users    *UserStore
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pools == nil:
		return nil, errors.New("fair share store: Pools is required")
	case d.Gate == nil:
		return nil, errors.New("fair share store: Gate is required")
	case d.Audit == nil:
		return nil, errors.New("fair share store: Audit is required")
	case d.Positions == nil:
		return nil, errors.New("fair share store: Positions is required")
	}
	b := &base{env: pipeline.Env{Pools: d.Pools, Gate: d.Gate, Audit: d.Audit, Positions: d.Positions}, q: sqlgen.New()}
	domains, err := newDomainStore(b)
	if err != nil {
		return nil, err
	}
	projects, err := newProjectStore(b)
	if err != nil {
		return nil, err
	}
	users, err := newUserStore(b)
	if err != nil {
		return nil, err
	}
	return &Store{domains: domains, projects: projects, users: users}, nil
}

// Domains is the store of the domain fair share.
func (s *Store) Domains() *DomainStore { return s.domains }

// Projects is the store of the project fair share.
func (s *Store) Projects() *ProjectStore { return s.projects }

// Users is the store of the user fair share.
func (s *Store) Users() *UserStore { return s.users }

// base is what the stores of the three kinds share.
type base struct {
	env pipeline.Env
	q   *sqlgen.Queries
}

// kind is what differs between the fair share of a domain, a project and a user: its table,
// its key and the rows a read covers.
type kind[T any, K comparable] interface {
	shareType() entity.Type
	group(k K) entity.ResourceGroupID
	// global reads one page of the rows that exist.
	global(ctx context.Context, tx pgx.Tx, in fairshare.SearchInput) (query.Result[T], error)
	// targets reads the fair share of every target in the resource groups, the default for a
	// target with no row. It narrows the targets by the conditions that the filter sets at its top level.
	targets(ctx context.Context, tx pgx.Tx, in fairshare.ScopedSearchInput) ([]T, error)
	// choose filters, orders and cuts the page of the targets.
	choose(items []T, in fairshare.SearchInput) (query.Result[T], error)
	// one reads the fair share of the target of k, false when the target does not exist.
	one(ctx context.Context, tx pgx.Tx, k K) (T, bool, error)
	// setWeight writes the weight of the target of k.
	setWeight(ctx context.Context, tx pgx.Tx, k K, w *query.Decimal) error
	// missing is the error of a weight set for a target that does not exist.
	missing(op errcode.Operation) error
}

// ops runs the operations every kind has, as the pipeline does.
type ops[T any, K comparable] struct {
	env pipeline.Env
	k   kind[T, K]
}

// weightItem is the weight of one target.
type weightItem[K comparable] struct {
	key    K
	weight *query.Decimal
}

// GlobalSearch reads the rows of every resource group, after the global read. A target with
// no row is not in the result.
func (o *ops[T, K]) GlobalSearch(ctx context.Context, in fairshare.SearchInput) (query.Result[T], error) {
	return pipeline.Read(ctx, o.env, globalRead[T, K]{o: o, in: in})
}

// ScopedSearch reads the fair shares of every target in the resource groups, with the default
// for a target with no row, after the READ of each resource group.
func (o *ops[T, K]) ScopedSearch(ctx context.Context, in fairshare.ScopedSearchInput) (query.Result[T], error) {
	if len(in.ResourceGroups) == 0 {
		return query.Result[T]{}, errcode.NewEntity(o.k.shareType(), errcode.Search, errcode.InvalidInput).WithMsg("no resource group is named")
	}
	return pipeline.Read(ctx, o.env, scopedRead[T, K]{o: o, in: in})
}

// BulkGet reads the fair share of each key under the READ of its resource group. A key whose
// target does not exist is in Failed.
func (o *ops[T, K]) BulkGet(ctx context.Context, keys []K) (query.Partial[K, T], error) {
	return pipeline.ReadBulk(ctx, o.env, bulkGetRead[T, K]{o: o, keys: keys})
}

// upsert sets the weights of the targets in one resource group in one transaction.
func (o *ops[T, K]) upsert(ctx context.Context, rg entity.ResourceGroupID, items []weightItem[K]) ([]T, error) {
	return pipeline.Write(ctx, o.env, upsertWrite[T, K]{o: o, rg: rg, items: items})
}

type globalRead[T any, K comparable] struct {
	o  *ops[T, K]
	in fairshare.SearchInput
}

func (r globalRead[T, K]) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: fairshare.SearchOperation(r.o.k.shareType())}
}

func (globalRead[T, K]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r globalRead[T, K]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[T], error) {
	return r.o.k.global(ctx, tx, r.in)
}

type scopedRead[T any, K comparable] struct {
	o  *ops[T, K]
	in fairshare.ScopedSearchInput
}

func (r scopedRead[T, K]) Requirement() rbac.Requirement {
	t := r.o.k.shareType()
	owners := make([]rbac.SingleRequirement, len(r.in.ResourceGroups))
	for i, g := range r.in.ResourceGroups {
		owners[i] = rbac.SingleRequirement{Op: fairshare.ScopedSearchOperation(t), ID: g.Runtime()}
	}
	return rbac.FieldRequirement{Owners: owners, Global: fairshare.SearchOperation(t)}
}

func (scopedRead[T, K]) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedRead[T, K]) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[T], error) {
	items, err := r.o.k.targets(ctx, tx, r.in)
	if err != nil {
		return query.Result[T]{}, err
	}
	return r.o.k.choose(items, r.in.SearchInput)
}

type bulkGetRead[T any, K comparable] struct {
	o    *ops[T, K]
	keys []K
}

func (r bulkGetRead[T, K]) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: fairshare.BulkGetOperation(r.o.k.shareType()), Kind: rbac.BulkEntities}
}

func (bulkGetRead[T, K]) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRead[T, K]) Items() []K { return r.keys }

func (r bulkGetRead[T, K]) Targets(k K) []entity.RuntimeID {
	return []entity.RuntimeID{r.o.k.group(k).Runtime()}
}

func (r bulkGetRead[T, K]) Read(ctx context.Context, tx pgx.Tx, k K) (T, error) {
	v, ok, err := r.o.k.one(ctx, tx, k)
	if err != nil {
		return v, err
	}
	if !ok {
		return v, errcode.NewEntity(r.o.k.shareType(), errcode.Read, errcode.NotFound)
	}
	return v, nil
}

type upsertWrite[T any, K comparable] struct {
	o     *ops[T, K]
	rg    entity.ResourceGroupID
	items []weightItem[K]
}

func (w upsertWrite[T, K]) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: fairshare.UpdateOperation(w.o.k.shareType()), ID: w.rg.Runtime()}
}

func (w upsertWrite[T, K]) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]T, error) {
	out := make([]T, 0, len(w.items))
	for _, it := range w.items {
		_, ok, err := w.o.k.one(ctx, tx, it.key)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, w.o.k.missing(errcode.Update)
		}
		if err := w.o.k.setWeight(ctx, tx, it.key, it.weight); err != nil {
			return nil, err
		}
		v, ok, err := w.o.k.one(ctx, tx, it.key)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, w.o.k.missing(errcode.Update)
		}
		out = append(out, v)
	}
	return out, nil
}
