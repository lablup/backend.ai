package workerfairshare

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/fairshare"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/fairshare/internal/sqlgen"
)

// Calculate computes the fair share factor of every domain, project and user of the resource
// group that has a weight or usage in the lookback, and the scheduling rank of every user,
// then writes them with upserts and replaces their decayed usage per slot, in one
// transaction. The weight an administrator set is not written. The day of the calculation,
// the end of the lookback, is the UTC day of now and last_calculated_at is now, so with the
// same now and no new usage a second run writes the same values. A resource group that does
// not exist is left alone.
func (s *Store) Calculate(ctx context.Context, id entity.ResourceGroupID, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return s.calculate(ctx, tx, id, now)
	})
}

func (s *Store) calculate(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID, now time.Time) error {
	profile, found, err := db.Optional(s.q.GroupProfile(ctx, tx, id))
	if err != nil {
		return fmt.Errorf("read the scheduling profile of the resource group %s: %w", id, err)
	}
	if !found {
		return nil
	}
	if profile.FairShareHalfLifeDays <= 0 || profile.FairShareLookbackDays <= 0 || profile.DefaultWeight <= 0 {
		return fmt.Errorf("the scheduling profile of the resource group %s needs a half life, a lookback and a default weight above 0", id)
	}
	capacity, err := s.setCapacities(ctx, tx, id, nil)
	if err != nil {
		return err
	}
	in := fairshare.CalcInput{
		Today:         now.UTC().Truncate(24 * time.Hour),
		HalfLifeDays:  int(profile.FairShareHalfLifeDays),
		LookbackDays:  int(profile.FairShareLookbackDays),
		DefaultWeight: profile.DefaultWeight,
		Capacity:      capacity,
		SlotWeights:   map[string]float64{},
	}
	slotWeights, err := s.q.ProfileSlotWeights(ctx, tx, profile.ProfileID)
	if err != nil {
		return fmt.Errorf("read the slot weights of the scheduling profile: %w", err)
	}
	for _, w := range slotWeights {
		in.SlotWeights[w.SlotName] = w.Weight
	}
	if err := s.readTargets(ctx, tx, id, &in); err != nil {
		return err
	}
	return (&result{s: s, tx: tx, id: id, now: now, res: fairshare.Calculate(in)}).write(ctx)
}

// usage is the usage of each target by day and slot.
type usage[K comparable] map[K]map[time.Time]map[string]float64

func (u usage[K]) add(k K, day time.Time, slot string, v float64) {
	days, ok := u[k]
	if !ok {
		days = map[time.Time]map[string]float64{}
		u[k] = days
	}
	slots, ok := days[day]
	if !ok {
		slots = map[string]float64{}
		days[day] = slots
	}
	slots[slot] += v
}

// targets returns a Target for every key of weights and of the usage, its days in order.
func targets[K comparable](weights map[K]*float64, u usage[K]) map[K]fairshare.Target {
	out := make(map[K]fairshare.Target, len(weights))
	for k, w := range weights {
		out[k] = fairshare.Target{Weight: w}
	}
	for k, days := range u {
		t := out[k]
		for day, slots := range days {
			t.Usage = append(t.Usage, fairshare.DailyUsage{Date: day, Slots: slots})
		}
		slices.SortFunc(t.Usage, func(a, b fairshare.DailyUsage) int { return a.Date.Compare(b.Date) })
		out[k] = t
	}
	return out
}

func weight(usesDefault bool, v float64) *float64 {
	if usesDefault {
		return nil
	}
	return &v
}

