package resolver

import (
	"context"

	"github.com/99designs/gqlgen/graphql"

	"github.com/lablup/backend.ai/internal/domain/query"
)

// pageSkip returns what the offset search of the field being resolved leaves out: the
// count unless the request selects `totalCount`, and the rows unless it selects `items`.
// A search that goes through GraphQL calls it, so it reads only what the request asks for.
func pageSkip(ctx context.Context) query.Skip {
	var items, total bool
	for _, f := range graphql.CollectFieldsCtx(ctx, nil) {
		switch f.Name {
		case "items":
			items = true
		case "totalCount":
			total = true
		}
	}
	return query.Skip{Total: !total, Items: !items}
}

// connectionSkip returns what the cursor search of the field being resolved leaves out:
// the rows unless the request selects `edges { node }`, and the cursors and the next page
// flag unless it selects `pageInfo` or `edges` (an edge has its cursor).
func connectionSkip(ctx context.Context) query.Skip {
	op := graphql.GetOperationContext(ctx)
	var edges, node, pageInfo bool
	for _, f := range graphql.CollectFieldsCtx(ctx, nil) {
		switch f.Name {
		case "pageInfo":
			pageInfo = true
		case "edges":
			edges = true
			for _, e := range graphql.CollectFields(op, f.Selections, nil) {
				if e.Name == "node" {
					node = true
				}
			}
		}
	}
	return query.Skip{Items: !node, Cursors: !pageInfo && !edges}
}
