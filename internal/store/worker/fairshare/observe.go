package workerfairshare

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/fairshare/internal/sqlgen"
)

// Observe records the usage of at most limit running kernels and limit ended kernels since
// their last observation, up to the last slice boundary before now for a running kernel and up
// to its end for an ended one. It writes the usage records, adds their usage to the buckets of
// their day and moves the last observation of each kernel in one transaction, so a kernel is
// never counted twice: a run with the same input and no new time to observe records nothing.
func (s *Store) Observe(ctx context.Context, now time.Time, limit int) (fairshare.Observation, error) {
	var out fairshare.Observation
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		out, err = s.observe(ctx, tx, now, limit)
		return err
	})
	if err != nil {
		return fairshare.Observation{}, err
	}
	return out, nil
}

func (s *Store) observe(ctx context.Context, tx pgx.Tx, now time.Time, limit int) (fairshare.Observation, error) {
	kernels, err := s.candidates(ctx, tx, now, limit)
	if err != nil {
		return fairshare.Observation{}, err
	}
	if len(kernels) == 0 {
		return fairshare.Observation{}, nil
	}
	ids := make([]uuid.UUID, 0, len(kernels))
	for _, k := range kernels {
		ids = append(ids, k.Kernel)
	}
	allocations, err := s.q.KernelAllocations(ctx, tx, ids)
	if err != nil {
		return fairshare.Observation{}, fmt.Errorf("read the allocations of the kernels: %w", err)
	}
	held := make(map[uuid.UUID]map[string]float64, len(kernels))
	for _, a := range allocations {
		if held[a.KernelID] == nil {
			held[a.KernelID] = map[string]float64{}
		}
		held[a.KernelID][a.SlotName] += a.Amount
	}

	var (
		records  []fairshare.UsageRecord
		observed []uuid.UUID
		until    []time.Time
		groups   = map[entity.ResourceGroupID]struct{}{}
	)
	for _, k := range kernels {
		k.Allocated = held[k.Kernel]
		planned, end := k.Plan(now)
		if len(planned) == 0 {
			continue
		}
		records = append(records, planned...)
		observed, until = append(observed, k.Kernel), append(until, end)
		groups[entity.NewID[entity.ResourceGroupKind](k.ResourceGroup)] = struct{}{}
	}
	if len(records) == 0 {
		return fairshare.Observation{}, nil
	}
	if err := s.writeRecords(ctx, tx, records); err != nil {
		return fairshare.Observation{}, err
	}
	written, err := s.addUsage(ctx, tx, fairshare.AggregateBuckets(records))
	if err != nil {
		return fairshare.Observation{}, err
	}
	if err := s.q.MarkObserved(ctx, tx, sqlgen.MarkObservedParams{Ids: observed, ObservedAts: timestamps(until)}); err != nil {
		return fairshare.Observation{}, fmt.Errorf("move the last observation of the kernels: %w", err)
	}
	out := fairshare.Observation{Kernels: len(observed), ResourceGroups: make([]entity.ResourceGroupID, 0, len(groups))}
	for id := range groups {
		out.ResourceGroups = append(out.ResourceGroups, id)
	}
	slices.SortFunc(out.ResourceGroups, func(a, b entity.ResourceGroupID) int {
		x, y := a.UUID(), b.UUID()
		return slices.Compare(x[:], y[:])
	})
	for _, id := range out.ResourceGroups {
		if _, err := s.setCapacities(ctx, tx, id, &written); err != nil {
			return fairshare.Observation{}, err
		}
	}
	return out, nil
}

// candidates locks the kernels to observe: the running ones and the ones that ended after
// their last observation, each at most limit.
func (s *Store) candidates(ctx context.Context, tx pgx.Tx, now time.Time, limit int) ([]fairshare.ObservedKernel, error) {
	running, err := s.q.ObserveRunning(ctx, tx, sqlgen.ObserveRunningParams{Boundary: timestamp(fairshare.SliceBoundary(now)), Lim: lim(limit)})
	if err != nil {
		return nil, fmt.Errorf("find the running kernels to observe: %w", err)
	}
	days, err := s.q.MaxLookbackDays(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("read the longest lookback: %w", err)
	}
	since := now.AddDate(0, 0, -int(days))
	ended, err := s.q.ObserveTerminated(ctx, tx, sqlgen.ObserveTerminatedParams{Now: timestamp(now), Since: timestamp(since), Lim: lim(limit)})
	if err != nil {
		return nil, fmt.Errorf("find the ended kernels to observe: %w", err)
	}
	out := make([]fairshare.ObservedKernel, 0, len(running)+len(ended))
	for _, r := range running {
		out = appendKernel(out, r)
	}
	for _, r := range ended {
		out = appendKernel(out, sqlgen.ObserveRunningRow(r))
	}
	return out, nil
}

