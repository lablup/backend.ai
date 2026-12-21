package resourcepolicystore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/resourcepolicy/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// The values of the limit_type column.
const (
	limitTotal   = "total"
	limitPending = "pending"
)

func toPolicy(r sqlgen.GetResourcePolicyRow) resourcepolicy.ResourcePolicy {
	p := resourcepolicy.ResourcePolicy{
		ID:                             r.ID,
		Name:                           r.Name,
		DefaultForUnspecified:          resourcepolicy.DefaultForUnspecified(r.DefaultForUnspecified),
		IsUserDefault:                  r.IsUserDefault,
		IsProjectDefault:               r.IsProjectDefault,
		MaxConcurrentSessions:          intOf(r.MaxConcurrentSessions),
		MaxConcurrentSftpSessions:      intOf(r.MaxConcurrentSftpSessions),
		MaxContainersPerSession:        intOf(r.MaxContainersPerSession),
		MaxPendingSessionCount:         intOf(r.MaxPendingSessionCount),
		MaxTier:                        intOf(r.MaxTier),
		ContainerUidMin:                intOf(r.ContainerUidMin),
		ContainerUidMax:                intOf(r.ContainerUidMax),
		MaxSessionCountPerModelSession: intOf(r.MaxSessionCountPerModelSession),
		MaxCustomizedImageCount:        intOf(r.MaxCustomizedImageCount),
		MaxConcurrentLogins:            intOf(r.MaxConcurrentLogins),
		MaxNetworkCount:                intOf(r.MaxNetworkCount),
		CreatedAt:                      r.CreatedAt.Time,
		UpdatedAt:                      r.UpdatedAt.Time,
		TotalResourceSlots:             []resourcepolicy.Limit{},
	}
	if r.AllowSudo.Valid {
		v := r.AllowSudo.Bool
		p.AllowSudo = &v
	}
	if r.HasPendingResourceLimit {
		p.MaxPendingSessionResourceSlots = []resourcepolicy.Limit{}
	}
	return p
}

func intOf(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

func intArg(v *int) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*v), Valid: true}
}

func boolArg(v *bool) pgtype.Bool {
	if v == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *v, Valid: true}
}

func textArg(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}

// withSlots reads the slot limits of p and sets them on it.
func (s *Store) withSlots(ctx context.Context, tx pgx.Tx, p resourcepolicy.ResourcePolicy, op errcode.Operation) (resourcepolicy.ResourcePolicy, error) {
	items := []resourcepolicy.ResourcePolicy{p}
	if err := s.fillSlots(ctx, tx, items, op); err != nil {
		return resourcepolicy.ResourcePolicy{}, err
	}
	return items[0], nil
}

// fillSlots reads the slot limits of the policies in one statement and sets them on the items
// in place. The total list of an item is never nil, and the pending list is nil when the policy
// has no limit on the pending sessions.
func (s *Store) fillSlots(ctx context.Context, tx pgx.Tx, items []resourcepolicy.ResourcePolicy, op errcode.Operation) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, p := range items {
		ids[i] = p.ID.UUID()
	}
	rows, err := s.q.ListResourcePolicySlots(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, resourcepolicy.Type(), op)
	}
	at := make(map[entity.ResourcePolicyID]int, len(items))
	for i, p := range items {
		at[p.ID] = i
	}
	for _, r := range rows {
		i, ok := at[r.ResourcePolicyID]
		if !ok {
			continue
		}
		limit := resourcepolicy.Limit{SlotName: r.SlotName}
		if !r.Unlimited {
			q := r.Quantity
			limit.Quantity = &q
		}
		switch r.LimitType {
		case limitTotal:
			items[i].TotalResourceSlots = append(items[i].TotalResourceSlots, limit)
		case limitPending:
			items[i].MaxPendingSessionResourceSlots = append(items[i].MaxPendingSessionResourceSlots, limit)
		}
	}
	return nil
}

// slotList is the limits of one limit type of a policy.
type slotList struct {
	id        entity.ResourcePolicyID
	limitType string
	limits    []resourcepolicy.Limit
}

// writeSlots replaces the slot rows of one limit type of a policy with the limits of list. A
// slot name that is not a resource slot type is invalid input.
func (s *Store) writeSlots(ctx context.Context, tx pgx.Tx, list slotList, op errcode.Operation) error {
	if err := s.q.DeleteResourcePolicySlots(ctx, tx, sqlgen.DeleteResourcePolicySlotsParams{ResourcePolicyID: list.id, LimitType: list.limitType}); err != nil {
		return db.TranslateError(err, resourcepolicy.Type(), op)
	}
	for _, l := range list.limits {
		n, err := s.q.InsertResourcePolicySlot(ctx, tx, sqlgen.InsertResourcePolicySlotParams{
			ResourcePolicyID: list.id.UUID(), LimitType: list.limitType, Quantity: textArg(l.Quantity), SlotName: l.SlotName,
		})
		if err != nil {
			return db.TranslateError(err, resourcepolicy.Type(), op)
		}
		if n == 0 {
			return errcode.NewEntity(resourcepolicy.Type(), op, errcode.InvalidInput).WithMsg("slot " + l.SlotName + " is not a resource slot type")
		}
	}
	return nil
}
