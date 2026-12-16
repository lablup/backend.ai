package bootstrapscriptstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/bootstrapscript/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Create makes a script of a user with its first revision. The script is not the default and
// is stored normalized. The gate is the UPDATE of the user.
func (s *Store) Create(ctx context.Context, in bootstrapscript.CreateInput) (bootstrapscript.Script, error) {
	script, err := in.Validate()
	if err != nil {
		return bootstrapscript.Script{}, err
	}
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return bootstrapscript.Script{}, errcode.NewEntity(bootstrapscript.Type(), errcode.Create, errcode.Unauthorized).WithMsg("no acting user")
	}
	return pipeline.Write(ctx, s.env, createWrite{s: s, owner: in.UserID, script: script, creator: acting.ID})
}

// createWrite is the write of Create.
type createWrite struct {
	s       *Store
	owner   entity.UserID
	script  string
	creator entity.UserID
}

func (w createWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: bootstrapscript.CreateOperation(), ID: w.owner.Runtime()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (bootstrapscript.Script, error) {
	typ := bootstrapscript.Type()
	got, err := w.s.q.CreateBootstrapScript(ctx, tx, w.owner)
	if err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, typ, errcode.Create)
	}
	rev, err := w.s.q.CreateBootstrapScriptRevision(ctx, tx, sqlgen.CreateBootstrapScriptRevisionParams{
		ScriptID: got.ID, Script: w.script, CreatorID: &w.creator,
	})
	if err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, typ, errcode.Create)
	}
	return scriptRow{ID: got.ID, UserID: got.UserID, CreatedAt: got.CreatedAt, LatestRevisionID: rev.ID}.script(), nil
}

// Get returns a script. The gate is the UPDATE of its owner user: a script of an owner the
// acting user may not update is as if it did not exist. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error) {
	return pipeline.Read(ctx, s.env, getRead{s: s, id: id})
}

// getRead is the read of Get.
type getRead struct {
	s  *Store
	id entity.BootstrapScriptID
}

func (getRead) Requirement() rbac.Requirement {
	return rbac.FieldOwnerRequirement{Op: bootstrapscript.GetOperation()}
}

func (r getRead) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return r.s.ownerOf(ctx, tx, r.id, errcode.Read)
}

func (getRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r getRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (bootstrapscript.Script, error) {
	return r.s.load(ctx, tx, r.id, errcode.Read)
}

// BulkGet reads each script of ids. One whose owner the acting user may not update, or that
// does not exist, is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.BootstrapScriptID) (query.Partial[entity.BootstrapScriptID, bootstrapscript.Script], error) {
	return pipeline.ReadBulk(ctx, s.env, bulkGetRead{s: s, ids: ids})
}

// bulkGetRead is the bulk read of BulkGet.
type bulkGetRead struct {
	s   *Store
	ids []entity.BootstrapScriptID
}

func (bulkGetRead) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: bootstrapscript.BulkGetOperation(), Kind: rbac.BulkFieldOwners}
}

func (bulkGetRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r bulkGetRead) Items() []entity.BootstrapScriptID { return r.ids }

// Targets is not called: the owners are read by FieldOwners.
func (bulkGetRead) Targets(entity.BootstrapScriptID) []entity.RuntimeID { return nil }

func (r bulkGetRead) FieldOwners(ctx context.Context, tx pgx.Tx, ids []entity.BootstrapScriptID) ([]entity.RuntimeID, error) {
	return r.s.ownersOf(ctx, tx, ids, errcode.Read)
}

func (r bulkGetRead) Read(ctx context.Context, tx pgx.Tx, id entity.BootstrapScriptID) (bootstrapscript.Script, error) {
	return r.s.load(ctx, tx, id, errcode.Read)
}

// AddRevision writes the revision after the highest number of the script, under the lock of
// the script, and returns it. The script is stored normalized and the revisions before stay.
// The gate is the UPDATE of the owner user.
func (s *Store) AddRevision(ctx context.Context, id entity.BootstrapScriptID, in bootstrapscript.RevisionInput) (bootstrapscript.Revision, error) {
	script, err := in.Validate()
	if err != nil {
		return bootstrapscript.Revision{}, err
	}
	acting, ok := requestctx.ActingUser(ctx)
	if !ok {
		return bootstrapscript.Revision{}, errcode.NewEntity(bootstrapscript.Type(), errcode.Update, errcode.Unauthorized).WithMsg("no acting user")
	}
	return pipeline.Write(ctx, s.env, addRevisionWrite{ownedWrite: ownedWrite{s: s, id: id, op: bootstrapscript.AddRevisionOperation()}, script: script, creator: acting.ID})
}

