package artifactstore

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/store/api/artifact/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// updateSpec is the row.Updater of the fields a user edits.
type updateSpec struct {
	q  *sqlgen.Queries
	id entity.ArtifactID
	in artifact.UpdateInput
}

func (u updateSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[artifact.Artifact], error) {
	p := sqlgen.UpdateArtifactParams{ID: u.id}
	if !u.in.Description.IsOmitted() {
		p.SetDescription = true
		if v, ok := u.in.Description.Get(); ok {
			p.Description = pgtype.Text{String: v, Valid: true}
		}
	}
	if v, ok := u.in.Readonly.Get(); ok {
		p.Readonly = pgtype.Bool{Bool: v, Valid: true}
	}
	r, found, err := db.Optional(u.q.UpdateArtifact(ctx, tx, p))
	if err != nil {
		return row.Updated[artifact.Artifact]{}, db.TranslateError(err, artifact.Type(), errcode.Update)
	}
	if !found {
		return row.Updated[artifact.Artifact]{}, nil
	}
	return row.Updated[artifact.Artifact]{Value: toArtifact(sqlgen.GetArtifactRow(r)), Change: row.Changed}, nil
}

func (updateSpec) Guards() []row.Guard { return nil }

// moveSpec is the row.Updater of a soft delete and a restore: state and deleted_at change
// together. A row already in the asked state is Unchanged.
type moveSpec struct {
	s       *Store
	id      entity.ArtifactID
	restore bool
}

func (m moveSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[artifact.Artifact], error) {
	op := errcode.SoftDelete
	var (
		r     sqlgen.GetArtifactRow
		found bool
		err   error
	)
	if m.restore {
		op = errcode.Restore
		var got sqlgen.RestoreArtifactRow
		got, found, err = db.Optional(m.s.q.RestoreArtifact(ctx, tx, m.id))
		r = sqlgen.GetArtifactRow(got)
	} else {
		var got sqlgen.SoftDeleteArtifactRow
		got, found, err = db.Optional(m.s.q.SoftDeleteArtifact(ctx, tx, m.id))
		r = sqlgen.GetArtifactRow(got)
	}
	if err != nil {
		return row.Updated[artifact.Artifact]{}, db.TranslateError(err, artifact.Type(), op)
	}
	if found {
		return row.Updated[artifact.Artifact]{Value: toArtifact(r), Change: row.Changed}, nil
	}
	cur, found, err := db.Optional(m.s.q.GetArtifact(ctx, tx, m.id))
	if err != nil {
		return row.Updated[artifact.Artifact]{}, db.TranslateError(err, artifact.Type(), op)
	}
	if !found {
		return row.Updated[artifact.Artifact]{}, nil
	}
	return row.Updated[artifact.Artifact]{Value: toArtifact(cur), Change: row.Unchanged}, nil
}

func (moveSpec) Guards() []row.Guard { return nil }

// missingSpec is the purge request an artifact does not have.
type missingSpec struct{}

func (missingSpec) Update(context.Context, pgx.Tx) (row.Updated[artifact.Artifact], error) {
	return row.Updated[artifact.Artifact]{}, nil
}

func (missingSpec) Guards() []row.Guard { return nil }

// purgeSpec is the row.Purger of an artifact. The conflicts refuse an artifact that is not
// soft deleted and one that has a revision that is not scanned or has a request.
type purgeSpec struct {
	s  *Store
	id entity.ArtifactID
}

func (p purgeSpec) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := p.s.q.DeleteArtifact(ctx, tx, p.id)
	if err != nil {
		return false, db.TranslateError(err, artifact.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (p purgeSpec) Target() entity.RuntimeID { return p.id.Runtime() }

func (purgeSpec) Guards() []row.Guard { return nil }

func (p purgeSpec) Conflicts() []row.Conflict {
	return []row.Conflict{notDeleted(p), busyRevisions(p)}
}

// notDeleted holds for an artifact that is not soft deleted.
type notDeleted struct {
	s  *Store
	id entity.ArtifactID
}

func (c notDeleted) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	cur, found, err := db.Optional(c.s.q.GetArtifact(ctx, tx, c.id))
	if err != nil {
		return false, db.TranslateError(err, artifact.Type(), errcode.Purge)
	}
	return found && lifecycle.State(cur.State) != lifecycle.StateDeleted, nil
}

func (notDeleted) Err() error { return artifact.PurgeConflict("purge needs a soft deleted artifact") }

// busyRevisions holds for an artifact that has a revision that is not scanned or that has a
// request.
type busyRevisions struct {
	s  *Store
	id entity.ArtifactID
}

func (c busyRevisions) Exists(ctx context.Context, tx pgx.Tx) (bool, error) {
	n, err := c.s.q.CountBusyRevisions(ctx, tx, c.id)
	if err != nil {
		return false, db.TranslateError(err, artifact.Type(), errcode.Purge)
	}
	return n > 0, nil
}

func (busyRevisions) Err() error {
	return artifact.PurgeConflict("the artifact has a revision that is not scanned or has a request: clean it up first")
}
