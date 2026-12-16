package schedulingprofilestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/schedulingprofile"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// profileRows is the scheduling_profiles table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate, standard.Searchable and standard.Filler. The table has no
// state, so it has no soft delete, restore or purge request.
type profileRows struct {
	s *Store
}

func (profileRows) Type() entity.Type { return schedulingprofile.Type() }

func (profileRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               schedulingprofile.GetOperation(),
		Update:            schedulingprofile.UpdateOperation(),
		Purge:             schedulingprofile.PurgeOperation(),
		BulkGet:           schedulingprofile.BulkGetOperation(),
		PartialBulkUpdate: schedulingprofile.PartialBulkUpdateOperation(),
		PartialBulkPurge:  schedulingprofile.PartialBulkPurgeOperation(),
	}
}

func (profileRows) ValidateIDs(op errcode.Operation, ids []entity.SchedulingProfileID) error {
	return validateBulkIDs(op, ids)
}

// Read reads the row of id with the weights of its slots.
func (r profileRows) Read(ctx context.Context, tx pgx.Tx, id entity.SchedulingProfileID, op errcode.Operation) (schedulingprofile.Profile, error) {
	got, err := r.s.q.GetSchedulingProfile(ctx, tx, id)
	if err != nil {
		return schedulingprofile.Profile{}, db.TranslateError(err, schedulingprofile.Type(), op)
	}
	p, err := toProfile(got)
	if err != nil {
		return schedulingprofile.Profile{}, err
	}
	items := []schedulingprofile.Profile{p}
	if err := r.Fill(ctx, tx, items); err != nil {
		return schedulingprofile.Profile{}, err
	}
	return items[0], nil
}

// Lock reads the row of id and holds its lock until the end of the transaction.
func (r profileRows) Lock(ctx context.Context, tx pgx.Tx, id entity.SchedulingProfileID, op errcode.Operation) (schedulingprofile.Profile, error) {
	return r.s.lock(ctx, tx, id, op)
}

func (r profileRows) PurgeRow(id entity.SchedulingProfileID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (profileRows) Updatable(schedulingprofile.Profile) error { return nil }

func (r profileRows) UpdateRow(id entity.SchedulingProfileID, in profileUpdate) row.Updater[schedulingprofile.Profile] {
	return updateSpec{s: r.s, id: id, in: in.in}
}

// profileUpdate is the update input as standard.UpdateInput sees it. The input is checked
// against the registered kinds and the profile it changes, so updateSpec does it with the row
// locked.
type profileUpdate struct {
	in schedulingprofile.UpdateInput
}

func (profileUpdate) Validate() error { return nil }

func (u profileUpdate) IsEmpty() bool { return u.in.IsEmpty() }

// updateItem is one profile of an update as standard.UpdateItem sees it.
type updateItem struct {
	id entity.SchedulingProfileID
	in profileUpdate
}

func (it updateItem) ItemID() entity.SchedulingProfileID { return it.id }

func (it updateItem) ItemInput() profileUpdate { return it.in }

// Fill reads the weights of the slots of the profiles of one page, in one query.
func (r profileRows) Fill(ctx context.Context, tx pgx.Tx, items []schedulingprofile.Profile) error {
	ids := make([]uuid.UUID, len(items))
	at := make(map[entity.SchedulingProfileID]int, len(items))
	for i, p := range items {
		ids[i] = p.ID.UUID()
		at[p.ID] = i
	}
	weights, err := r.s.q.ListSchedulingProfileWeights(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, schedulingprofile.Type(), errcode.Read)
	}
	for i := range items {
		items[i].FairShare.Weights = []schedulingprofile.Weight{}
	}
	for _, w := range weights {
		i := at[w.SchedulingProfileID]
		items[i].FairShare.Weights = append(items[i].FairShare.Weights, schedulingprofile.Weight{SlotName: w.SlotName, Weight: w.Weight})
	}
	return nil
}

func (profileRows) SearchOp() rbac.GlobalOp { return schedulingprofile.SearchOperation() }

func (r profileRows) Searcher() *search.Searcher[schedulingprofile.Profile] { return r.s.searcher }

func (r profileRows) SearchQuery(in schedulingprofile.SearchInput) (search.Query, error) {
	order, err := search.Resolve(r.s.spec, r.s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: profileColumns(), Skip: in.Skip}, nil
}

// validateBulkIDs checks the ids of a bulk request: at least one, none twice.
func validateBulkIDs(op errcode.Operation, ids []entity.SchedulingProfileID) error {
	if len(ids) == 0 {
		return errcode.NewEntity(schedulingprofile.Type(), op, errcode.InvalidInput).WithMsg("ids needs at least one id")
	}
	seen := make(map[entity.SchedulingProfileID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return errcode.NewEntity(schedulingprofile.Type(), op, errcode.InvalidInput).WithMsg("an id is named twice")
		}
		seen[id] = true
	}
	return nil
}
