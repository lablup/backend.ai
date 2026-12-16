package storagenamespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the namespaces of the whole table (a superadmin or a monitor). It reads
// from the standby when the standby replayed the write positions of the request. A read
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in storagenamespace.SearchInput) (query.Result[storagenamespace.Namespace], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f storagenamespace.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.StorageNamespacesID, *f.EntityID, false))
	}
	if f.ArtifactStorageID != nil {
		cs = append(cs, idCond(schema.StorageNamespacesArtifactStorageID, *f.ArtifactStorageID, false))
	}
	if f.Namespace != nil {
		cs = append(cs, search.Match(schema.StorageNamespacesNamespace, *f.Namespace))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.StorageNamespacesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.StorageNamespacesUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(storagenamespace.Type(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(allConds(f.And, filterCond)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(allConds(f.Or, filterCond)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(allConds(f.Not, filterCond)...)))
	}
	return search.And(cs...)
}

// ListUnderStorages reads one page of the namespaces under each storage of in.Storages in one
// statement: the filter, the page and the skip apply to each storage on its own. The bit for
// the namespace type is asked in each storage as a scope, and a storage in which it is refused
// has an empty page. It reads from the standby when the standby replayed the write positions
// of the request and records no audit entry.
func (s *Store) ListUnderStorages(ctx context.Context, in storagenamespace.ListInput) ([]storagenamespace.StorageList, error) {
	return pipeline.ReadScopeEach(ctx, s.std.Pipeline, storageListRead{s: s, in: in})
}

// storageListRead is the read of ListUnderStorages.
type storageListRead struct {
	s  *Store
	in storagenamespace.ListInput
}

func (storageListRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: storagenamespace.ListOperation()}
}

func (storageListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r storageListRead) Parents() []entity.ArtifactStorageID { return r.in.Storages }

func (storageListRead) Empty(parent entity.ArtifactStorageID) storagenamespace.StorageList {
	return storagenamespace.StorageList{StorageID: parent, Page: query.Result[storagenamespace.Namespace]{Items: []storagenamespace.Namespace{}}}
}

func (r storageListRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]storagenamespace.StorageList, error) {
	s := r.s
	parents := make([]entity.ArtifactStorageID, len(g.Scopes))
	for i, sc := range g.Scopes {
		id, err := entity.As[entity.ArtifactStorageKind](sc)
		if err != nil {
			return nil, errcode.NewEntity(storagenamespace.Type(), errcode.Search, errcode.Internal).Wrap(err)
		}
		parents[i] = id
	}
	q, err := s.searchQuery(storagenamespace.SearchInput{Filter: r.in.Filter, Order: r.in.Order, Page: r.in.Page, Skip: r.in.Skip})
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[storagenamespace.Namespace, entity.ArtifactStorageID]{
		Parents:   parents,
		Column:    schema.StorageNamespacesArtifactStorageID,
		Query:     q,
		ParentKey: namespaceStorage{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]storagenamespace.StorageList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[storagenamespace.Namespace]{Items: []storagenamespace.Namespace{}}
		}
		out[i] = storagenamespace.StorageList{StorageID: p, Page: page}
	}
	return out, nil
}

// namespaceStorage names the storage of a namespace row of a partitioned search.
type namespaceStorage struct{}

func (namespaceStorage) ParentOf(n storagenamespace.Namespace) entity.ArtifactStorageID {
	return n.ArtifactStorageID
}
