package datasourcestore

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// PublicSearch searches the data sources for any signed-in user: the id, the name, the signal
// and whether it is the default. It asks no gate and reads no other column.
func (s *Store) PublicSearch(ctx context.Context, in datasource.PublicSearchInput) (query.Result[datasource.PublicDataSource], error) {
	return standard.SignedInSearch(ctx, s.std, s.public, in)
}

// publicRows is the data_sources table as PublicSearch sees it.
type publicRows struct {
	spec     *search.Spec
	searcher *search.Searcher[datasource.PublicDataSource]
}

func newPublicRows() (publicRows, error) {
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.DataSources,
		Entity:    datasource.Type(),
		ID:        schema.DataSourcesID,
		CreatedAt: schema.DataSourcesCreatedAt,
	})
	if err != nil {
		return publicRows{}, err
	}
	return publicRows{spec: spec, searcher: search.New(spec, publicScanner{})}, nil
}

// publicColumns are the columns publicScanner reads, in order.
func publicColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DataSourcesID, schema.DataSourcesName, schema.DataSourcesSignal, schema.DataSourcesIsDefault,
	}
}

type publicScanner struct{}

func (publicScanner) Scan(r search.Row) (datasource.PublicDataSource, error) {
	var v datasource.PublicDataSource
	var signal string
	if err := r.Scan(&v.ID, &v.Name, &signal, &v.IsDefault); err != nil {
		return datasource.PublicDataSource{}, err
	}
	v.Signal = datasource.Signal(signal)
	return v, nil
}

func (publicRows) Type() entity.Type { return datasource.Type() }

func (publicRows) SearchOp() rbac.GlobalOp { return datasource.SearchOperation() }

func (publicRows) PublicSearchOp() rbac.Operation { return datasource.PublicSearchOperation() }

func (r publicRows) Searcher() *search.Searcher[datasource.PublicDataSource] { return r.searcher }

func (r publicRows) SearchQuery(in datasource.PublicSearchInput) (search.Query, error) {
	order, err := search.Resolve(r.spec, sourceOrders(), nil)
	if err != nil {
		return search.Query{}, err
	}
	f := in.Filter
	where := sourceFilterCond(datasource.Filter{EntityID: f.EntityID, Name: f.Name, Signal: f.Signal, IsDefault: f.IsDefault})
	return search.Query{Where: where, Order: order, Page: in.Page, Columns: publicColumns(), Skip: in.Skip}, nil
}
