package sessionprofilestore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// profileRows is the session_profiles table as the standard operations see it: standard.Rows,
// standard.Edit, standard.Immediate, standard.Searchable and standard.Filler. The table has no
// state, so it has no soft delete, restore or purge request.
type profileRows struct {
	s *Store
}

func (profileRows) Type() entity.Type { return sessionprofile.Type() }

func (profileRows) Ops() standard.Ops {
	return standard.Ops{
		Get:               sessionprofile.GetOperation(),
		Update:            sessionprofile.UpdateOperation(),
		Purge:             sessionprofile.PurgeOperation(),
		BulkGet:           sessionprofile.BulkGetOperation(),
		PartialBulkUpdate: sessionprofile.PartialBulkUpdateOperation(),
		PartialBulkPurge:  sessionprofile.PartialBulkPurgeOperation(),
	}
}

func (profileRows) ValidateIDs(op errcode.Operation, ids []entity.SessionProfileID) error {
	return validateBulkIDs(op, ids)
}

// Read reads the row of id with the resources and the mounts of its kernel.
func (r profileRows) Read(ctx context.Context, tx pgx.Tx, id entity.SessionProfileID, op errcode.Operation) (sessionprofile.Profile, error) {
	got, err := r.s.q.GetSessionProfile(ctx, tx, id)
	if err != nil {
		return sessionprofile.Profile{}, db.TranslateError(err, sessionprofile.Type(), op)
	}
	p, err := toProfile(got)
	if err != nil {
		return sessionprofile.Profile{}, err
	}
	items := []sessionprofile.Profile{p}
	if err := r.Fill(ctx, tx, items); err != nil {
		return sessionprofile.Profile{}, err
	}
	return items[0], nil
}

// Lock reads the row of id and holds its lock until the end of the transaction.
func (r profileRows) Lock(ctx context.Context, tx pgx.Tx, id entity.SessionProfileID, op errcode.Operation) (sessionprofile.Profile, error) {
	return r.s.lock(ctx, tx, id, op)
}

func (r profileRows) PurgeRow(id entity.SessionProfileID) row.Purger {
	return purgeSpec{q: r.s.q, id: id}
}

func (profileRows) Updatable(sessionprofile.Profile) error { return nil }

func (r profileRows) UpdateRow(id entity.SessionProfileID, in sessionprofile.UpdateInput) row.Updater[sessionprofile.Profile] {
	return updateSpec{s: r.s, id: id, in: in}
}

// Fill reads the kernel resources and the mounts of the profiles of one page, in two queries.
func (r profileRows) Fill(ctx context.Context, tx pgx.Tx, items []sessionprofile.Profile) error {
	ids := make([]uuid.UUID, len(items))
	at := make(map[entity.SessionProfileID]int, len(items))
	for i := range items {
		ids[i] = items[i].ID.UUID()
		at[items[i].ID] = i
		items[i].Kernel.Resources = []sessionprofile.Slot{}
		items[i].Kernel.Mounts = []sessionprofile.Mount{}
		if items[i].Kernel.Environ == nil {
			items[i].Kernel.Environ = []byte(emptyObject)
		}
	}
	slots, err := r.s.q.ListSessionProfileSlots(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, sessionprofile.Type(), errcode.Read)
	}
	for _, v := range slots {
		k := &items[at[v.SessionProfileID]].Kernel
		k.Resources = append(k.Resources, sessionprofile.Slot{SlotName: v.SlotName, Quantity: v.Quantity})
	}
	mounts, err := r.s.q.ListSessionProfileMounts(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, sessionprofile.Type(), errcode.Read)
	}
	for _, v := range mounts {
		m := sessionprofile.Mount{VFolderID: v.VfolderID.UUID()}
		if v.MountDestination.Valid {
			m.MountDestination = &v.MountDestination.String
		}
		if v.Subpath.Valid {
			m.Subpath = &v.Subpath.String
		}
		if v.MountPermission.Valid {
			p := sessionprofile.MountPermission(v.MountPermission.String)
			m.MountPermission = &p
		}
		k := &items[at[v.SessionProfileID]].Kernel
		k.Mounts = append(k.Mounts, m)
	}
	return nil
}

func (profileRows) SearchOp() rbac.GlobalOp { return sessionprofile.SearchOperation() }

func (r profileRows) Searcher() *search.Searcher[sessionprofile.Profile] { return r.s.searcher }

func (r profileRows) SearchQuery(in sessionprofile.SearchInput) (search.Query, error) {
	return r.s.searchQuery(in)
}

func (s *Store) searchQuery(in sessionprofile.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: profileColumns(), Skip: in.Skip}, nil
}

// validateBulkIDs checks the ids of a bulk request: at least one, none twice.
func validateBulkIDs(op errcode.Operation, ids []entity.SessionProfileID) error {
	if len(ids) == 0 {
		return errcode.NewEntity(sessionprofile.Type(), op, errcode.InvalidInput).WithMsg("ids needs at least one id")
	}
	seen := make(map[entity.SessionProfileID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return errcode.NewEntity(sessionprofile.Type(), op, errcode.InvalidInput).WithMsg("an id is named twice")
		}
		seen[id] = true
	}
	return nil
}
