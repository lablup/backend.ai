package namespacestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// publicLink connects a public namespace to the public scope (BEP-1077): the scope governs
// the namespace under READ, so the public role reads the images it owns. The membership of the
// namespace stays in the global scope.
type publicLink struct {
	graph *graph.Writer
	scope entity.RuntimeID
}

// set writes the link of the namespace as is_global says. A namespace that stops being public
// loses what the public scope governs and owns of it.
func (l publicLink) set(ctx context.Context, tx pgx.Tx, v registrynamespace.Namespace) error {
	if v.IsGlobal {
		return l.graph.Govern(ctx, tx, graph.Link{Scope: l.scope, Entity: v.ID.Runtime()}, rbac.PermissionRead)
	}
	return l.graph.RemovedFrom(ctx, tx, v.ID.Runtime(), []entity.RuntimeID{l.scope})
}

// createSpec is the row.EntityCreator of a namespace: the row, the node and the global scope
// that owns and governs it. Record writes the link of the public scope, the last graph row, and
// then the first state.
type createSpec struct {
	q       *sqlgen.Queries
	in      registrynamespace.CreateInput
	global  entity.RuntimeID
	public  publicLink
	history *history.Writer
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (registrynamespace.Namespace, error) {
	isGlobal := true
	if c.in.IsGlobal != nil {
		isGlobal = *c.in.IsGlobal
	}
	created, err := c.q.CreateContainerRegistryNamespace(ctx, tx, sqlgen.CreateContainerRegistryNamespaceParams{
		RegistryID: c.in.RegistryID,
		Namespace:  c.in.Namespace,
		Settings:   c.in.Settings.JSON(),
		IsGlobal:   isGlobal,
	})
	if err != nil {
		return registrynamespace.Namespace{}, db.TranslateError(err, registrynamespace.Type(), errcode.Create)
	}
	return toNamespace(sqlgen.GetContainerRegistryNamespaceRow(created))
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, v registrynamespace.Namespace) error {
	if err := c.public.set(ctx, tx, v); err != nil {
		return err
	}
	return c.history.RecordState(ctx, tx, history.StateChange{Target: v.ID.Runtime(), To: v.State})
}

func (createSpec) Target(v registrynamespace.Namespace) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(registrynamespace.Namespace) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (c createSpec) Preconditions() []row.Precondition {
	return []row.Precondition{&registryAccepts{q: c.q, in: c.in}}
}

// registryAccepts refuses a create under a server that does not exist (not found), whose
// purge is requested or under way (a conflict), or whose type does not accept the namespace
// or its settings (invalid input). It reads the server under a share lock, so
// the purge request waits for the create.
type registryAccepts struct {
	q   *sqlgen.Queries
	in  registrynamespace.CreateInput
	err error
}

func (p *registryAccepts) Violated(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(p.q.ShareContainerRegistry(ctx, tx, p.in.RegistryID))
	if err != nil {
		return false, db.TranslateError(err, registrynamespace.Type(), errcode.Create)
	}
	if !found {
		p.err = registrynamespace.RegistryNotFound()
		return true, nil
	}
	if p.err = registrynamespace.CheckRegistryAccepts(lifecycle.State(cur.State), lifecycle.DesiredState(cur.DesiredState.String)); p.err != nil {
		return true, nil
	}
	p.err = checkKind(errcode.Create, cur.Type, p.in.Namespace, &p.in.Settings)
	return p.err != nil, nil
}

func (p *registryAccepts) Err() error { return p.err }

// updateSpec is the row.Updater of the fields a user edits. A namespace whose purge is
// requested is not updated: the statement skips it and the guard names the conflict.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.ContainerRegistryNamespaceID
	in registrynamespace.UpdateInput
}

