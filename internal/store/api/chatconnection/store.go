package chatconnectionstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/chatconnection/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Deps are the objects the app builds once and shares with the other stores.
type Deps struct {
	Pipeline pipeline.Env
	Secrets  *secret.Pool
}

// Store runs the operations of the chat connections. Build it with New.
type Store struct {
	env      pipeline.Env
	q        *sqlgen.Queries
	apiKey   *secretcol.Column
	spec     *search.Spec
	searcher *search.Searcher[chatconnection.ChatConnection]
	orders   search.OrderMap[chatconnection.OrderField]
	filters  search.FilterSpec[chatconnection.Filter]
}

// New returns the Store.
func New(d Deps) (*Store, error) {
	switch {
	case d.Pipeline.Pools == nil:
		return nil, errors.New("chat connection store: Pools is required")
	case d.Pipeline.Gate == nil:
		return nil, errors.New("chat connection store: Gate is required")
	case d.Pipeline.Audit == nil:
		return nil, errors.New("chat connection store: Audit is required")
	case d.Pipeline.Positions == nil:
		return nil, errors.New("chat connection store: Positions is required")
	case d.Secrets == nil:
		return nil, errors.New("chat connection store: Secrets is required")
	}
	apiKey, err := secretcol.NewRowBound(d.Secrets, schema.ChatConnectionsAPIKey)
	if err != nil {
		return nil, err
	}
	spec, err := search.NewSpec(search.SpecOptions{
		Table:     schema.ChatConnections,
		Entity:    chatconnection.Type(),
		ID:        schema.ChatConnectionsID,
		CreatedAt: schema.ChatConnectionsCreatedAt,
		Scopes:    map[entity.Type]schema.AnyCol{entity.UserKind{}.Type(): schema.ChatConnectionsUserID},
	})
	if err != nil {
		return nil, err
	}
	return &Store{
		env:      d.Pipeline,
		q:        sqlgen.New(),
		apiKey:   apiKey,
		spec:     spec,
		searcher: search.New(spec, scanner{}),
		orders: search.OrderMap[chatconnection.OrderField]{
			chatconnection.OrderName:      search.Col(schema.ChatConnectionsName),
			chatconnection.OrderCreatedAt: search.Col(schema.ChatConnectionsCreatedAt),
			chatconnection.OrderUpdatedAt: search.Col(schema.ChatConnectionsUpdatedAt),
		},
		filters: filterSpec(),
	}, nil
}

func connectionID(id uuid.UUID) chatconnection.ID {
	return entity.NewFieldID[chatconnection.Kind](id)
}

// columns are the columns scanner reads, in order. The API key is not among them.
func columns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ChatConnectionsID, schema.ChatConnectionsUserID, schema.ChatConnectionsName, schema.ChatConnectionsBaseURL,
		schema.ChatConnectionsModel, schema.ChatConnectionsCreatedAt, schema.ChatConnectionsUpdatedAt,
	}
}

// scanner reads the columns of columns(). HasAPIKey is set after the page is read.
type scanner struct{}

func (scanner) Scan(r search.Row) (chatconnection.ChatConnection, error) {
	var c chatconnection.ChatConnection
	var id uuid.UUID
	if err := r.Scan(&id, &c.UserID, &c.Name, &c.BaseURL, &c.Model, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return chatconnection.ChatConnection{}, err
	}
	c.ID = connectionID(id)
	return c, nil
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

// connectionOf converts a row of chat_connections.
func connectionOf(r sqlgen.GetChatConnectionRow) chatconnection.ChatConnection {
	return chatconnection.ChatConnection{
		ID: connectionID(r.ID), UserID: r.UserID, Name: r.Name, BaseURL: r.BaseUrl, HasAPIKey: r.HasApiKey,
		Model: textPtr(r.Model), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

// actingUser is the user a request runs as.
func actingUser(ctx context.Context, op errcode.Operation) (entity.UserID, error) {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return entity.UserID{}, errcode.NewEntity(chatconnection.Type(), op, errcode.Unauthorized).WithMsg("no acting user")
	}
	return u.ID, nil
}

// reader is the acting user of a read. A request that acts as another user than its requester is
// Forbidden: the connections of a user are not read on behalf of another.
func reader(ctx context.Context, op errcode.Operation) (entity.UserID, error) {
	if a, ok := requestctx.ActorFrom(ctx); ok && a.Kind == requestctx.ActorKindUser && a.Requester.ID != a.ActedAs.ID {
		return entity.UserID{}, errcode.NewEntity(chatconnection.Type(), op, errcode.Forbidden).WithMsg("the chat connections are not read on behalf of another user")
	}
	return actingUser(ctx, op)
}

// Get returns a connection of the acting user. The connection of another user is answered as one
// that does not exist, to a superadmin too.
func (s *Store) Get(ctx context.Context, id chatconnection.ID) (chatconnection.ChatConnection, error) {
	u, err := reader(ctx, errcode.Read)
	if err != nil {
		return chatconnection.ChatConnection{}, err
	}
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id, user: u})
}

type getRead struct {
	s    *Store
	id   chatconnection.ID
	user entity.UserID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: chatconnection.GetOperation()}
}

