package usagebucket

import (
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Kind is the kind of a usage bucket: the domain, the project or the user it counts.
type Kind int

// The kinds.
const (
	KindDomain Kind = iota
	KindProject
	KindUser
)

// Type is the field type of the kind, the type of its errors and of the global read.
func (k Kind) Type() entity.Type {
	switch k {
	case KindProject:
		return entity.ProjectUsageBucketKind{}.FieldType()
	case KindUser:
		return entity.UserUsageBucketKind{}.FieldType()
	case KindDomain:
		return entity.DomainUsageBucketKind{}.FieldType()
	}
	return entity.DomainUsageBucketKind{}.FieldType()
}

// Bucket is a row of a usage bucket table as the layers exchange it. ProjectID is set for a
// project and a user bucket, and UserID for a user bucket.
type Bucket struct {
	ID              uuid.UUID
	ResourceGroupID entity.ResourceGroupID
	DomainID        entity.DomainID
	ProjectID       *entity.ProjectID
	UserID          *entity.UserID
	// PeriodStart and PeriodEnd are the first and the last day of the bucket, at midnight UTC.
	PeriodStart time.Time
	PeriodEnd   time.Time
	// Slots are the usage and the capacity of each slot, by slot name.
	Slots     []Slot
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Slot is the usage and the capacity of one resource slot, as decimal text of the database.
type Slot struct {
	Name     string
	Usage    string
	Capacity string
}

// Quantity is an amount of one resource slot, as decimal text.
type Quantity struct {
	SlotName string
	Quantity string
}

// derivedScale is the number of fraction digits of a value computed on read.
const derivedScale = 6

// ResourceUsage is the usage of each slot, in the amount times seconds.
func (b Bucket) ResourceUsage() []Quantity {
	out := make([]Quantity, len(b.Slots))
	for i, s := range b.Slots {
		out[i] = Quantity{SlotName: s.Name, Quantity: TrimDecimal(s.Usage)}
	}
	return out
}

// CapacitySnapshot is the capacity of each slot when the bucket was written.
func (b Bucket) CapacitySnapshot() []Quantity {
	out := make([]Quantity, len(b.Slots))
	for i, s := range b.Slots {
		out[i] = Quantity{SlotName: s.Name, Quantity: TrimDecimal(s.Capacity)}
	}
	return out
}

// Days is the number of days of the bucket, the first and the last day included, and at least 1.
func (b Bucket) Days() int {
	d := int(b.PeriodEnd.Sub(b.PeriodStart).Hours()/24) + 1
	return max(d, 1)
}

// AverageDailyUsage is the usage of each slot divided by the days of the bucket.
func (b Bucket) AverageDailyUsage() []Quantity {
	days := new(big.Rat).SetInt64(int64(b.Days()))
	out := make([]Quantity, 0, len(b.Slots))
	for _, s := range b.Slots {
		usage, ok := new(big.Rat).SetString(s.Usage)
		if !ok {
			continue
		}
		out = append(out, Quantity{SlotName: s.Name, Quantity: formatRat(usage.Quo(usage, days))})
	}
	return out
}

// UsageCapacityRatio is the usage of each slot divided by its capacity. A slot whose capacity
// is zero is left out.
func (b Bucket) UsageCapacityRatio() []Quantity {
	out := make([]Quantity, 0, len(b.Slots))
	for _, s := range b.Slots {
		usage, ok := new(big.Rat).SetString(s.Usage)
		capacity, okCap := new(big.Rat).SetString(s.Capacity)
		if !ok || !okCap || capacity.Sign() == 0 {
			continue
		}
		out = append(out, Quantity{SlotName: s.Name, Quantity: formatRat(usage.Quo(usage, capacity))})
	}
	return out
}

// formatRat writes r with at most derivedScale fraction digits and no trailing zero.
func formatRat(r *big.Rat) string { return TrimDecimal(r.FloatString(derivedScale)) }

// TrimDecimal removes the trailing zeros of the fraction of a decimal text, and the point when
// no fraction is left. A text with no point is returned as it is.
func TrimDecimal(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
