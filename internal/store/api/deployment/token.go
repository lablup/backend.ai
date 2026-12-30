package deploymentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func tokenColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.DeploymentAccessTokensID, schema.DeploymentAccessTokensDeploymentID,
		schema.DeploymentAccessTokensExpiresAt, schema.DeploymentAccessTokensCreatedAt,
	}
}

type tokenScanner struct{}

func (tokenScanner) Scan(r search.Row) (deployment.AccessToken, error) {
	var t deployment.AccessToken
	var id uuid.UUID
	if err := r.Scan(&id, &t.DeploymentID, &t.ExpiresAt, &t.CreatedAt); err != nil {
		return deployment.AccessToken{}, err
	}
	t.ID = entity.NewFieldID[deployment.AccessTokenKind](id)
	return t, nil
}

func (s *Store) initTokens() error {
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.DeploymentAccessTokens, Entity: deployment.Type(), ID: schema.DeploymentAccessTokensID,
		CreatedAt: schema.DeploymentAccessTokensCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{deployment.Type(): schema.DeploymentAccessTokensDeploymentID},
	})
	if err != nil {
		return err
	}
	s.tokenSpec = spec
	s.tokenSearch = searchOf[deployment.AccessToken]{searcher: search.New(spec, tokenScanner{})}
	s.tokenOrders = search.OrderMap[deployment.AccessTokenOrder]{
		deployment.OrderTokenCreatedAt: search.Col(schema.DeploymentAccessTokensCreatedAt),
		deployment.OrderTokenExpiresAt: search.NullableCol(schema.DeploymentAccessTokensExpiresAt),
	}
	return nil
}

func tokenCond(f deployment.AccessTokenFilter) search.Cond {
	var cs []search.Cond
	if f.ID != nil {
		cs = append(cs, uuidFilterCond(schema.DeploymentAccessTokensID, *f.ID, plainUUID, false))
	}
	if f.ExpiresAt != nil {
		cs = append(cs, search.TimeNullable(schema.DeploymentAccessTokensExpiresAt, *f.ExpiresAt))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.DeploymentAccessTokensCreatedAt, *f.CreatedAt))
	}
	return search.And(cs...)
}

// SearchTokens searches the access tokens of one deployment, with the READ of it. The token
// text is not stored and not answered.
func (s *Store) SearchTokens(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.AccessTokenFilter, deployment.AccessTokenOrder]) (query.Result[deployment.AccessToken], error) {
	order, err := search.Resolve(s.tokenSpec, s.tokenOrders, in.Order)
	if err != nil {
		return query.Result[deployment.AccessToken]{}, err
	}
	q := search.Query{Where: tokenCond(in.Filter), Order: order, Page: in.Page, Skip: in.Skip, Columns: tokenColumns()}
	run := s.tokenSearch.scoped(toRuntime(id), q)
	return pipeline.Read(ctx, s.std.Pipeline, childRead[deployment.AccessToken]{req: rbac.SingleRequirement{Op: deployment.SearchTokensOperation(), ID: id.Runtime()}, run: run})
}

// tokenOwners returns the deployment of each token, in item order; a token that does not exist
// has the zero id.
func (s *Store) tokenOwners(ctx context.Context, tx pgx.Tx, items []deployment.AccessTokenID, op errcode.Operation) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(items))
	for i, id := range items {
		ids[i] = id.UUID()
	}
	rows, err := s.q.AccessTokenOwners(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, deployment.Type(), op)
	}
	by := make(map[uuid.UUID]entity.DeploymentID, len(rows))
	for _, r := range rows {
		by[r.ID] = r.DeploymentID
	}
	out := make([]entity.RuntimeID, len(items))
	for i, id := range ids {
		if d, ok := by[id]; ok {
			out[i] = d.Runtime()
		}
	}
	return out, nil
}
