package standard_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

type found struct {
	ID    entity.DomainID
	Name  string
	Child string
}

type foundScanner struct{}

func (foundScanner) Scan(r search.Row) (found, error) {
	var f found
	err := r.Scan(&f.ID, &f.Name)
	return f, err
}

type pageInput struct{ page query.Page }

func (p pageInput) OffsetPage() query.Page { return p.page }

// searchRows searches the domains table. A searchRows is a Searchable; filledRows adds Fill.
type searchRows struct {
	searcher *search.Searcher[found]
}

func (searchRows) SearchOp() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: probeRows{}.Ops().Purge.Operation}
}

func (r searchRows) Searcher() *search.Searcher[found] { return r.searcher }

func (r searchRows) SearchQuery(in pageInput) (search.Query, error) {
	return search.Query{Page: in.page, Columns: []schema.AnyCol{schema.DomainsID, schema.DomainsName}}, nil
}

// filledRows is searchRows with the hook; it counts the calls and the items of each.
type filledRows struct {
	searchRows
	pages []int
}

func (r *filledRows) Fill(_ context.Context, _ pgx.Tx, items []found) error {
	r.pages = append(r.pages, len(items))
	for i := range items {
		items[i].Child = "child-of-" + items[i].Name
	}
	return nil
}

func TestGlobalSearchFillsTheItemsOfThePageOnceWhenRowsHaveAFiller(t *testing.T) {
	var _ standard.Filler[found] = (*filledRows)(nil)
	e := newEnv(t)
	for _, name := range []string{"a", "b", "c"} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready')`, "fill-"+name); err != nil {
			t.Fatal(err)
		}
	}
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Domains, Entity: domain.Type(), ID: schema.DomainsID, CreatedAt: schema.DomainsCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	base := searchRows{searcher: search.New(spec, foundScanner{})}
	limit := 2
	in := pageInput{page: query.Page{Limit: &limit}}

	plain, err := standard.GlobalSearch(actor(rbac.Superadmin), e.std, base, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Items) != 2 || plain.Items[0].Child != "" {
		t.Errorf("rows without a Filler: items = %+v, want 2 items with no child", plain.Items)
	}

	filled := &filledRows{searchRows: base}
	res, err := standard.GlobalSearch(actor(rbac.Superadmin), e.std, filled, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(filled.pages) != 1 || filled.pages[0] != 2 {
		t.Errorf("Fill calls = %v, want one call with the 2 items of the page", filled.pages)
	}
	for _, it := range res.Items {
		if it.Child != "child-of-"+it.Name {
			t.Errorf("item %q child = %q, want the filled one", it.Name, it.Child)
		}
	}
	if res.Total < 3 {
		t.Errorf("total = %d, want the count of the table (at least 3)", res.Total)
	}
}

func TestGlobalSearchDoesNotFillAnEmptyPage(t *testing.T) {
	e := newEnv(t)
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Domains, Entity: domain.Type(), ID: schema.DomainsID, CreatedAt: schema.DomainsCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	filled := &filledRows{searchRows: searchRows{searcher: search.New(spec, foundScanner{})}}
	offset := 1000

	res, err := standard.GlobalSearch(actor(rbac.Superadmin), e.std, filled, pageInput{page: query.Page{Offset: &offset}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 0 || len(filled.pages) != 0 {
		t.Errorf("items = %d, Fill calls = %v, want an empty page and no call", len(res.Items), filled.pages)
	}
}
