package replicausage

import (
	"context"
	"fmt"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/replicausage/internal/sqlgen"
)

// Filter selects the replica groups of Groups. A nil or zero field selects every one.
type Filter struct {
	Owner         *entity.UserID
	Project       *entity.ProjectID
	Domain        *entity.DomainID
	ResourceGroup *entity.ResourceGroupID
	// Only reads this group alone, even when it holds nothing; Except leaves a group out.
	Only, Except uuid.NullUUID
	// Placing is the group of the replica whose session is being placed: it holds one place
	// less, which the session takes.
	Placing uuid.NullUUID
	// Approved, Revision and DeviceMemory replace the stored approval, approved revision and
	// device memory of Only.
	Approved     pgtype.Int4
	Revision     uuid.NullUUID
	DeviceMemory pgtype.Int8
	// Surge and Previous* replace the surge and the replaced revision of that approval.
	Surge            pgtype.Int4
	PreviousRevision uuid.NullUUID
	PreviousReplicas pgtype.Int4
	PreviousMemory   pgtype.Int8
}

// Slot is what is held of one slot type.
type Slot struct {
	ID       uuid.UUID
	Name     string
	Quantity *big.Rat
}

// Group is what one replica group holds.
type Group struct {
	ID            uuid.UUID
	Owner         entity.UserID
	Project       entity.ProjectID
	Domain        entity.DomainID
	ResourceGroup entity.ResourceGroupID
	// Replicas is the number of replicas the group holds.
	Replicas int64
	// Slots are ordered by name.
	Slots []Slot
}

// Total is the sum of what some groups hold.
type Total struct {
	Replicas int64
	Slots    []Slot
}

// Add adds what g holds.
func (t *Total) Add(g Group) {
	t.Replicas += g.Replicas
	for _, s := range g.Slots {
		i := slices.IndexFunc(t.Slots, func(x Slot) bool { return x.ID == s.ID })
		if i < 0 {
			t.Slots = append(t.Slots, Slot{ID: s.ID, Name: s.Name, Quantity: new(big.Rat)})
			i = len(t.Slots) - 1
		}
		t.Slots[i].Quantity.Add(t.Slots[i].Quantity, s.Quantity)
	}
}

// nullable is the argument of an id filter, null for none.
func nullable[T interface{ UUID() uuid.UUID }](id *T) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: (*id).UUID(), Valid: true}
}

// decimals is the scale of the quantity columns.
const decimals = 6

// Text is a quantity as a decimal.
func Text(q *big.Rat) string { return q.FloatString(decimals) }

// Reader reads what the replicas hold. Build it with New.
type Reader struct{ q *sqlgen.Queries }

// New returns a Reader.
func New() *Reader { return &Reader{q: sqlgen.New()} }

// Groups returns what each group of the filter holds, in the transaction or pool db.
func (r *Reader) Groups(ctx context.Context, db sqlgen.DBTX, f Filter) ([]Group, error) {
	rows, err := r.q.Groups(ctx, db, sqlgen.GroupsParams{
		OnlyGroup: f.Only, Approved: f.Approved, Revision: f.Revision, DeviceMemory: f.DeviceMemory, ExceptGroup: f.Except, PlacingGroup: f.Placing,
		Surge: f.Surge, PreviousRevision: f.PreviousRevision, PreviousReplicas: f.PreviousReplicas, PreviousMemory: f.PreviousMemory,
		OwnerID: nullable(f.Owner), ProjectID: nullable(f.Project), DomainID: nullable(f.Domain),
		ResourceGroupID: nullable(f.ResourceGroup),
		Holding:         HoldingStates(),
	})
	if err != nil {
		return nil, fmt.Errorf("read what the replicas hold: %w", err)
	}
	var out []Group
	for _, row := range rows {
		if len(out) == 0 || out[len(out)-1].ID != row.ID {
			out = append(out, Group{
				ID: row.ID, Owner: entity.NewID[entity.UserKind](row.OwnerID), Project: entity.NewID[entity.ProjectKind](row.ProjectID),
				Domain: entity.NewID[entity.DomainKind](row.DomainID), ResourceGroup: entity.NewID[entity.ResourceGroupKind](row.ResourceGroupID),
				Replicas: int64(row.Replicas),
			})
		}
		if row.SlotName == "" {
			continue
		}
		q, ok := new(big.Rat).SetString(row.Quantity)
		if !ok {
			return nil, fmt.Errorf("the quantity %q of %s is not a number", row.Quantity, row.SlotName)
		}
		last := &out[len(out)-1]
		last.Slots = append(last.Slots, Slot{ID: row.SlotID, Name: row.SlotName, Quantity: q})
	}
	return out, nil
}

// HoldingStates are the states of a session that counts against the limits of a policy: those of
// session.HoldingStates, which this package may not import. A test of store/worker/session holds
// the two equal.
func HoldingStates() []string {
	return []string{"reserved", "preparing", "creating", "running", "stopping", "terminating"}
}

// Total returns the sum of what the groups of the filter hold.
func (r *Reader) Total(ctx context.Context, db sqlgen.DBTX, f Filter) (Total, error) {
	var out Total
	groups, err := r.Groups(ctx, db, f)
	if err != nil {
		return out, err
	}
	for _, g := range groups {
		out.Add(g)
	}
	return out, nil
}