// readTargets fills the targets of in: the rows that exist for the resource group and the
// targets that have usage in the lookback and still exist.
func (s *Store) readTargets(ctx context.Context, tx pgx.Tx, id entity.ResourceGroupID, in *fairshare.CalcInput) error {
	first := in.Today.AddDate(0, 0, -(in.LookbackDays - 1))
	in.ProjectDomain = map[uuid.UUID]uuid.UUID{}

	domainWeights := map[uuid.UUID]*float64{}
	ws, err := s.q.DomainWeights(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("read the domain fair shares: %w", err)
	}
	for _, w := range ws {
		domainWeights[w.DomainID.UUID()] = weight(w.UsesDefault, w.Weight)
	}
	projectWeights := map[uuid.UUID]*float64{}
	pws, err := s.q.ProjectWeights(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("read the project fair shares: %w", err)
	}
	for _, w := range pws {
		projectWeights[w.ProjectID.UUID()] = weight(w.UsesDefault, w.Weight)
		in.ProjectDomain[w.ProjectID.UUID()] = w.DomainID.UUID()
	}
	userWeights := map[fairshare.UserProject]*float64{}
	uws, err := s.q.UserWeights(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("read the user fair shares: %w", err)
	}
	for _, w := range uws {
		userWeights[fairshare.UserProject{User: w.UserID.UUID(), Project: w.ProjectID.UUID()}] = weight(w.UsesDefault, w.Weight)
		in.ProjectDomain[w.ProjectID.UUID()] = w.DomainID.UUID()
	}

	domains, projects, users := usage[uuid.UUID]{}, usage[uuid.UUID]{}, usage[fairshare.UserProject]{}
	du, err := s.q.DomainUsage(ctx, tx, sqlgen.DomainUsageParams{ResourceGroupID: id, FirstDay: date(first), LastDay: date(in.Today)})
	if err != nil {
		return fmt.Errorf("read the domain usage: %w", err)
	}
	for _, r := range du {
		domains.add(r.DomainID.UUID(), r.PeriodStart.Time.UTC(), r.SlotName, r.Usage)
	}
	pu, err := s.q.ProjectUsage(ctx, tx, sqlgen.ProjectUsageParams{ResourceGroupID: id, FirstDay: date(first), LastDay: date(in.Today)})
	if err != nil {
		return fmt.Errorf("read the project usage: %w", err)
	}
	for _, r := range pu {
		projects.add(r.ProjectID.UUID(), r.PeriodStart.Time.UTC(), r.SlotName, r.Usage)
		in.ProjectDomain[r.ProjectID.UUID()] = r.DomainID.UUID()
	}
	uu, err := s.q.UserUsage(ctx, tx, sqlgen.UserUsageParams{ResourceGroupID: id, FirstDay: date(first), LastDay: date(in.Today)})
	if err != nil {
		return fmt.Errorf("read the user usage: %w", err)
	}
	for _, r := range uu {
		users.add(fairshare.UserProject{User: r.UserID.UUID(), Project: r.ProjectID.UUID()}, r.PeriodStart.Time.UTC(), r.SlotName, r.Usage)
		in.ProjectDomain[r.ProjectID.UUID()] = r.DomainID.UUID()
	}
	in.Domains, in.Projects, in.Users = targets(domainWeights, domains), targets(projectWeights, projects), targets(userWeights, users)
	return nil
}

// sortedUsers returns the keys of m by user, then project.
func sortedUsers(m map[fairshare.UserProject]fairshare.Calculated) []fairshare.UserProject {
	keys := make([]fairshare.UserProject, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b fairshare.UserProject) int {
		return cmp.Or(slices.Compare(a.User[:], b.User[:]), slices.Compare(a.Project[:], b.Project[:]))
	})
	return keys
}

