package workeragent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// PendingImagePurges returns at most limit image purge requests that are pending, the oldest
// first, with their images in the order of the request. A request is Expired when it has been
// pending for longer than expiry by the clock of the database.
func (s *Store) PendingImagePurges(ctx context.Context, limit int32, expiry time.Duration) ([]agent.PurgeRequest, error) {
	rows, err := s.q.ListPendingImagePurges(ctx, s.pool, sqlgen.ListPendingImagePurgesParams{
		Expiry: pgtype.Interval{Microseconds: expiry.Microseconds(), Valid: true}, BatchSize: limit,
	})
	if err != nil {
		return nil, db.TranslateError(err, agent.Type(), errcode.Read)
	}
	ids := make([]uuid.UUID, len(rows))
	out := make([]agent.PurgeRequest, len(rows))
	index := make(map[uuid.UUID]int, len(rows))
	for i, r := range rows {
		ids[i], index[r.ID] = r.ID, i
		out[i] = agent.PurgeRequest{ID: r.ID, AgentID: r.AgentID, Force: r.Force, NoPrune: r.NoPrune, Expired: r.Expired}
	}
	images, err := s.q.ListImagePurgeImages(ctx, s.pool, ids)
	if err != nil {
		return nil, db.TranslateError(err, agent.Type(), errcode.Read)
	}
	for _, im := range images {
		img := agent.PurgeImage{Name: im.Name}
		if im.ImageID != nil {
			id := im.ImageID.UUID()
			img.ImageID = &id
		}
		i := index[im.PurgeID]
		out[i].Images = append(out[i].Images, img)
	}
	return out, nil
}

// errorRow is one image error of the JSON the update of the images reads.
type errorRow struct {
	Ordinal int    `json:"ordinal"`
	Error   string `json:"error"`
}

// FinishImagePurge ends a pending request with the answer: the status, the error of each image
// (an answer with no images leaves them) and the message. A message and an error longer than
// agent.MaxPurgeErrorLength are cut. A request that is not pending is left as it is.
func (s *Store) FinishImagePurge(ctx context.Context, a agent.PurgeAnswer) error {
	p := sqlgen.FinishImagePurgeParams{ID: a.ID, Status: string(a.Status)}
	if a.Message != "" {
		p.ErrorMessage = pgtype.Text{String: agent.CutError(a.Message), Valid: true}
	}
	var errs []errorRow
	for i, img := range a.Images {
		if img.Error != "" {
			errs = append(errs, errorRow{Ordinal: i, Error: agent.CutError(img.Error)})
		}
	}
	raw, err := json.Marshal(errs)
	if err != nil {
		return errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := s.q.FinishImagePurge(ctx, tx, p)
		if err != nil || n == 0 || len(errs) == 0 {
			return err
		}
		return s.q.SetImagePurgeImageErrors(ctx, tx, sqlgen.SetImagePurgeImageErrorsParams{PurgeID: a.ID, Errors: raw})
	})
	if err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	return nil
}