// appendKernel adds the kernel of r; a kernel with no user has no one to charge and is left out.
func appendKernel(out []fairshare.ObservedKernel, r sqlgen.ObserveRunningRow) []fairshare.ObservedKernel {
	if r.UserID == nil || !r.StartedAt.Valid {
		return out
	}
	k := fairshare.ObservedKernel{
		Kernel: r.KernelID, Session: r.SessionID.UUID(), User: r.UserID.UUID(), Project: r.ProjectID.UUID(),
		Domain: r.DomainID.UUID(), ResourceGroup: r.ResourceGroupID.UUID(), StartedAt: r.StartedAt.Time,
		LookbackDays: int(r.LookbackDays),
	}
	if r.LastObservedAt.Valid {
		k.LastObservedAt = &r.LastObservedAt.Time
	}
	if r.TerminatedAt.Valid {
		k.TerminatedAt = &r.TerminatedAt.Time
	}
	return append(out, k)
}

// writeRecords inserts the usage records and their slot rows.
func (s *Store) writeRecords(ctx context.Context, tx pgx.Tx, records []fairshare.UsageRecord) error {
	p := sqlgen.InsertUsageRecordsParams{}
	var starts, ends []time.Time
	var slots sqlgen.InsertUsageRecordSlotsParams
	for _, r := range records {
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("make the id of a usage record: %w", err)
		}
		p.Ids, p.KernelIds, p.SessionIds = append(p.Ids, id), append(p.KernelIds, r.Kernel), append(p.SessionIds, r.Session)
		p.UserIds, p.ProjectIds, p.DomainIds = append(p.UserIds, r.User), append(p.ProjectIds, r.Project), append(p.DomainIds, r.Domain)
		p.ResourceGroupIds = append(p.ResourceGroupIds, r.ResourceGroup)
		starts, ends = append(starts, r.PeriodStart), append(ends, r.PeriodEnd)
		for _, name := range fairshare.SortedNames(r.Usage) {
			slots.RecordIds, slots.SlotNames, slots.Usages = append(slots.RecordIds, id), append(slots.SlotNames, name), append(slots.Usages, r.Usage[name])
		}
	}
	p.PeriodStarts, p.PeriodEnds = timestamps(starts), timestamps(ends)
	if err := s.q.InsertUsageRecords(ctx, tx, p); err != nil {
		return fmt.Errorf("insert the usage records: %w", err)
	}
	if err := s.q.InsertUsageRecordSlots(ctx, tx, slots); err != nil {
		return fmt.Errorf("insert the usage record slots: %w", err)
	}
	return nil
}

// addUsage adds the deltas to the buckets, which it creates, and returns the buckets it wrote.
func (s *Store) addUsage(ctx context.Context, tx pgx.Tx, b fairshare.Buckets) (touched, error) {
	var out touched
	var err error
	if len(b.Domains) > 0 {
		var p sqlgen.AddDomainUsageParams
		var days []time.Time
		for _, d := range b.Domains {
			for _, name := range fairshare.SortedNames(d.Usage) {
				p.ResourceGroupIds, p.DomainIds = append(p.ResourceGroupIds, d.ResourceGroup), append(p.DomainIds, d.Domain)
				days, p.SlotNames, p.Usages = append(days, d.Day), append(p.SlotNames, name), append(p.Usages, d.Usage[name])
			}
		}
		p.Days = timestamps(days)
		if out.domains, err = s.q.AddDomainUsage(ctx, tx, p); err != nil {
			return touched{}, fmt.Errorf("add the usage to the domain buckets: %w", err)
		}
	}
	if len(b.Projects) > 0 {
		var p sqlgen.AddProjectUsageParams
		var days []time.Time
		for _, d := range b.Projects {
			for _, name := range fairshare.SortedNames(d.Usage) {
				p.ResourceGroupIds, p.DomainIds = append(p.ResourceGroupIds, d.ResourceGroup), append(p.DomainIds, d.Domain)
				p.ProjectIds = append(p.ProjectIds, d.Project)
				days, p.SlotNames, p.Usages = append(days, d.Day), append(p.SlotNames, name), append(p.Usages, d.Usage[name])
			}
		}
		p.Days = timestamps(days)
		if out.projects, err = s.q.AddProjectUsage(ctx, tx, p); err != nil {
			return touched{}, fmt.Errorf("add the usage to the project buckets: %w", err)
		}
	}
	if len(b.Users) > 0 {
		var p sqlgen.AddUserUsageParams
		var days []time.Time
		for _, d := range b.Users {
			for _, name := range fairshare.SortedNames(d.Usage) {
				p.ResourceGroupIds, p.DomainIds = append(p.ResourceGroupIds, d.ResourceGroup), append(p.DomainIds, d.Domain)
				p.ProjectIds, p.UserIds = append(p.ProjectIds, d.Project), append(p.UserIds, d.User)
				days, p.SlotNames, p.Usages = append(days, d.Day), append(p.SlotNames, name), append(p.Usages, d.Usage[name])
			}
		}
		p.Days = timestamps(days)
		if out.users, err = s.q.AddUserUsage(ctx, tx, p); err != nil {
			return touched{}, fmt.Errorf("add the usage to the user buckets: %w", err)
		}
	}
	return out, nil
}
