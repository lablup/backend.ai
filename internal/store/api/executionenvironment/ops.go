package executionenvironmentstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes an execution environment with its permission graph node in the global scope. The
// gate is the global CREATE. A taken name is a conflict.
func (s *Store) Create(ctx context.Context, in executionenvironment.CreateInput) (executionenvironment.ExecutionEnvironment, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the row it made.
type createWrite struct {
	s  *Store
	in executionenvironment.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: executionenvironment.CreateOperation()}
}

// References is the READ of the credential the environment names.
func (w createWrite) References() []rbac.Requirement { return credentialReferences(w.in.CredentialID) }

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (executionenvironment.ExecutionEnvironment, error) {
	if err := w.in.Validate(); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	if err := w.s.checkCredential(ctx, tx, errcode.Create, w.in.CredentialID); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	return row.Create(ctx, w.s.graph, tx, createSpec{q: w.s.q, in: w.in, global: w.s.global})
}

func (createWrite) AuditTargets(v executionenvironment.ExecutionEnvironment) []entity.RuntimeID {
	return []entity.RuntimeID{v.ID.Runtime()}
}

// Get returns an execution environment, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.ExecutionEnvironmentID) (executionenvironment.ExecutionEnvironment, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each execution environment of ids. One the acting user cannot read or that does
// not exist is in Failed.
func (s *Store) BulkGet(ctx context.Context, ids []entity.ExecutionEnvironmentID) (query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields sent: a field left out stays, the CA bundle and the data gid are
// cleared by null, and a null node label key sets the default key. A credential that is set is checked as in Create. The
// name and the kind do not change.
func (s *Store) Update(ctx context.Context, id entity.ExecutionEnvironmentID, in executionenvironment.UpdateInput) (executionenvironment.ExecutionEnvironment, error) {
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update: the standard update with the READ of the new credential
// in References and the check of its kind.
type updateWrite struct {
	s  *Store
	id entity.ExecutionEnvironmentID
	in executionenvironment.UpdateInput
}

func (w updateWrite) Requirement() rbac.Requirement {
	return rbac.SingleRequirement{Op: executionenvironment.UpdateOperation(), ID: w.id.Runtime()}
}

func (w updateWrite) References() []rbac.Requirement { return credentialReferences(w.in.CredentialID) }

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (executionenvironment.ExecutionEnvironment, error) {
	if err := w.in.Validate(); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	if w.in.IsEmpty() {
		return w.s.rows.Read(ctx, tx, w.id, errcode.Update)
	}
	if err := w.s.checkCredential(ctx, tx, errcode.Update, w.in.CredentialID); err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	u, err := row.Update(ctx, tx, w.s.rows.UpdateRow(w.id, w.in))
	if err != nil {
		return executionenvironment.ExecutionEnvironment{}, err
	}
	if u.Change == row.Missing {
		return executionenvironment.ExecutionEnvironment{}, errcode.NewEntity(executionenvironment.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

func (w updateWrite) AuditTargets(executionenvironment.ExecutionEnvironment) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

// credentialReferences is the READ of a credential a write names, none for no credential.
func credentialReferences(id *entity.CredentialID) []rbac.Requirement {
	if id == nil {
		return nil
	}
	return []rbac.Requirement{rbac.SingleRequirement{Op: executionenvironment.ReadCredentialOperation(), ID: id.Runtime()}}
}

// checkCredential checks that a credential a write names is ready and holds a token. The READ
// of the credential is a reference of the write.
func (s *Store) checkCredential(ctx context.Context, tx pgx.Tx, op errcode.Operation, id *entity.CredentialID) error {
	if id == nil {
		return nil
	}
	kind, err := s.q.GetCredentialType(ctx, tx, *id)
	if err != nil {
		return db.TranslateError(err, entity.CredentialKind{}.Type(), op)
	}
	if kind != executionenvironment.CredentialKindToken {
		return executionenvironment.CredentialNotToken(op, kind)
	}
	return nil
}

// PartialBulkUpdate updates each execution environment of items one by one: an item that
// sets a credential needs the READ of it as a reference of its own write. An item that fails with
// an entity error is in Failed and does not undo the others; any other error is the error of the
// call, and the items done before it stay committed.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []executionenvironment.UpdateItem) (query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment], error) {
	var out query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment]
	ids := make([]entity.ExecutionEnvironmentID, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	if err := executionenvironment.ValidateBulkIDs(errcode.Update, ids); err != nil {
		return out, err
	}
	for _, it := range items {
		v, err := s.Update(ctx, it.ID, it.Input)
		if err != nil {
			if _, ok := err.(*errcode.Error); !ok {
				return query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment]{}, err
			}
			out.Failed = append(out.Failed, query.Failure[entity.ExecutionEnvironmentID]{ID: it.ID, Err: err})
			continue
		}
		out.Successes = append(out.Successes, v)
	}
	return out, nil
}

// Purge deletes the row and its graph node in the request, and returns the row as it was.
func (s *Store) Purge(ctx context.Context, id entity.ExecutionEnvironmentID) (executionenvironment.ExecutionEnvironment, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge deletes each row of ids. An item that fails is in Failed and does not undo
// the others.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []entity.ExecutionEnvironmentID) (query.Partial[entity.ExecutionEnvironmentID, executionenvironment.ExecutionEnvironment], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}