func sortedIDs(m map[uuid.UUID]fairshare.Calculated) []uuid.UUID {
	keys := make([]uuid.UUID, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return keys
}

// result is the calculation of one resource group to write.
type result struct {
	s   *Store
	tx  pgx.Tx
	id  entity.ResourceGroupID
	now time.Time
	res fairshare.CalcResult
}

// write upserts the factors and the ranks and replaces the slot rows.
func (r *result) write(ctx context.Context) error {
	if err := r.writeDomains(ctx); err != nil {
		return err
	}
	if err := r.writeProjects(ctx); err != nil {
		return err
	}
	return r.writeUsers(ctx)
}

func (r *result) writeDomains(ctx context.Context) error {
	s, tx, id, now, res := r.s, r.tx, r.id, r.now, r.res
	if len(res.Domains) == 0 {
		return nil
	}
	up := sqlgen.UpsertDomainSharesParams{
		ResourceGroupID: id.UUID(), LookbackStart: date(res.LookbackStart), LookbackEnd: date(res.LookbackEnd), CalculatedAt: timestamp(now),
	}
	var slots sqlgen.InsertDomainShareSlotsParams
	slots.ResourceGroupID = id
	for _, k := range sortedIDs(res.Domains) {
		c := res.Domains[k]
		up.DomainIds, up.Factors, up.Normalized = append(up.DomainIds, k), append(up.Factors, c.FairShareFactor), append(up.Normalized, c.NormalizedUsage)
		for _, name := range fairshare.SortedNames(c.TotalDecayedUsage) {
			slots.DomainIds, slots.SlotNames, slots.Usages = append(slots.DomainIds, k), append(slots.SlotNames, name), append(slots.Usages, c.TotalDecayedUsage[name])
		}
	}
	if err := s.q.UpsertDomainShares(ctx, tx, up); err != nil {
		return fmt.Errorf("write the domain fair shares: %w", err)
	}
	if err := s.q.DeleteDomainShareSlots(ctx, tx, id); err != nil {
		return fmt.Errorf("delete the decayed usage of the domain fair shares: %w", err)
	}
	if err := s.q.InsertDomainShareSlots(ctx, tx, slots); err != nil {
		return fmt.Errorf("write the decayed usage of the domain fair shares: %w", err)
	}
	return nil
}

func (r *result) writeProjects(ctx context.Context) error {
	s, tx, id, now, res := r.s, r.tx, r.id, r.now, r.res
	if len(res.Projects) == 0 {
		return nil
	}
	up := sqlgen.UpsertProjectSharesParams{
		ResourceGroupID: id.UUID(), LookbackStart: date(res.LookbackStart), LookbackEnd: date(res.LookbackEnd), CalculatedAt: timestamp(now),
	}
	var slots sqlgen.InsertProjectShareSlotsParams
	slots.ResourceGroupID = id
	for _, k := range sortedIDs(res.Projects) {
		c := res.Projects[k]
		up.ProjectIds, up.Factors, up.Normalized = append(up.ProjectIds, k), append(up.Factors, c.FairShareFactor), append(up.Normalized, c.NormalizedUsage)
		for _, name := range fairshare.SortedNames(c.TotalDecayedUsage) {
			slots.ProjectIds, slots.SlotNames, slots.Usages = append(slots.ProjectIds, k), append(slots.SlotNames, name), append(slots.Usages, c.TotalDecayedUsage[name])
		}
	}
	if err := s.q.UpsertProjectShares(ctx, tx, up); err != nil {
		return fmt.Errorf("write the project fair shares: %w", err)
	}
	if err := s.q.DeleteProjectShareSlots(ctx, tx, id); err != nil {
		return fmt.Errorf("delete the decayed usage of the project fair shares: %w", err)
	}
	if err := s.q.InsertProjectShareSlots(ctx, tx, slots); err != nil {
		return fmt.Errorf("write the decayed usage of the project fair shares: %w", err)
	}
	return nil
}

func (r *result) writeUsers(ctx context.Context) error {
	s, tx, id, now, res := r.s, r.tx, r.id, r.now, r.res
	if len(res.Users) == 0 {
		return nil
	}
	up := sqlgen.UpsertUserSharesParams{
		ResourceGroupID: id.UUID(), LookbackStart: date(res.LookbackStart), LookbackEnd: date(res.LookbackEnd), CalculatedAt: timestamp(now),
	}
	var slots sqlgen.InsertUserShareSlotsParams
	slots.ResourceGroupID = id
	for _, k := range sortedUsers(res.Users) {
		c := res.Users[k]
		up.UserIds, up.ProjectIds = append(up.UserIds, k.User), append(up.ProjectIds, k.Project)
		up.Factors, up.Normalized, up.Ranks = append(up.Factors, c.FairShareFactor), append(up.Normalized, c.NormalizedUsage), append(up.Ranks, res.Ranks[k])
		for _, name := range fairshare.SortedNames(c.TotalDecayedUsage) {
			slots.UserIds, slots.ProjectIds = append(slots.UserIds, k.User), append(slots.ProjectIds, k.Project)
			slots.SlotNames, slots.Usages = append(slots.SlotNames, name), append(slots.Usages, c.TotalDecayedUsage[name])
		}
	}
	if err := s.q.UpsertUserShares(ctx, tx, up); err != nil {
		return fmt.Errorf("write the user fair shares: %w", err)
	}
	if err := s.q.DeleteUserShareSlots(ctx, tx, id); err != nil {
		return fmt.Errorf("delete the decayed usage of the user fair shares: %w", err)
	}
	if err := s.q.InsertUserShareSlots(ctx, tx, slots); err != nil {
		return fmt.Errorf("write the decayed usage of the user fair shares: %w", err)
	}
	return nil
}
