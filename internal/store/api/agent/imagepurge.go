package agentstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// PurgeImages records the request to delete images from the disk of an agent and returns the
// agent. The worker sends it to the runtime of the agent, so the request does not wait for it.
// The permission is the UPDATE of the agent entity type as a whole (a superadmin). The agent
// must exist and so must each image; the images in the database stay. Asking again records
// another request.
func (s *Store) PurgeImages(ctx context.Context, in agent.PurgeImagesInput) (agent.Agent, error) {
	if err := in.Validate(); err != nil {
		return agent.Agent{}, err
	}
	return pipeline.Write(ctx, s.std.Pipeline, purgeImagesWrite{s: s, in: in})
}

// purgeImagesWrite is the write of PurgeImages.
type purgeImagesWrite struct {
	s  *Store
	in agent.PurgeImagesInput
}

func (purgeImagesWrite) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: agent.PurgeImagesOperation()}
}

func (w purgeImagesWrite) Write(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (agent.Agent, error) {
	s, in := w.s, w.in
	cur, err := s.rows.Lock(ctx, tx, in.ID, errcode.Update)
	if err != nil {
		return agent.Agent{}, err
	}
	images, err := s.purgeImages(ctx, tx, in.ImageIDs)
	if err != nil {
		return agent.Agent{}, err
	}
	id, err := s.q.InsertAgentImagePurge(ctx, tx, sqlgen.InsertAgentImagePurgeParams{AgentID: in.ID, Force: in.Force, NoPrune: in.NoPrune})
	if err != nil {
		return agent.Agent{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	rows := make([]purgeImageRow, len(images))
	for i, img := range images {
		rows[i] = purgeImageRow{Ordinal: i, ImageID: *img.ImageID, Name: img.Name}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return agent.Agent{}, errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	if err := s.q.InsertAgentImagePurgeImages(ctx, tx, sqlgen.InsertAgentImagePurgeImagesParams{PurgeID: id, Images: raw}); err != nil {
		return agent.Agent{}, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	return cur, nil
}

// purgeImageRow is one image of the JSON the insert of the images reads.
type purgeImageRow struct {
	Ordinal int       `json:"ordinal"`
	ImageID uuid.UUID `json:"image_id"`
	Name    string    `json:"name"`
}

// purgeImages reads the canonical names of the images, in the order of ids. An image that does
// not exist is invalid input.
func (s *Store) purgeImages(ctx context.Context, tx pgx.Tx, ids []entity.ImageID) ([]agent.PurgeImage, error) {
	rows, err := s.q.ImageNames(ctx, tx, imageUUIDs(ids))
	if err != nil {
		return nil, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	names := make(map[entity.ImageID]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	out := make([]agent.PurgeImage, len(ids))
	for i, id := range ids {
		name, ok := names[id]
		if !ok {
			return nil, agent.Invalid(errcode.Update, fmt.Sprintf("the image %s does not exist", id.UUID()))
		}
		imgID := id.UUID()
		out[i] = agent.PurgeImage{ImageID: &imgID, Name: name}
	}
	return out, nil
}

func imageUUIDs(ids []entity.ImageID) []uuid.UUID {
	out := make([]uuid.UUID, len(ids))
	for i, id := range ids {
		out[i] = id.UUID()
	}
	return out
}

func (w purgeImagesWrite) AuditTargets(agent.Agent) []entity.RuntimeID {
	return []entity.RuntimeID{w.in.ID.Runtime()}
}