// FieldOwners is the acting user when the row is one of its own, else NotFound.
func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	row, found, err := db.Optional(r.s.q.GetChatConnection(ctx, tx, r.id.UUID()))
	if err != nil {
		return nil, db.TranslateError(err, chatconnection.Type(), errcode.Read)
	}
	if !found || row.UserID != r.user {
		return nil, errcode.NewEntity(chatconnection.Type(), errcode.Read, errcode.NotFound)
	}
	return []entity.RuntimeID{r.user.Runtime()}, nil
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (chatconnection.ChatConnection, error) {
	row, err := r.s.q.GetChatConnection(ctx, tx, r.id.UUID())
	if err != nil {
		return chatconnection.ChatConnection{}, db.TranslateError(err, chatconnection.Type(), errcode.Read)
	}
	return connectionOf(row), nil
}

// BulkGet returns the connections of the acting user among ids, in the order of ids. The
// connection of another user and an id of no row fail the same way: Forbidden, or NotFound for
// a superadmin and a monitor. ids are checked by chatconnection.ValidateBulkIDs.
func (s *Store) BulkGet(ctx context.Context, ids []chatconnection.ID) (query.Partial[chatconnection.ID, chatconnection.ChatConnection], error) {
	if err := chatconnection.ValidateBulkIDs(ids); err != nil {
		return query.Partial[chatconnection.ID, chatconnection.ChatConnection]{}, err
	}
	u, err := reader(ctx, errcode.Read)
	if err != nil {
		return query.Partial[chatconnection.ID, chatconnection.ChatConnection]{}, err
	}
	return pipeline.ReadBulk(ctx, s.env, &bulkGetRead{s: s, ids: ids, user: u})
}

type bulkGetRead struct {
	s    *Store
	ids  []chatconnection.ID
	user entity.UserID
	own  map[chatconnection.ID]chatconnection.ChatConnection
}

func (*bulkGetRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: chatconnection.BulkGetOperation(), Kind: rbac.BulkFieldOwners}
}

func (*bulkGetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r *bulkGetRead) Items() []chatconnection.ID { return r.ids }

// Targets is not called: the users are read by FieldOwners.
func (*bulkGetRead) Targets(chatconnection.ID) []entity.RuntimeID { return nil }

// FieldOwners reads the connections of the acting user among ids with one statement. The owner
// of any other id is zero.
func (r *bulkGetRead) FieldOwners(ctx context.Context, tx pgx.Tx, ids []chatconnection.ID) ([]entity.RuntimeID, error) {
	raw := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		raw[i] = id.UUID()
	}
	rows, err := r.s.q.ListChatConnectionsOfUser(ctx, tx, sqlgen.ListChatConnectionsOfUserParams{Ids: raw, UserID: r.user})
	if err != nil {
		return nil, db.TranslateError(err, chatconnection.Type(), errcode.Read)
	}
	r.own = make(map[chatconnection.ID]chatconnection.ChatConnection, len(rows))
	for _, row := range rows {
		r.own[connectionID(row.ID)] = connectionOf(sqlgen.GetChatConnectionRow(row))
	}
	owners := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		if _, ok := r.own[id]; ok {
			owners[i] = r.user.Runtime()
		}
	}
	return owners, nil
}

func (r *bulkGetRead) Read(_ context.Context, _ pgx.Tx, id chatconnection.ID) (chatconnection.ChatConnection, error) {
	c, ok := r.own[id]
	if !ok {
		return chatconnection.ChatConnection{}, errcode.NewEntity(chatconnection.Type(), errcode.Read, errcode.NotFound)
	}
	return c, nil
}

// MySearch reads one page of the connections of the acting user. The connections of another
// user are in neither the items nor the count.
func (s *Store) MySearch(ctx context.Context, in chatconnection.SearchInput) (query.Result[chatconnection.ChatConnection], error) {
	u, err := reader(ctx, errcode.Search)
	if err != nil {
		return query.Result[chatconnection.ChatConnection]{}, err
	}
	return pipeline.Read(ctx, s.env, searchRead{s: s, in: in, user: u})
}

type searchRead struct {
	s    *Store
	in   chatconnection.SearchInput
	user entity.UserID
}

func (r searchRead) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: chatconnection.SearchOperation(), ID: r.user.Runtime()}
}

func (searchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r searchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[chatconnection.ChatConnection], error) {
	var zero query.Result[chatconnection.ChatConnection]
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return zero, err
	}
	res, err := r.s.searcher.Scoped(ctx, tx, []entity.RuntimeID{r.user.Runtime()}, q)
	if err != nil {
		return zero, err
	}
	if err := r.s.fillHasAPIKey(ctx, tx, res.Items); err != nil {
		return zero, err
	}
	return res, nil
}

// fillHasAPIKey sets HasAPIKey of the connections of a page with one statement.
func (s *Store) fillHasAPIKey(ctx context.Context, tx pgx.Tx, items []chatconnection.ChatConnection) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, c := range items {
		ids[i] = c.ID.UUID()
	}
	with, err := s.q.ListChatConnectionsWithKey(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, chatconnection.Type(), errcode.Search)
	}
	has := make(map[uuid.UUID]bool, len(with))
	for _, id := range with {
		has[id] = true
	}
	for i := range items {
		items[i].HasAPIKey = has[items[i].ID.UUID()]
	}
	return nil
}
