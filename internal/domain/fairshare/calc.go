package fairshare

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/query"
)

// SecondsPerDay is the seconds of a day, the time capacity of a slot per day of the lookback.
const SecondsPerDay = 86400

// maxExponent clamps the exponent of the factor, so a very large usage does not overflow.
const maxExponent = 10

// DefaultSlotWeight is the weight a slot has when the scheduling profile names none.
const DefaultSlotWeight = 1.0

// DailyUsage is the usage of the slots of one day, in the amount times seconds.
type DailyUsage struct {
	Date  time.Time
	Slots map[string]float64
}

// Target is a domain, a project or a user the calculation covers.
type Target struct {
	// Weight is nil when the target uses the default weight.
	Weight *float64
	Usage  []DailyUsage
}

// UserProject names a user in a project.
type UserProject struct {
	User    uuid.UUID
	Project uuid.UUID
}

// CalcInput is what the calculation of one resource group reads. It holds every value the
// result depends on, the day of the calculation included, so the same input gives the same
// result.
type CalcInput struct {
	// Today is the day of the calculation, at 00:00 UTC. The lookback ends on it.
	Today        time.Time
	HalfLifeDays int
	LookbackDays int
	// DefaultWeight is the weight of a target with no weight of its own.
	DefaultWeight float64
	// SlotWeights is the weight of each slot in the normalized usage; a slot not named has
	// DefaultSlotWeight.
	SlotWeights map[string]float64
	// Capacity is the capacity of each slot of the resource group.
	Capacity map[string]float64
	Domains  map[uuid.UUID]Target
	Projects map[uuid.UUID]Target
	Users    map[UserProject]Target
	// ProjectDomain is the domain of each project, the domain a user ranks under.
	ProjectDomain map[uuid.UUID]uuid.UUID
}

// Calculated is the result for one target.
type Calculated struct {
	// TotalDecayedUsage is the decayed usage of each slot over the lookback.
	TotalDecayedUsage map[string]float64
	NormalizedUsage   float64
	FairShareFactor   float64
}

// CalcResult is the result of the calculation of one resource group.
type CalcResult struct {
	LookbackStart time.Time
	LookbackEnd   time.Time
	Domains       map[uuid.UUID]Calculated
	Projects      map[uuid.UUID]Calculated
	Users         map[UserProject]Calculated
	// Ranks is the scheduling rank of each user, 1 for the highest priority.
	Ranks map[UserProject]int32
}

// Calculate computes the fair share factor of every target and the scheduling rank of every
// user. The usage of a day is decayed by 2^(-days ago / half life) and summed over the
// lookback; the normalized usage is the mean of the usage over the capacity of each slot,
// weighted by the slot weights; the factor is 2^(-normalized usage / weight).
func Calculate(in CalcInput) CalcResult {
	start := in.Today.AddDate(0, 0, -(in.LookbackDays - 1))
	res := CalcResult{
		LookbackStart: start, LookbackEnd: in.Today,
		Domains:  make(map[uuid.UUID]Calculated, len(in.Domains)),
		Projects: make(map[uuid.UUID]Calculated, len(in.Projects)),
		Users:    make(map[UserProject]Calculated, len(in.Users)),
	}
	for id, t := range in.Domains {
		res.Domains[id] = in.target(t, start)
	}
	for id, t := range in.Projects {
		res.Projects[id] = in.target(t, start)
	}
	for k, t := range in.Users {
		res.Users[k] = in.target(t, start)
	}
	res.Ranks = in.rank(res)
	return res
}

func (in CalcInput) target(t Target, start time.Time) Calculated {
	total := map[string]float64{}
	for _, d := range t.Usage {
		if d.Date.Before(start) || d.Date.After(in.Today) {
			continue
		}
		decay := in.decay(d.Date)
		for _, name := range SortedNames(d.Slots) {
			total[name] += d.Slots[name] * decay
		}
	}
	weight := in.DefaultWeight
	if t.Weight != nil {
		weight = *t.Weight
	}
	normalized := in.normalized(total)
	exponent := math.Max(math.Min(-normalized/weight, maxExponent), -maxExponent)
	factor := math.Max(math.Min(math.Pow(2, exponent), 1), 0)
	return Calculated{TotalDecayedUsage: total, NormalizedUsage: normalized, FairShareFactor: factor}
}

// decay is the share of the usage of a day that is left on today.
func (in CalcInput) decay(day time.Time) float64 {
	daysAgo := int(in.Today.Sub(day).Hours() / 24)
	if daysAgo <= 0 {
		return 1
	}
	return math.Pow(2, -float64(daysAgo)/float64(in.HalfLifeDays))
}

// normalized is the weighted mean of the usage over the capacity of each slot in the lookback.
// A slot with no capacity is left out.
func (in CalcInput) normalized(total map[string]float64) float64 {
	var sum, weights float64
	for _, name := range SortedNames(total) {
		capacity := in.Capacity[name]
		if capacity <= 0 {
			continue
		}
		w, ok := in.SlotWeights[name]
		if !ok {
			w = DefaultSlotWeight
		}
		sum += total[name] / (capacity * float64(in.LookbackDays) * SecondsPerDay) * w
		weights += w
	}
	if weights <= 0 {
		return 0
	}
	return sum / weights
}

type ranking struct {
	key                       UserProject
	domain, project, personal float64
}

// rank orders the users by the factor of their domain, then of their project, then their own,
// highest first, and gives 1 to the first. A tie is broken by the user and the project, so the
// rank does not depend on the map order. A domain or a project without a result counts as 1.
func (in CalcInput) rank(res CalcResult) map[UserProject]int32 {
	rows := make([]ranking, 0, len(res.Users))
	for k, u := range res.Users {
		r := ranking{key: k, domain: 1, project: 1, personal: u.FairShareFactor}
		if d, ok := in.ProjectDomain[k.Project]; ok {
			if c, ok := res.Domains[d]; ok {
				r.domain = c.FairShareFactor
			}
		}
		if c, ok := res.Projects[k.Project]; ok {
			r.project = c.FairShareFactor
		}
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b ranking) int {
		return cmp.Or(
			cmp.Compare(b.domain, a.domain), cmp.Compare(b.project, a.project), cmp.Compare(b.personal, a.personal),
			slices.Compare(a.key.User[:], b.key.User[:]), slices.Compare(a.key.Project[:], b.key.Project[:]),
		)
	})
	ranks := make(map[UserProject]int32, len(rows))
	for i, r := range rows {
		ranks[r.key] = int32(i + 1)
	}
	return ranks
}

// SortedNames returns the keys of m in order.
func SortedNames(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// FormatFixed is a calculated value as the decimal text of the columns: six digits after the
// point.
func FormatFixed(v float64) query.Decimal {
	return query.Decimal(strconv.FormatFloat(v, 'f', 6, 64))
}

// SlotsOf returns the amounts of a usage by slot name, in the text form of the slot columns.
func SlotsOf(total map[string]float64) []Slot {
	out := make([]Slot, 0, len(total))
	for _, name := range SortedNames(total) {
		out = append(out, Slot{Name: name, Quantity: FormatFixed(total[name])})
	}
	return out
}
