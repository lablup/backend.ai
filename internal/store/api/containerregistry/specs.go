package registrystore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/containerregistry/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// createSpec is the row.EntityCreator of a server: the row, the node and the global scope
// that owns and governs it. Record writes the first state after the graph rows.
type createSpec struct {
	q       *sqlgen.Queries
	in      containerregistry.CreateInput
	global  entity.RuntimeID
	history *history.Writer
}

func (c createSpec) Insert(ctx context.Context, tx pgx.Tx) (containerregistry.Registry, error) {
	sslVerify := true
	if c.in.SslVerify != nil {
		sslVerify = *c.in.SslVerify
	}
	created, err := c.q.CreateContainerRegistry(ctx, tx, sqlgen.CreateContainerRegistryParams{
		RegistryName: c.in.RegistryName,
		Url:          c.in.URL,
		Type:         c.in.Type,
		Settings:     c.in.Settings.JSON(),
		SslVerify:    sslVerify,
	})
	if err != nil {
		return containerregistry.Registry{}, db.TranslateError(err, containerregistry.Type(), errcode.Create)
	}
	return toRegistry(sqlgen.GetContainerRegistryRow(created))
}

func (c createSpec) Record(ctx context.Context, tx pgx.Tx, v containerregistry.Registry) error {
	return c.history.RecordState(ctx, tx, history.StateChange{Target: v.ID.Runtime(), To: v.State})
}

func (createSpec) Target(v containerregistry.Registry) entity.RuntimeID { return v.ID.Runtime() }

func (c createSpec) CreatedIn(containerregistry.Registry) []entity.RuntimeID {
	return []entity.RuntimeID{c.global}
}

func (createSpec) Preconditions() []row.Precondition { return nil }

// updateSpec is the row.Updater of the fields a user edits. A server whose purge is
// requested is not updated: the statement skips it and the guard names the conflict.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.ContainerRegistryID
	in containerregistry.UpdateInput
}

// checkSettings checks the new settings against the type of the server. A server that does
// not exist passes: the statement then reports it missing.
func (u updateSpec) checkSettings(ctx context.Context, tx pgx.Tx, v entityext.Settings) error {
	cur, found, err := db.Optional(u.q.GetContainerRegistry(ctx, tx, u.id))
	if err != nil {
		return db.TranslateError(err, containerregistry.Type(), errcode.Update)
	}
	if !found {
		return nil
	}
	return containerregistry.CheckServerSettings(errcode.Update, cur.Type, v)
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[containerregistry.Registry], error) {
	p := sqlgen.UpdateContainerRegistryParams{ID: u.id}
	if v, ok := u.in.RegistryName.Get(); ok {
		p.RegistryName = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.URL.Get(); ok {
		p.Url = pgtype.Text{String: v, Valid: true}
	}
	if v, ok := u.in.SslVerify.Get(); ok {
		p.SslVerify = pgtype.Bool{Bool: v, Valid: true}
	}
	if v, ok := u.in.Settings.Get(); ok {
		if err := u.checkSettings(ctx, tx, v); err != nil {
			return row.Updated[containerregistry.Registry]{}, err
		}
		p.Settings = v.JSON()
	}
	r, found, err := db.Optional(u.q.UpdateContainerRegistry(ctx, tx, p))
	if err != nil {
		return row.Updated[containerregistry.Registry]{}, db.TranslateError(err, containerregistry.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[containerregistry.Registry]{}, nil
	}
	v, err := toRegistry(sqlgen.GetContainerRegistryRow(r))
	if err != nil {
		return row.Updated[containerregistry.Registry]{}, err
	}
	return row.Updated[containerregistry.Registry]{Value: v, Change: row.Changed}, nil
}

func (u updateSpec) Guards() []row.Guard {
	return []row.Guard{notPurged{q: u.q, id: u.id}}
}

// notPurged holds for a server whose purge is neither requested nor under way, and for a
// row that does not exist.
type notPurged struct {
	q  *sqlgen.Queries
	id entity.ContainerRegistryID
}

func (g notPurged) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(g.q.GetContainerRegistry(ctx, tx, g.id))
	if err != nil {
		return false, db.TranslateError(err, containerregistry.Type(), errcode.Update)
	}
	return !found || (cur.DesiredState.String == "" && lifecycle.State(cur.State) != lifecycle.StatePurging), nil
}

func (notPurged) Err() error { return containerregistry.Conflicts().Update() }

// noLifetime is the soft delete and the restore a server does not have.
type noLifetime struct{}

func (noLifetime) Update(context.Context, pgx.Tx) (row.Updated[containerregistry.Registry], error) {
	return row.Updated[containerregistry.Registry]{}, nil
}

func (noLifetime) Guards() []row.Guard { return nil }

// purgeRequestSpec is the row.PurgeRequester of a server: one statement that sets
// desired_state of a ready server. A server whose purge is requested is returned as it is,
// Unchanged; a server under purge is a conflict.
type purgeRequestSpec struct {
	q  *sqlgen.Queries
	id entity.ContainerRegistryID
}

func (p purgeRequestSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[containerregistry.Registry], error) {
	r, found, err := db.Optional(p.q.RequestPurgeContainerRegistry(ctx, tx, p.id))
	if err != nil {
		return row.Updated[containerregistry.Registry]{}, db.TranslateError(err, containerregistry.Type(), errcode.Purge)
	}
	if found {
		v, err := toRegistry(sqlgen.GetContainerRegistryRow(r))
		return row.Updated[containerregistry.Registry]{Value: v, Change: row.Changed}, err
	}
	cur, found, err := db.Optional(p.q.GetContainerRegistry(ctx, tx, p.id))
	if err != nil {
		return row.Updated[containerregistry.Registry]{}, db.TranslateError(err, containerregistry.Type(), errcode.Purge)
	}
	if !found {
		return row.Updated[containerregistry.Registry]{}, nil
	}
	v, err := toRegistry(cur)
	if err != nil {
		return row.Updated[containerregistry.Registry]{}, err
	}
	if v.DesiredState == lifecycle.DesiredPurged {
		return row.Updated[containerregistry.Registry]{Value: v, Change: row.Unchanged}, nil
	}
	return row.Updated[containerregistry.Registry]{}, containerregistry.Conflicts().Purge()
}

func (purgeRequestSpec) Guards() []row.Guard { return nil }
