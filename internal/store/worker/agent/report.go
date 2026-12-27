package workeragent

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	"github.com/lablup/backend.ai/internal/store/worker/agent/internal/sqlgen"
)

// nodeKind is the kind of the runtime object an agent reports through.
const nodeKind = "node"

// Report stores a report an agent sent, in one transaction and without a gate: the report comes
// from the agent, not from a user, so it is not an operation of the API server.
//
//   - A name no agent has registers the agent in the resource group the report names, or in
//     the default one, with its runtime object and its permission graph node. A group with an
//     execution environment is a Conflict.
//   - The runtime object takes the status when the observation time is newer than the stored
//     one. An older or equal report is dropped and changes nothing else.
//   - A newer report updates the observed columns, the capacities and the images. It never
//     changes the resource group or `schedulable`.
func (s *Store) Report(ctx context.Context, r agent.Report) (agent.ReportResult, error) {
	if err := r.Validate(); err != nil {
		return agent.ReportResult{}, err
	}
	var res agent.ReportResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		res, err = s.report(ctx, tx, r, registration{byName: true})
		return err
	})
	if err == nil {
		s.fillAfterReport(ctx, r, res)
	}
	return res, err
}

// registration is where a new agent registers: the group, or with byName the one the report names.
// Without either, a new agent is not made.
type registration struct {
	group  *entity.ResourceGroupID
	byName bool
}

// report stores r. A report of an agent that is not made changes nothing.
func (s *Store) report(ctx context.Context, tx pgx.Tx, r agent.Report, reg registration) (agent.ReportResult, error) {
	var res agent.ReportResult
	cur, found, err := db.Optional(s.q.GetAgentByName(ctx, tx, r.Name))
	if err != nil {
		return res, db.TranslateError(err, agent.Type(), errcode.Update)
	}
	var id entity.AgentID
	if found {
		id = cur.ID
	} else if reg.group == nil && !reg.byName {
		return res, nil
	} else {
		if id, res.Registered, err = s.register(ctx, tx, r, reg.group); err != nil {
			return res, err
		}
	}
	rec, err := s.runtime.Record(ctx, tx, runtimeobject.Report{
		Key: runtimeobject.ObjectKey{Kind: nodeKind, ID: r.Name}, State: string(r.Status), At: r.ObservedAt,
	})
	if err != nil {
		return res, err
	}
	if !rec.Found {
		return res, errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).WithMsg("the agent has no runtime object")
	}
	res.Applied, res.StatusChanged = rec.Applied, rec.Changed
	if !rec.Applied {
		return res, nil
	}
	var devices *deviceWrite
	if r.DeviceList != nil {
		w, err := encodeDevices(id, *r.DeviceList)
		if err != nil {
			return res, err
		}
		if err := s.lockDeviceModels(ctx, tx, w); err != nil {
			return res, err
		}
		devices = &w
	}
	if err := s.applyColumns(ctx, tx, id, r); err != nil {
		return res, err
	}
	if r.Capacities != nil {
		if err := s.applyCapacities(ctx, tx, id, r.Capacities); err != nil {
			return res, err
		}
	}
	if devices != nil {
		if err := s.applyDevices(ctx, tx, *devices); err != nil {
			return res, err
		}
	}
	if r.Images != nil {
		if err := s.applyImages(ctx, tx, id, imagesSeen{at: r.ObservedAt, list: *r.Images}); err != nil {
			return res, err
		}
	}
	return res, nil
}

