package deploymentstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/deployment/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

const tokenBytes = 32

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

// CreateToken makes an access token of a deployment, with the UPDATE of it. The token is
// "<row id>.<secret>"; only the SHA-256 of the secret is stored, and the token is in this answer
// and nowhere else.
func (s *Store) CreateToken(ctx context.Context, id entity.DeploymentID, in deployment.AccessTokenInput) (deployment.CreatedAccessToken, error) {
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		return deployment.CreatedAccessToken{}, invalidChild(errcode.Create, "expiresAt is in the future")
	}
	secret := make([]byte, tokenBytes)
	if _, err := rand.Read(secret); err != nil {
		return deployment.CreatedAccessToken{}, errcode.NewEntity(deployment.Type(), errcode.Create, errcode.Internal).WithMsg("no random bytes")
	}
	text := base64.RawURLEncoding.EncodeToString(secret)
	return pipeline.Write(ctx, s.std.Pipeline, tokenCreate{s: s, id: id, in: in, text: text})
}

type tokenCreate struct {
	s    *Store
	id   entity.DeploymentID
	in   deployment.AccessTokenInput
	text string
}

func (w tokenCreate) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: deployment.CreateTokenOperation(), ID: w.id.Runtime()}
}

func (w tokenCreate) AuditTargets(deployment.CreatedAccessToken) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

func (w tokenCreate) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.CreatedAccessToken, error) {
	typ, op := deployment.Type(), errcode.Create
	updatable, found, err := db.Optional(w.s.q.DeploymentIsUpdatable(ctx, tx, w.id))
	switch {
	case err != nil:
		return deployment.CreatedAccessToken{}, db.TranslateError(err, typ, op)
	case !found:
		return deployment.CreatedAccessToken{}, deployment.NotFound(op)
	case !updatable:
		return deployment.CreatedAccessToken{}, deployment.Conflict(op, "the termination of the deployment is requested")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return deployment.CreatedAccessToken{}, errcode.NewEntity(typ, op, errcode.Internal).WithMsg("no token id")
	}
	hash := sha256.Sum256([]byte(w.text)) // the secret; the token is the row id and the secret
	var exp pgtype.Timestamptz
	if w.in.ExpiresAt != nil {
		exp = pgtype.Timestamptz{Time: *w.in.ExpiresAt, Valid: true}
	}
	row, err := w.s.q.InsertAccessToken(ctx, tx, sqlgen.InsertAccessTokenParams{ID: id, DeploymentID: w.id, TokenHash: hash[:], ExpiresAt: exp})
	if err != nil {
		return deployment.CreatedAccessToken{}, db.TranslateError(err, typ, op)
	}
	return deployment.CreatedAccessToken{AccessToken: toToken(row.ID, row.DeploymentID, row.ExpiresAt, row.CreatedAt), Token: id.String() + "." + w.text}, nil
}

func toToken(id uuid.UUID, dep entity.DeploymentID, exp, created pgtype.Timestamptz) deployment.AccessToken {
	t := deployment.AccessToken{ID: entity.NewFieldID[deployment.AccessTokenKind](id), DeploymentID: dep, CreatedAt: created.Time}
	if exp.Valid {
		t.ExpiresAt = &exp.Time
	}
	return t
}

// PurgeToken removes an access token, with the HARD_DELETE of its deployment.
func (s *Store) PurgeToken(ctx context.Context, id deployment.AccessTokenID) (deployment.AccessToken, error) {
	return pipeline.Write(ctx, s.std.Pipeline, tokenPurge{s: s, id: id})
}

type tokenPurge struct {
	s  *Store
	id deployment.AccessTokenID
}

func (tokenPurge) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: deployment.PurgeTokenOperation()}
}

func (w tokenPurge) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	owners, err := w.s.tokenOwners(ctx, tx, []deployment.AccessTokenID{w.id}, errcode.Purge)
	if err != nil {
		return nil, err
	}
	if owners[0] == (entity.RuntimeID{}) {
		return nil, deployment.NotFound(errcode.Purge)
	}
	return owners, nil
}

func (w tokenPurge) AuditTargets(t deployment.AccessToken) []entity.RuntimeID {
	return []entity.RuntimeID{t.DeploymentID.Runtime()}
}

func (w tokenPurge) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (deployment.AccessToken, error) {
	return w.s.deleteToken(ctx, tx, w.id)
}

func (s *Store) deleteToken(ctx context.Context, tx pgx.Tx, id deployment.AccessTokenID) (deployment.AccessToken, error) {
	if err := s.checkTokenNotOfDeploymentGroup(ctx, tx, id); err != nil {
		return deployment.AccessToken{}, err
	}
	row, err := s.q.DeleteAccessToken(ctx, tx, id.UUID())
	if err != nil {
		return deployment.AccessToken{}, db.TranslateError(err, deployment.Type(), errcode.Purge)
	}
	return toToken(row.ID, row.DeploymentID, row.ExpiresAt, row.CreatedAt), nil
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

// PartialBulkPurgeToken removes the access tokens, each answered for on its own. One whose
// deployment the caller may not purge from, or that does not exist, is in Failed.
func (s *Store) PartialBulkPurgeToken(ctx context.Context, ids []deployment.AccessTokenID) (query.Partial[deployment.AccessTokenID, deployment.AccessToken], error) {
	if len(ids) > deployment.MaxBulkItems {
		return query.Partial[deployment.AccessTokenID, deployment.AccessToken]{}, invalidChild(errcode.Purge, "a bulk operation takes at most 100 items")
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, tokenBulkPurge{s: s, ids: ids})
}

type tokenBulkPurge struct {
	s   *Store
	ids []deployment.AccessTokenID
}

func (tokenBulkPurge) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: deployment.PartialBulkPurgeTokenOperation(), Kind: rbac.BulkFieldOwners}
}

func (w tokenBulkPurge) Items() []deployment.AccessTokenID { return w.ids }

func (tokenBulkPurge) Targets(deployment.AccessTokenID) []entity.RuntimeID { return nil }

func (w tokenBulkPurge) FieldOwners(ctx context.Context, tx pgx.Tx, items []deployment.AccessTokenID) ([]entity.RuntimeID, error) {
	return w.s.tokenOwners(ctx, tx, items, errcode.Purge)
}

func (w tokenBulkPurge) Write(ctx context.Context, tx pgx.Tx, id deployment.AccessTokenID) (deployment.AccessToken, error) {
	return w.s.deleteToken(ctx, tx, id)
}