// checkKind checks the namespace and the settings of the input against the type of the
// server of the namespace. A namespace that does not exist passes: the statement then
// reports it missing.
func (u updateSpec) checkKind(ctx context.Context, tx pgx.Tx) error {
	typ, found, err := db.Optional(u.q.GetContainerRegistryTypeOfNamespace(ctx, tx, u.id))
	if err != nil {
		return db.TranslateError(err, registrynamespace.Type(), errcode.Update)
	}
	if !found {
		return nil
	}
	if v, ok := u.in.Namespace.Get(); ok {
		if err := containerregistry.NamespaceRuleOf(typ).CheckNamespace(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := u.in.Settings.Get(); ok {
		return containerregistry.NamespaceRuleOf(typ).CheckSettings(errcode.Update, v)
	}
	return nil
}

// checkKind checks a namespace and its settings against the rule of the server type.
func checkKind(op errcode.Operation, typ, namespace string, s *entityext.Settings) error {
	rule := containerregistry.NamespaceRuleOf(typ)
	if err := rule.CheckNamespace(op, namespace); err != nil {
		return err
	}
	return rule.CheckSettings(op, *s)
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[registrynamespace.Namespace], error) {
	p := sqlgen.UpdateContainerRegistryNamespaceParams{ID: u.id}
	if v, ok := u.in.Namespace.Get(); ok {
		p.Namespace = pgtype.Text{String: v, Valid: true}
	}
	if err := u.checkKind(ctx, tx); err != nil {
		return row.Updated[registrynamespace.Namespace]{}, err
	}
	if v, ok := u.in.Settings.Get(); ok {
		p.Settings = v.JSON()
	}
	r, found, err := db.Optional(u.q.UpdateContainerRegistryNamespace(ctx, tx, p))
	return updated(r, found, err, errcode.Update)
}

func (u updateSpec) Guards() []row.Guard { return []row.Guard{notPurged{q: u.q, id: u.id}} }

// isGlobalSpec is the row.Updater of the change of is_global.
type isGlobalSpec struct {
	q      *sqlgen.Queries
	id     entity.ContainerRegistryNamespaceID
	in     registrynamespace.IsGlobalInput
	public publicLink
}

func (u isGlobalSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[registrynamespace.Namespace], error) {
	r, found, err := db.Optional(u.q.UpdateContainerRegistryNamespaceIsGlobal(ctx, tx, sqlgen.UpdateContainerRegistryNamespaceIsGlobalParams{ID: u.id, IsGlobal: u.in.IsGlobal}))
	out, err := updated(sqlgen.UpdateContainerRegistryNamespaceRow(r), found, err, errcode.Update)
	if err != nil || out.Change != row.Changed {
		return out, err
	}
	return out, u.public.set(ctx, tx, out.Value)
}

func (u isGlobalSpec) Guards() []row.Guard { return []row.Guard{notPurged{q: u.q, id: u.id}} }

func updated(r sqlgen.UpdateContainerRegistryNamespaceRow, found bool, err error, op errcode.Operation) (row.Updated[registrynamespace.Namespace], error) {
	if err != nil {
		return row.Updated[registrynamespace.Namespace]{}, db.TranslateError(err, registrynamespace.Type(), op)
	}
	if !found {
		return row.Updated[registrynamespace.Namespace]{}, nil
	}
	v, err := toNamespace(sqlgen.GetContainerRegistryNamespaceRow(r))
	if err != nil {
		return row.Updated[registrynamespace.Namespace]{}, err
	}
	return row.Updated[registrynamespace.Namespace]{Value: v, Change: row.Changed}, nil
}

// notPurged holds for a namespace whose purge is neither requested nor under way, and for a
// row that does not exist.
type notPurged struct {
	q  *sqlgen.Queries
	id entity.ContainerRegistryNamespaceID
}

func (g notPurged) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.q.GetContainerRegistryNamespace(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, registrynamespace.Type(), errcode.Update)
	}
	return !found || (cur.DesiredState.String == "" && lifecycle.State(cur.State) != lifecycle.StatePurging), nil
}

func (notPurged) Err() error { return registrynamespace.Conflicts().Update() }

// noLifetime is the soft delete and the restore a namespace does not have.
type noLifetime struct{}

func (noLifetime) Update(context.Context, pgx.Tx) (row.Updated[registrynamespace.Namespace], error) {
	return row.Updated[registrynamespace.Namespace]{}, nil
}

func (noLifetime) Guards() []row.Guard { return nil }

// purgeRequestSpec is the row.PurgeRequester of a namespace: one statement that sets
// desired_state of a ready namespace. A namespace whose purge is requested is returned as it
// is, Unchanged; a namespace under purge is a conflict.
type purgeRequestSpec struct {
	q  *sqlgen.Queries
	id entity.ContainerRegistryNamespaceID
}

func (p purgeRequestSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[registrynamespace.Namespace], error) {
	r, found, err := db.Optional(p.q.RequestPurgeContainerRegistryNamespace(ctx, tx, p.id))
	if err != nil {
		return row.Updated[registrynamespace.Namespace]{}, db.TranslateError(err, registrynamespace.Type(), errcode.Purge)
	}
	if found {
		v, err := toNamespace(sqlgen.GetContainerRegistryNamespaceRow(r))
		return row.Updated[registrynamespace.Namespace]{Value: v, Change: row.Changed}, err
	}
	cur, found, err := db.Optional(p.q.GetContainerRegistryNamespace(ctx, tx, p.id))
	if err != nil {
		return row.Updated[registrynamespace.Namespace]{}, db.TranslateError(err, registrynamespace.Type(), errcode.Purge)
	}
	if !found {
		return row.Updated[registrynamespace.Namespace]{}, nil
	}
	v, err := toNamespace(cur)
	if err != nil {
		return row.Updated[registrynamespace.Namespace]{}, err
	}
	if v.DesiredState == lifecycle.DesiredPurged {
		return row.Updated[registrynamespace.Namespace]{Value: v, Change: row.Unchanged}, nil
	}
	return row.Updated[registrynamespace.Namespace]{}, registrynamespace.Conflicts().Purge()
}

func (purgeRequestSpec) Guards() []row.Guard { return nil }
