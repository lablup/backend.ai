package datasourcestore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/datasource/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a data source. The gate is the global CREATE. The kind, the config and the
// secret must fit the plugin, and the secret is stored encrypted. A taken name, and a second
// default data source of the signal, are a conflict.
func (s *Store) Create(ctx context.Context, in datasource.CreateInput) (datasource.DataSource, error) {
	return pipeline.Write(ctx, s.env, createWrite{s: s, in: in})
}

// Get returns a data source, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id datasourceentity.DataSourceID) (datasource.DataSource, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each data source of ids. One the acting user cannot read or that does not exist
// is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []datasourceentity.DataSourceID) (query.Partial[datasourceentity.DataSourceID, datasource.DataSource], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// GlobalSearch searches the data sources (a superadmin or a monitor).
func (s *Store) GlobalSearch(ctx context.Context, in datasource.SearchInput) (query.Result[datasource.DataSource], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// Update changes the fields sent. The new config and secret are checked together, against the
// stored ones for the part left out. Setting is_default moves the default of the signal here.
func (s *Store) Update(ctx context.Context, id datasourceentity.DataSourceID, in datasource.UpdateInput) (datasource.DataSource, error) {
	return standard.Update(ctx, s.std, s.rows, updateItem{id: id, in: in})
}

// Purge deletes a data source and returns it as it was. The default data source and one that
// agents are linked to are a conflict.
func (s *Store) Purge(ctx context.Context, id datasourceentity.DataSourceID) (datasource.DataSource, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

type updateItem struct {
	id datasourceentity.DataSourceID
	in datasource.UpdateInput
}

func (u updateItem) ItemID() datasourceentity.DataSourceID { return u.id }

func (u updateItem) ItemInput() datasource.UpdateInput { return u.in }

// createWrite is the write of Create. The audit entry names the data source it made.
type createWrite struct {
	s  *Store
	in datasource.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: datasource.CreateOperation()}
}

func (createWrite) AuditTargets(v datasource.DataSource) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (datasource.DataSource, error) {
	var none datasource.DataSource
	s, in, op := w.s, w.in, errcode.Create
	if err := in.Validate(); err != nil {
		return none, err
	}
	secret := in.Secret
	if secret != nil {
		var err error
		if secret, err = datasource.MergeSecret(op, nil, secret); err != nil {
			return none, err
		}
	}
	config, err := s.kinds.Validate(op, datasource.PluginInput{Signal: in.Signal, Kind: in.Kind, Config: in.Config, Secret: secret})
	if err != nil {
		return none, err
	}
	if err := s.checkName(ctx, tx, nameCheck{op: op, name: in.Name}); err != nil {
		return none, err
	}
	if in.IsDefault {
		has, err := s.q.HasDefaultDataSource(ctx, tx, string(in.Signal))
		if err != nil {
			return none, translate(err, op)
		}
		if has {
			return none, conflict(op, "the signal has a default data source already")
		}
	}
	stored, err := s.encrypt(ctx, secret)
	if err != nil {
		return none, err
	}
	got, err := s.q.CreateDataSource(ctx, tx, sqlgen.CreateDataSourceParams{
		Name: in.Name, Signal: string(in.Signal), Kind: in.Kind, Config: config, Secret: stored, IsDefault: in.IsDefault,
	})
	if err != nil {
		return none, translate(err, op)
	}
	return toSource(sqlgen.GetDataSourceRow(got)), nil
}

// purgeSpec is the row.Purger of a data source. PurgeNow locks the row first, which serializes
// it with a move of the default, and a link waits for it on the foreign key.
type purgeSpec struct {
	s  *Store
	id datasourceentity.DataSourceID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.PurgeDataSource(ctx, tx, p.id)
	if err != nil {
		return false, translate(err, errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{defaultConflict(p), linkedConflict(p)}
}

// defaultConflict refuses the purge of the default data source of a signal.
type defaultConflict purgeSpec

func (c defaultConflict) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	isDefault, err := c.s.q.LockDataSourceForPurge(ctx, tx, c.id)
	if err != nil {
		return false, translate(err, errcode.Purge)
	}
	return isDefault, nil
}

func (defaultConflict) Err() error {
	return conflict(errcode.Purge, "the default data source cannot be purged")
}

// linkedConflict refuses the purge of a data source that agents are linked to.
type linkedConflict purgeSpec

func (c linkedConflict) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	linked, err := c.s.q.DataSourceHasAgents(ctx, tx, c.id)
	if err != nil {
		return false, translate(err, errcode.Purge)
	}
	return linked, nil
}

func (linkedConflict) Err() error {
	return conflict(errcode.Purge, "agents are linked to the data source")
}

// updateSpec is the row.Updater of a data source.
type updateSpec struct {
	s  *Store
	id datasourceentity.DataSourceID
	in datasource.UpdateInput
}

func (updateSpec) Guards() []row.Guard { return nil }

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[datasource.DataSource], error) {
	s, in, op := u.s, u.in, errcode.Update
	var none row.Updated[datasource.DataSource]
	// The signal does not change, so it is read before the locks.
	signal, found, err := db.Optional(s.q.GetDataSourceSignal(ctx, tx, u.id))
	if err != nil {
		return none, translate(err, op)
	}
	if !found {
		return none, nil
	}
	moves := in.IsDefault != nil && *in.IsDefault
	if moves {
		// Every move of the default of a signal locks all its rows in id order first, and the
		// statements after the lock see the move that committed before.
		if _, err := s.q.LockDataSourcesOfSignal(ctx, tx, signal); err != nil {
			return none, translate(err, op)
		}
	}
	cur, found, err := db.Optional(s.q.LockDataSource(ctx, tx, u.id))
	if err != nil {
		return none, translate(err, op)
	}
	if !found {
		return none, nil
	}
	p := sqlgen.UpdateDataSourceParams{ID: u.id}
	if in.Name != nil {
		if err := s.checkName(ctx, tx, nameCheck{op: op, name: *in.Name, id: &u.id}); err != nil {
			return none, err
		}
		p.Name = pgtype.Text{String: *in.Name, Valid: true}
	}
	if in.Config != nil || !in.Secret.IsOmitted() {
		var secret []byte
		change, set := in.Secret.Get()
		if !in.Secret.IsNull() {
			if secret, err = s.decrypt(ctx, cur.Secret); err != nil {
				return none, err
			}
		}
		if set {
			if secret, err = datasource.MergeSecret(op, secret, change); err != nil {
				return none, err
			}
		}
		raw := in.Config
		if raw == nil {
			raw = cur.Config.JSON()
		}
		config, err := s.kinds.Validate(op, datasource.PluginInput{
			Signal: datasource.Signal(cur.Signal), Kind: cur.Kind, Config: raw, Secret: secret,
		})
		if err != nil {
			return none, err
		}
		if in.Config != nil {
			p.Config = config.JSON()
		}
		if !in.Secret.IsOmitted() {
			p.SetSecret = true
			if p.Secret, err = s.encrypt(ctx, secret); err != nil {
				return none, err
			}
		}
	}
	if in.IsDefault != nil {
		p.IsDefault = pgtype.Bool{Bool: *in.IsDefault, Valid: true}
	}
	if moves {
		if err := s.q.ClearDefaultDataSource(ctx, tx, sqlgen.ClearDefaultDataSourceParams{Signal: signal, ID: u.id}); err != nil {
			return none, translate(err, op)
		}
	}
	got, err := s.q.UpdateDataSource(ctx, tx, p)
	if err != nil {
		return none, translate(err, op)
	}
	return row.Updated[datasource.DataSource]{Value: toSource(sqlgen.GetDataSourceRow(got)), Change: row.Changed}, nil
}

