package imagestore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/image/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// AddAlias adds an alias to an image. The permission is the UPDATE of the image entity type as
// a whole (a superadmin). An alias another image has is a conflict, and so is an image whose
// purge is requested or under way.
func (s *Store) AddAlias(ctx context.Context, in image.AddAliasInput) (image.Alias, error) {
	return pipeline.Write(ctx, s.std.Pipeline, addAliasWrite{s: s, in: in})
}

// addAliasWrite is the write of AddAlias. The audit entry names the image.
type addAliasWrite struct {
	s  *Store
	in image.AddAliasInput
}

func (addAliasWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: image.AddAliasOperation()}
}

func (w addAliasWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (image.Alias, error) {
	if err := w.in.Validate(); err != nil {
		return image.Alias{}, err
	}
	cur, err := w.s.q.LockImage(ctx, tx, w.in.ImageID)
	if err != nil {
		return image.Alias{}, db.TranslateError(err, image.EntityType(), errcode.Create)
	}
	if cur.DesiredState.String != "" || lifecycle.State(cur.State) == lifecycle.StatePurging {
		return image.Alias{}, image.Conflicts().Update()
	}
	rows, err := w.s.q.InsertImageAlias(ctx, tx, sqlgen.InsertImageAliasParams{ImageID: w.in.ImageID, Alias: w.in.Alias})
	if err != nil {
		return image.Alias{}, db.TranslateError(err, image.EntityType(), errcode.Create)
	}
	if len(rows) == 0 {
		return image.Alias{}, image.AliasConflict()
	}
	r := rows[0]
	return image.Alias{ID: entity.NewFieldID[entity.ImageAliasKind](r.ID), ImageID: r.ImageID, Alias: r.Alias}, nil
}

func (addAliasWrite) AuditTargets(a image.Alias) []entity.RuntimeID {
	return []entity.RuntimeID{a.ImageID.Runtime()}
}

// RemoveAlias removes an alias from its image and returns it. The permission is that of
// AddAlias. An alias that does not exist is NotFound.
func (s *Store) RemoveAlias(ctx context.Context, id entity.ImageAliasID) (image.Alias, error) {
	return pipeline.Write(ctx, s.std.Pipeline, removeAliasWrite{s: s, id: id})
}

// removeAliasWrite is the write of RemoveAlias. The audit entry names the image.
type removeAliasWrite struct {
	s  *Store
	id entity.ImageAliasID
}

func (removeAliasWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: image.RemoveAliasOperation()}
}

func (w removeAliasWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (image.Alias, error) {
	r, err := w.s.q.GetImageAlias(ctx, tx, w.id.UUID())
	if err != nil {
		return image.Alias{}, db.TranslateError(err, image.EntityType(), errcode.Purge)
	}
	cur, err := w.s.q.LockImage(ctx, tx, r.ImageID)
	if err != nil {
		return image.Alias{}, db.TranslateError(err, image.EntityType(), errcode.Purge)
	}
	if cur.DesiredState.String != "" || lifecycle.State(cur.State) == lifecycle.StatePurging {
		return image.Alias{}, image.Conflicts().Update()
	}
	n, err := w.s.q.DeleteImageAlias(ctx, tx, w.id.UUID())
	if err != nil {
		return image.Alias{}, db.TranslateError(err, image.EntityType(), errcode.Purge)
	}
	if n == 0 {
		return image.Alias{}, errcode.NewEntity(image.EntityType(), errcode.Purge, errcode.NotFound)
	}
	return image.Alias{ID: w.id, ImageID: r.ImageID, Alias: r.Alias}, nil
}

func (removeAliasWrite) AuditTargets(a image.Alias) []entity.RuntimeID {
	return []entity.RuntimeID{a.ImageID.Runtime()}
}