// register inserts a new agent in the group of the report, or in the default group when the
// report names none, and registers its runtime object and its graph node. A report of the same
// name that registered the agent first wins: the insert waits for it and does nothing, and
// the agent is read again (registered is false).
func (s *Store) register(ctx context.Context, tx pgx.Tx, r agent.Report, given *entity.ResourceGroupID) (id entity.AgentID, registered bool, err error) {
	var group entity.ResourceGroupID
	if given != nil {
		group = *given
	} else if group, err = s.selfReportGroup(ctx, tx, r.ResourceGroup); err != nil {
		return entity.AgentID{}, false, err
	}
	plugins, err := encodePlugins(r.ComputePlugins)
	if err != nil {
		return entity.AgentID{}, false, err
	}
	id, inserted, err := db.Optional(s.q.InsertAgent(ctx, tx, sqlgen.InsertAgentParams{
		Name: r.Name, ResourceGroupID: group, FirstContactAt: pgtype.Timestamptz{Time: r.ObservedAt, Valid: true},
		Region: text(r.Region), Addr: text(r.Addr), PublicHost: text(r.PublicHost),
		Architecture: r.Architecture, Version: r.Version, ComputePlugins: plugins,
	}))
	if err != nil {
		return entity.AgentID{}, false, db.TranslateError(err, agent.Type(), errcode.Create)
	}
	if !inserted {
		cur, err := s.q.GetAgentByName(ctx, tx, r.Name)
		if err != nil {
			return entity.AgentID{}, false, db.TranslateError(err, agent.Type(), errcode.Create)
		}
		return cur.ID, false, nil
	}
	if err := s.graph.ProvisionIn(ctx, tx, id.Runtime(), []entity.RuntimeID{group.Runtime()}); err != nil {
		return entity.AgentID{}, false, err
	}
	if _, err := s.runtime.Register(ctx, tx, runtimeobject.ObjectKey{Kind: nodeKind, ID: r.Name}, id.Runtime()); err != nil {
		return entity.AgentID{}, false, err
	}
	return id, true, nil
}

// selfReportGroup is the group an agent that reports itself registers in. The agents of a group
// with an execution environment are its nodes, so such a group is a Conflict.
func (s *Store) selfReportGroup(ctx context.Context, tx pgx.Tx, name string) (entity.ResourceGroupID, error) {
	id, err := s.reportGroup(ctx, tx, name)
	if err != nil {
		return entity.ResourceGroupID{}, err
	}
	// A change of the environment of the group locks it FOR UPDATE, so it waits for this registration.
	cluster, _, err := db.Optional(s.q.LockResourceGroupCluster(ctx, tx, id))
	if err != nil {
		return entity.ResourceGroupID{}, db.TranslateError(err, agent.Type(), errcode.Create)
	}
	if cluster != nil {
		return entity.ResourceGroupID{}, errcode.NewEntity(agent.Type(), errcode.Create, errcode.Conflict).
			WithMsg("the resource group has an execution environment, in which only its nodes register")
	}
	return id, nil
}

// reportGroup is the group named by name, else the default group.
func (s *Store) reportGroup(ctx context.Context, tx pgx.Tx, name string) (entity.ResourceGroupID, error) {
	if name != "" {
		id, found, err := db.Optional(s.q.ResourceGroupIDByName(ctx, tx, name))
		if err != nil {
			return entity.ResourceGroupID{}, db.TranslateError(err, agent.Type(), errcode.Create)
		}
		if found {
			return id, nil
		}
		return entity.ResourceGroupID{}, errcode.NewEntity(entity.ResourceGroupKind{}.Type(), errcode.Create, errcode.NotFound).
			WithMsg(fmt.Sprintf("no resource group is named %q", name))
	}
	id, found, err := db.Optional(s.q.DefaultResourceGroupID(ctx, tx))
	if err != nil {
		return entity.ResourceGroupID{}, db.TranslateError(err, agent.Type(), errcode.Create)
	}
	if !found {
		return entity.ResourceGroupID{}, errcode.NewEntity(entity.ResourceGroupKind{}.Type(), errcode.Create, errcode.NotFound).
			WithMsg("the report names no resource group and none is the default")
	}
	return id, nil
}

func (s *Store) applyColumns(ctx context.Context, tx pgx.Tx, id entity.AgentID, r agent.Report) error {
	plugins, err := encodePlugins(r.ComputePlugins)
	if err != nil {
		return err
	}
	err = s.q.UpdateAgentFromReport(ctx, tx, sqlgen.UpdateAgentFromReportParams{
		ID: id, Region: text(r.Region), Addr: text(r.Addr), PublicHost: text(r.PublicHost),
		Architecture: r.Architecture, Version: r.Version, ComputePlugins: plugins,
	})
	return db.TranslateError(err, agent.Type(), errcode.Update)
}