// nameCheck is the name a write sets; id is the row that keeps it, nil for a create.
type nameCheck struct {
	op   errcode.Operation
	name string
	id   *datasourceentity.DataSourceID
}

// checkName answers a conflict that says so for a taken name. The unique constraint stays the
// guard of a name taken after the check.
func (s *Store) checkName(ctx context.Context, tx pgx.Tx, c nameCheck) error {
	p := sqlgen.DataSourceNameTakenParams{Name: c.name}
	if c.id != nil {
		p.ID.UUID, p.ID.Valid = c.id.UUID(), true
	}
	taken, err := s.q.DataSourceNameTaken(ctx, tx, p)
	if err != nil {
		return translate(err, c.op)
	}
	if taken {
		return conflict(c.op, "the name of the data source is taken")
	}
	return nil
}

func (s *Store) encrypt(ctx context.Context, raw []byte) (pgtype.Text, error) {
	if raw == nil {
		return pgtype.Text{}, nil
	}
	enc, err := s.secret.Encrypt(ctx, string(raw))
	if err != nil {
		return pgtype.Text{}, err
	}
	return pgtype.Text{String: enc, Valid: true}, nil
}

// decrypt returns the JSON object of a stored secret, nil for none.
func (s *Store) decrypt(ctx context.Context, stored pgtype.Text) ([]byte, error) {
	if !stored.Valid {
		return nil, nil
	}
	plain, err := s.secret.Decrypt(ctx, stored.String)
	if err != nil {
		return nil, errcode.NewEntity(datasource.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	return []byte(plain), nil
}

func conflict(op errcode.Operation, msg string) error {
	return errcode.NewEntity(datasource.Type(), op, errcode.Conflict).WithMsg(msg)
}

func translate(err error, op errcode.Operation) error {
	return db.TranslateError(err, datasource.Type(), op)
}

func toSource(r sqlgen.GetDataSourceRow) datasource.DataSource {
	return datasource.DataSource{
		ID: r.ID, Name: r.Name, Signal: datasource.Signal(r.Signal), Kind: r.Kind, Config: r.Config,
		HasSecret: r.HasSecret, IsDefault: r.IsDefault, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}