// ownedWrite is the part of the writes by id: the gate is an operation on the owner user of the script.
type ownedWrite struct {
	s  *Store
	id entity.BootstrapScriptID
	op rbac.SingleOp
}

func (w ownedWrite) Requirement() rbac.Requirement { return rbac.FieldOwnerRequirement{Op: w.op} }

func (w ownedWrite) FieldOwners(ctx context.Context, tx pgx.Tx) ([]entity.RuntimeID, error) {
	return w.s.ownerOf(ctx, tx, w.id, w.op.CodeOperation)
}

// AuditDetail names the script.
func (w ownedWrite) AuditDetail() string { return "bootstrap script " + w.id.String() }

type addRevisionWrite struct {
	ownedWrite
	script  string
	creator entity.UserID
}

func (w addRevisionWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (bootstrapscript.Revision, error) {
	if _, err := w.s.q.LockBootstrapScript(ctx, tx, w.id.UUID()); err != nil {
		return bootstrapscript.Revision{}, db.TranslateError(err, bootstrapscript.Type(), errcode.Update)
	}
	got, err := w.s.q.CreateBootstrapScriptRevision(ctx, tx, sqlgen.CreateBootstrapScriptRevisionParams{
		ScriptID: w.id.UUID(), Script: w.script, CreatorID: &w.creator,
	})
	if err != nil {
		return bootstrapscript.Revision{}, db.TranslateError(err, bootstrapscript.Type(), errcode.Update)
	}
	return revisionOf(got), nil
}

// SwitchDefault makes the script the default of its user. The default row of the user is
// upserted, so the script that was the default is not any more.
func (s *Store) SwitchDefault(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error) {
	return pipeline.Write(ctx, s.env, switchDefaultWrite{ownedWrite{s: s, id: id, op: bootstrapscript.SwitchDefaultOperation()}})
}

type switchDefaultWrite struct{ ownedWrite }

func (w switchDefaultWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (bootstrapscript.Script, error) {
	cur, err := w.s.q.LockBootstrapScript(ctx, tx, w.id.UUID())
	if err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, bootstrapscript.Type(), errcode.Update)
	}
	if err := w.s.q.UpsertDefaultBootstrapScript(ctx, tx, sqlgen.UpsertDefaultBootstrapScriptParams{UserID: cur.UserID, ScriptID: cur.ID}); err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, bootstrapscript.Type(), errcode.Update)
	}
	return w.s.load(ctx, tx, w.id, errcode.Update)
}

// UnsetDefault removes the default of the user if the script is the default. A script that is
// not the default is returned as it is.
func (s *Store) UnsetDefault(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error) {
	return pipeline.Write(ctx, s.env, unsetDefaultWrite{ownedWrite{s: s, id: id, op: bootstrapscript.UnsetDefaultOperation()}})
}

type unsetDefaultWrite struct{ ownedWrite }

func (w unsetDefaultWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (bootstrapscript.Script, error) {
	if _, err := w.s.q.LockBootstrapScript(ctx, tx, w.id.UUID()); err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, bootstrapscript.Type(), errcode.Update)
	}
	if _, err := w.s.q.DeleteDefaultBootstrapScript(ctx, tx, w.id.UUID()); err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, bootstrapscript.Type(), errcode.Update)
	}
	return w.s.load(ctx, tx, w.id, errcode.Update)
}

// Purge deletes a script with its revisions and returns it as it was. The default script is a
// conflict.
func (s *Store) Purge(ctx context.Context, id entity.BootstrapScriptID) (bootstrapscript.Script, error) {
	return pipeline.Write(ctx, s.env, purgeWrite{ownedWrite{s: s, id: id, op: bootstrapscript.PurgeOperation()}})
}

type purgeWrite struct{ ownedWrite }

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (bootstrapscript.Script, error) {
	typ := bootstrapscript.Type()
	if _, err := w.s.q.LockBootstrapScript(ctx, tx, w.id.UUID()); err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, typ, errcode.Purge)
	}
	cur, err := w.s.load(ctx, tx, w.id, errcode.Purge)
	if err != nil {
		return bootstrapscript.Script{}, err
	}
	if cur.IsDefault {
		return bootstrapscript.Script{}, bootstrapscript.DefaultPurge()
	}
	n, err := w.s.q.DeleteBootstrapScript(ctx, tx, w.id.UUID())
	if err != nil {
		return bootstrapscript.Script{}, db.TranslateError(err, typ, errcode.Purge)
	}
	if n == 0 {
		return bootstrapscript.Script{}, errcode.NewEntity(typ, errcode.Purge, errcode.NotFound)
	}
	return cur, nil
}
