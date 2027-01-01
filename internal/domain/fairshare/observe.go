package fairshare

import (
	"cmp"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// SliceSeconds is the length of a usage record, which starts and ends on a multiple of it.
const SliceSeconds = 300

const slice = SliceSeconds * time.Second

// MaxPassSlices is the most slices a pass records for one kernel: one day. A kernel that
// has more time to observe goes on in the next pass.
const MaxPassSlices = 24 * 3600 / SliceSeconds

// SliceBoundary is the last slice boundary at or before t.
func SliceBoundary(t time.Time) time.Time { return t.Truncate(slice) }

// Observation is what one run of the observation recorded: the number of kernels and replicas
// it observed and the resource groups they run in.
type Observation struct {
	Kernels        int
	ResourceGroups []entity.ResourceGroupID
}

// ObservedKernel is a kernel, or a replica that runs without a session, whose usage the
// observation records. A kernel has Kernel and Session, a replica has Replica.
type ObservedKernel struct {
	Kernel, Session, Replica, User, Project, Domain, ResourceGroup uuid.UUID
	StartedAt                                                      time.Time
	// LastObservedAt is nil before the first observation.
	LastObservedAt *time.Time
	// TerminatedAt is nil while the kernel runs.
	TerminatedAt *time.Time
	// LookbackDays is the lookback of the profile of the resource group. A kernel that was never
	// observed is recorded from the start of the lookback at the earliest, since the calculation
	// reads no usage before it. Zero means no limit.
	LookbackDays int
	// Allocated is the amount of each slot the kernel held, by slot name.
	Allocated map[string]float64
}

// UsageRecord is the usage of one kernel or replica in one slice, in the amount times seconds.
type UsageRecord struct {
	Kernel, Session, Replica, User, Project, Domain, ResourceGroup uuid.UUID
	PeriodStart, PeriodEnd                                         time.Time
	Usage                                                          map[string]float64
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// Plan returns the records of the kernel from its last observation, or its start, to the end
// of its observation, and that end. A running kernel is observed up to the last slice
// boundary before now; a terminated kernel up to its termination, so its last slice may be
// partial. A pass goes on for MaxPassSlices at most, and the returned end is where it stopped.
// It returns no record when the kernel has no time to observe.
func (k ObservedKernel) Plan(now time.Time) ([]UsageRecord, time.Time) {
	from := k.StartedAt
	if k.LastObservedAt != nil {
		from = *k.LastObservedAt
	} else if k.LookbackDays > 0 {
		first := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -(k.LookbackDays - 1))
		from = later(from, first)
	}
	to := SliceBoundary(now)
	if k.TerminatedAt != nil {
		to = *k.TerminatedAt
	}
	if limit := SliceBoundary(from).Add(MaxPassSlices * slice); limit.Before(to) {
		to = limit
	}
	if !to.After(from) {
		return nil, from
	}
	var out []UsageRecord
	for start := from; start.Before(to); {
		end := SliceBoundary(start).Add(slice)
		if end.After(to) {
			end = to
		}
		seconds := end.Sub(start).Seconds()
		usage := make(map[string]float64, len(k.Allocated))
		for name, amount := range k.Allocated {
			usage[name] = amount * seconds
		}
		out = append(out, UsageRecord{
			Kernel: k.Kernel, Session: k.Session, Replica: k.Replica, User: k.User, Project: k.Project, Domain: k.Domain,
			ResourceGroup: k.ResourceGroup, PeriodStart: start, PeriodEnd: end, Usage: usage,
		})
		start = end
	}
	return out, to
}

// BucketKey names a usage bucket: one resource group and one day. Project is zero in a domain
// bucket and User is zero in a domain and a project bucket.
type BucketKey struct {
	ResourceGroup, Domain, Project, User uuid.UUID
	// Day is the day of the bucket, at 00:00 UTC.
	Day time.Time
}

// BucketDelta is the usage a bucket gains.
type BucketDelta struct {
	BucketKey
	Usage map[string]float64
}

// Buckets are the deltas of the domain, project and user buckets, each ordered by its key.
type Buckets struct {
	Domains, Projects, Users []BucketDelta
}

// AggregateBuckets sums the records into the buckets of their day (UTC). A record lies in one
// slice, and a slice never crosses midnight, so a record belongs to one day.
func AggregateBuckets(records []UsageRecord) Buckets {
	domains, projects, users := map[BucketKey]map[string]float64{}, map[BucketKey]map[string]float64{}, map[BucketKey]map[string]float64{}
	for _, r := range records {
		day := r.PeriodStart.UTC().Truncate(24 * time.Hour)
		add(domains, BucketKey{ResourceGroup: r.ResourceGroup, Domain: r.Domain, Day: day}, r.Usage)
		add(projects, BucketKey{ResourceGroup: r.ResourceGroup, Domain: r.Domain, Project: r.Project, Day: day}, r.Usage)
		add(users, BucketKey{ResourceGroup: r.ResourceGroup, Domain: r.Domain, Project: r.Project, User: r.User, Day: day}, r.Usage)
	}
	return Buckets{Domains: ordered(domains), Projects: ordered(projects), Users: ordered(users)}
}

func add(into map[BucketKey]map[string]float64, key BucketKey, usage map[string]float64) {
	sum, ok := into[key]
	if !ok {
		sum = make(map[string]float64, len(usage))
		into[key] = sum
	}
	for _, name := range SortedNames(usage) {
		sum[name] += usage[name]
	}
}

func ordered(m map[BucketKey]map[string]float64) []BucketDelta {
	out := make([]BucketDelta, 0, len(m))
	for k, u := range m {
		out = append(out, BucketDelta{BucketKey: k, Usage: u})
	}
	slices.SortFunc(out, func(a, b BucketDelta) int {
		return cmp.Or(
			slices.Compare(a.ResourceGroup[:], b.ResourceGroup[:]), a.Day.Compare(b.Day),
			slices.Compare(a.Domain[:], b.Domain[:]), slices.Compare(a.Project[:], b.Project[:]), slices.Compare(a.User[:], b.User[:]),
		)
	})
	return out
}
