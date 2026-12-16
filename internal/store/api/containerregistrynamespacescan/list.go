package scanstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// listRead is the read of Store.ListByNamespace.
type listRead struct {
	s  *Store
	in registrynamespace.ScanListInput
}

func (listRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: registrynamespace.ListScansOperation()}
}

func (listRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r listRead) Parents() []entity.ContainerRegistryNamespaceID { return r.in.Namespaces }

// Targets returns none: a scan has no entity on its other side to read.
func (listRead) Targets(context.Context, pgx.Tx, []entity.ContainerRegistryNamespaceID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r listRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.ContainerRegistryNamespaceID, _ pipeline.Readable) ([]registrynamespace.ScanList, error) {
	pages, err := search.Partitioned(ctx, r.s.searcher, tx, search.Partition[registrynamespace.Scan, entity.ContainerRegistryNamespaceID]{
		Parents:   parents,
		Column:    schema.ContainerRegistryNamespaceScansNamespaceID,
		Query:     search.Query{Page: r.in.Page, Columns: scanColumns(), Skip: r.in.Skip},
		ParentKey: scanNamespace{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]registrynamespace.ScanList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[registrynamespace.Scan]{Items: []registrynamespace.Scan{}}
		}
		out[i] = registrynamespace.ScanList{NamespaceID: p, Page: page}
	}
	return out, nil
}

// scanNamespace names the namespace of a scan row of a partitioned search.
type scanNamespace struct{}

func (scanNamespace) ParentOf(s registrynamespace.Scan) entity.ContainerRegistryNamespaceID {
	return s.NamespaceID
}