// applyCapacities upserts the capacity of each slot reported and deletes the rows of the slots
// the report no longer lists, when nothing is reserved or used on them. A slot name no slot
// type has is invalid input.
func (s *Store) applyCapacities(ctx context.Context, tx pgx.Tx, id entity.AgentID, caps []agent.Capacity) error {
	names := make([]string, len(caps))
	slots := make([]capacityRow, len(caps))
	for i, c := range caps {
		names[i] = c.SlotName
		slots[i] = capacityRow{SlotName: c.SlotName, Capacity: c.Capacity}
	}
	unknown, err := s.q.UnknownSlotNames(ctx, tx, names)
	if err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if len(unknown) > 0 {
		return agent.Invalid(errcode.Update, fmt.Sprintf("unknown resource slot %q", unknown[0]))
	}
	raw, err := json.Marshal(slots)
	if err != nil {
		return errcode.NewEntity(agent.Type(), errcode.Update, errcode.Internal).Wrap(err)
	}
	if _, err := s.q.UpsertAgentCapacities(ctx, tx, sqlgen.UpsertAgentCapacitiesParams{AgentID: id.UUID(), Slots: raw}); err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	err = s.q.DeleteVacantAgentResources(ctx, tx, sqlgen.DeleteVacantAgentResourcesParams{AgentID: id, SlotNames: names})
	return db.TranslateError(err, agent.Type(), errcode.Update)
}

// capacityRow is a row of the capacities JSON of UpsertAgentCapacities.
type capacityRow struct {
	SlotName string `json:"slot_name"`
	Capacity string `json:"capacity"`
}

// applyImages applies the image list of a report. The relation of an image keeps the time of
// the newest report that listed it, and a report deletes only the relations older than itself.
// An image no row of images has is left out.
func (s *Store) applyImages(ctx context.Context, tx pgx.Tx, id entity.AgentID, seen imagesSeen) error {
	at, list := seen.at, seen.list
	names := make([]string, len(list.Images))
	archs := make([]string, len(list.Images))
	for i, im := range list.Images {
		names[i], archs[i] = im.Name, im.Architecture
	}
	found, err := s.q.FindImageIDs(ctx, tx, sqlgen.FindImageIDsParams{Names: names, Architectures: archs})
	if err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	want := make(map[agent.ImageRef]bool, len(list.Images))
	for _, im := range list.Images {
		want[im] = true
	}
	ids := make([]uuid.UUID, 0, len(found))
	for _, f := range found {
		if want[agent.ImageRef{Name: f.Name, Architecture: f.Architecture}] {
			ids = append(ids, f.ID.UUID())
		}
	}
	observed := pgtype.Timestamptz{Time: at, Valid: true}
	if list.Mode == agent.ImagesRemoved {
		err = s.q.DeleteAgentImages(ctx, tx, sqlgen.DeleteAgentImagesParams{AgentID: id, ObservedAt: observed, ImageIds: ids})
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	if err := s.q.UpsertAgentImages(ctx, tx, sqlgen.UpsertAgentImagesParams{AgentID: id.UUID(), ObservedAt: observed, ImageIds: ids}); err != nil {
		return db.TranslateError(err, agent.Type(), errcode.Update)
	}
	err = s.q.DeleteOtherAgentImages(ctx, tx, sqlgen.DeleteOtherAgentImagesParams{AgentID: id, ObservedAt: observed, ImageIds: ids})
	return db.TranslateError(err, agent.Type(), errcode.Update)
}

func text(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

// imagesSeen is the image list of a report and the time of the report.
type imagesSeen struct {
	at   time.Time
	list agent.ImageList
}

// encodePlugins is the compute_plugins object of a list of plugins. A value that is not JSON
// is stored as a string.
func encodePlugins(in []agent.ComputePlugin) ([]byte, error) {
	m := make(map[string]json.RawMessage, len(in))
	for _, p := range in {
		v := json.RawMessage(p.Value)
		if !json.Valid(v) {
			quoted, err := json.Marshal(p.Value)
			if err != nil {
				return nil, errcode.NewEntity(agent.Type(), errcode.Update, errcode.InvalidInput).Wrap(err)
			}
			v = quoted
		}
		m[p.Name] = v
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, errcode.NewEntity(agent.Type(), errcode.Update, errcode.InvalidInput).Wrap(err)
	}
	return out, nil
}
