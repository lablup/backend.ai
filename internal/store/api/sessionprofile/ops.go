package sessionprofilestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// Create makes a session profile, its permission graph node, and the resources and mounts of
// its kernel. The gate is the global create. A name in use is a conflict, and an image, a
// resource slot or a vfolder that does not exist is invalid input.
func (s *Store) Create(ctx context.Context, in sessionprofile.CreateInput) (sessionprofile.Profile, error) {
	return pipeline.Write(ctx, s.std.Pipeline, createWrite{s: s, in: in})
}

// createWrite is the write of Create. The audit entry names the profile it made.
type createWrite struct {
	s  *Store
	in sessionprofile.CreateInput
}

func (createWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: sessionprofile.CreateOperation()}
}

func (w createWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessionprofile.Profile, error) {
	if err := w.in.Validate(); err != nil {
		return sessionprofile.Profile{}, err
	}
	return row.Create(ctx, w.s.std.Graph, tx, createSpec(w))
}

func (createWrite) AuditTargets(p sessionprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{p.ID.Runtime()}
}

// Get returns a session profile, read from the primary. A read records no audit entry.
func (s *Store) Get(ctx context.Context, id entity.SessionProfileID) (sessionprofile.Profile, error) {
	return standard.Get(ctx, s.std, s.rows, id)
}

// BulkGet reads each profile of ids. One the acting user cannot read or that does not exist
// is in Failed and does not undo the others.
func (s *Store) BulkGet(ctx context.Context, ids []entity.SessionProfileID) (query.Partial[entity.SessionProfileID, sessionprofile.Profile], error) {
	return standard.BulkGet(ctx, s.std, s.rows, ids)
}

// Update changes the fields a user edits: a field left out stays, a null clears a nullable
// column, and a list that is set replaces the stored list. The gate is the global update,
// which only a superadmin passes.
func (s *Store) Update(ctx context.Context, id entity.SessionProfileID, in sessionprofile.UpdateInput) (sessionprofile.Profile, error) {
	return pipeline.Write(ctx, s.std.Pipeline, updateWrite{s: s, id: id, in: in})
}

// updateWrite is the write of Update.
type updateWrite struct {
	s  *Store
	id entity.SessionProfileID
	in sessionprofile.UpdateInput
}

func (updateWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: sessionprofile.UpdateOperation()}
}

func (w updateWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessionprofile.Profile, error) {
	if err := w.in.Validate(); err != nil {
		return sessionprofile.Profile{}, err
	}
	cur, err := w.s.lock(ctx, tx, w.id, errcode.Update)
	if err != nil {
		return sessionprofile.Profile{}, err
	}
	if w.in.IsEmpty() {
		return cur, nil
	}
	if err := w.s.checkUpdateReferences(ctx, tx, w.in); err != nil {
		return sessionprofile.Profile{}, err
	}
	u, err := row.Update(ctx, tx, updateSpec(w))
	if err != nil {
		return sessionprofile.Profile{}, err
	}
	if u.Change == row.Missing {
		return sessionprofile.Profile{}, errcode.NewEntity(sessionprofile.Type(), errcode.Update, errcode.NotFound)
	}
	return u.Value, nil
}

func (w updateWrite) AuditTargets(sessionprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}

// checkUpdateReferences checks the image, the resources and the mounts an update sets.
func (s *Store) checkUpdateReferences(ctx context.Context, tx pgx.Tx, in sessionprofile.UpdateInput) error {
	k := in.Kernel
	if k == nil {
		return nil
	}
	image, hasImage := k.ImageID.Get()
	var slots []sessionprofile.Slot
	if k.Resources != nil {
		slots = *k.Resources
	}
	var mounts []sessionprofile.Mount
	if k.Mounts != nil {
		mounts = *k.Mounts
	}
	refs := references{slots: slots, mounts: mounts}
	if hasImage {
		refs.image = &image
	}
	return s.checkReferences(ctx, tx, errcode.Update, refs)
}

// lock locks the row of id and reads it. A row that does not exist is NotFound with op.
func (s *Store) lock(ctx context.Context, tx pgx.Tx, id entity.SessionProfileID, op errcode.Operation) (sessionprofile.Profile, error) {
	if _, err := s.q.LockSessionProfile(ctx, tx, id); err != nil {
		return sessionprofile.Profile{}, db.TranslateError(err, sessionprofile.Type(), op)
	}
	return s.rows.Read(ctx, tx, id, op)
}

// Purge deletes a session profile at once and returns it as it was. A user, a project, a
// domain or a resource group that names it is a conflict.
func (s *Store) Purge(ctx context.Context, id entity.SessionProfileID) (sessionprofile.Profile, error) {
	return pipeline.Write(ctx, s.std.Pipeline, purgeWrite{s: s, id: id})
}

// purgeWrite is the write of Purge.
type purgeWrite struct {
	s  *Store
	id entity.SessionProfileID
}

func (purgeWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: sessionprofile.PurgeOperation()}
}

func (w purgeWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (sessionprofile.Profile, error) {
	cur, err := w.s.lock(ctx, tx, w.id, errcode.Purge)
	if err != nil {
		return sessionprofile.Profile{}, err
	}
	deleted, err := row.Purge(ctx, w.s.std.Graph, tx, purgeSpec{q: w.s.q, id: w.id})
	if err != nil {
		return sessionprofile.Profile{}, err
	}
	if !deleted {
		return sessionprofile.Profile{}, errcode.NewEntity(sessionprofile.Type(), errcode.Purge, errcode.NotFound)
	}
	return cur, nil
}

func (w purgeWrite) AuditTargets(sessionprofile.Profile) []entity.RuntimeID {
	return []entity.RuntimeID{w.id.Runtime()}
}
