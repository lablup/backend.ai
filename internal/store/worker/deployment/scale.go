package workerdeployment

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// ScaleCandidates returns at most limit replica groups in from that have a replica to create or
// to end now. A group that waits for the new replicas of a replacement is left out, and the scan
// goes on past it, so that it does not take the place of a later group.
func (s *Store) ScaleCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[deployment.ReplicaGroupKind]) ([]deployment.ReplicaGroupID, error) {
	var out []uuid.UUID
	if _, loaded := s.environments(); !loaded {
		return nil, nil
	}
	sc := candidates(nil, groupUUIDs(in.Skip), in.Backoff, in.Limit)
	for {
		page, err := s.scalePage(ctx, from, sc)
		if err != nil {
			return nil, fmt.Errorf("find the replica groups to scale: %w", err)
		}
		out = append(out, page.work...)
		if len(out) >= in.Limit || page.read < in.Limit {
			return groupIDs(out[:min(len(out), in.Limit)]), nil
		}
		sc.after = uuid.NullUUID{UUID: page.last, Valid: true}
	}
}

// scalePage is one page of the scale query: the groups of it that have work, the number of
// groups it read and the last of them.
type scalePage struct {
	work []uuid.UUID
	read int
	last uuid.UUID
}

func (s *Store) scalePage(ctx context.Context, from deployment.GroupState, sc scan) (scalePage, error) {
	ids, err := s.scaleScan(ctx, s.pool, from, sc)
	if err != nil || len(ids) == 0 {
		return scalePage{}, err
	}
	facts, err := s.q.GroupScaleFacts(ctx, s.pool, sqlgen.GroupScaleFactsParams{Ids: ids, FromState: string(from)})
	if err != nil {
		return scalePage{}, err
	}
	out := scalePage{read: len(ids), last: ids[len(ids)-1]}
	for _, f := range facts {
		// A group whose plan cannot be made is work too: scaling it records its failure, and it
		// does not stop the scan of the others.
		if plan, err := planOf(f); err != nil || !plan.IsEmpty() {
			out.work = append(out.work, f.ID)
		}
	}
	return out, nil
}

func (s *Store) scaleScan(ctx context.Context, db sqlgen.DBTX, from deployment.GroupState, sc scan) ([]uuid.UUID, error) {
	environments, _ := s.environments()
	return s.q.GroupScaleTargets(ctx, db, sqlgen.GroupScaleTargetsParams{
		GroupKind: deployment.EnvironmentGroupObjectKind, Environments: environments.placing, Built: environments.built,
		FromState: string(from), Ids: sc.ids, After: sc.after, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// ScaleGroups brings the replicas of the replica groups of ids in from to their counts, or takes
// the next step of the replacement of the replicas without ports. It makes a replica and its
// session for each missing one, and ends the surplus ones: those that do not serve (not running
// with traffic) first, the oldest first, then the oldest serving. A refusal of the session
// creation stops the group and writes its failure row.
func (s *Store) ScaleGroups(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID) (deployment.Scaled, error) {
	var out deployment.Scaled
	var wakes []entity.Type
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		locked, err := s.q.LockReplicaGroups(ctx, tx, sqlgen.LockReplicaGroupsParams{Ids: groupUUIDs(ids), FromState: string(from)})
		if err != nil {
			return fmt.Errorf("lock the replica groups: %w", err)
		}
		if len(locked) == 0 {
			return nil
		}
		targets, err := s.scaleScan(ctx, tx, from, check(locked))
		if err != nil {
			return fmt.Errorf("check the replica groups to scale: %w", err)
		}
		if len(targets) == 0 {
			return nil
		}
		facts, err := s.q.GroupScaleFacts(ctx, tx, sqlgen.GroupScaleFactsParams{Ids: targets, FromState: string(from)})
		if err != nil {
			return fmt.Errorf("read the replica groups to scale: %w", err)
		}
		plans, err := plansOf(facts)
		if err != nil {
			return err
		}
		if err := s.lockCreators(ctx, tx, facts, plans); err != nil {
			return err
		}
		var c history.Changes
		var ended []history.StateChange
		var stopped []uuid.UUID
		for i, f := range facts {
			// A replacement that waits for its new replicas to serve has nothing to do yet.
			if plans[i].IsEmpty() {
				continue
			}
			made, err := s.scaleGroup(ctx, tx, f, plans[i])
			if err != nil {
				return err
			}
			c.States = append(c.States, made.changes...)
			ended = append(ended, made.ended...)
			wakes = append(wakes, made.wakes...)
			stopped = append(stopped, made.stopped...)
			id := groupIDs([]uuid.UUID{f.ID})[0]
			if made.rejected != nil {
				out.Rejected = append(out.Rejected, id)
				c.Failures = append(c.Failures, failure(id.Runtime(), phaseKey{string(from), deployment.PhaseScale}, made.rejected.code, made.rejected.message))
				continue
			}
			out.Changed = append(out.Changed, id)
		}
		if err := s.pendReplicaFrontends(ctx, tx, stopped); err != nil {
			return err
		}
		if err := s.history.Record(ctx, tx, c); err != nil {
			return err
		}
		return s.history.Record(ctx, tx, history.Changes{States: ended})
	})
	if err != nil {
		return deployment.Scaled{}, err
	}
	if len(out.Changed) > 0 || len(wakes) > 0 {
		s.notify(replicaType(), deploymentType())
	}
	s.notify(slices.Compact(slices.SortedFunc(slices.Values(wakes), func(a, b entity.Type) int { return cmp.Compare(string(a), string(b)) }))...)
	return out, nil
}

// lockCreators takes the locks of the session creations of the owners of every group that
// creates a replica, in one call that sorts the ids. The session create of the API server takes
// the same locks the same way, so the two never wait for each other in a cycle. The locks of a
// creation inside it are already held; an advisory lock stays until the transaction ends, also
// when the savepoint of a refused creation is rolled back. The lock of a domain stays until the
// transaction of the batch ends, so every other session creation of that domain waits for the batch. A
// group that only ends replicas takes none.
func (s *Store) lockCreators(ctx context.Context, tx pgx.Tx, facts []sqlgen.GroupScaleFactsRow, plans []deployment.ScalePlan) error {
	var ids []uuid.UUID
	for i, f := range facts {
		if plans[i].CreateCurrent+plans[i].CreateTarget == 0 {
			continue
		}
		ids = append(ids, f.OwnerID.UUID(), f.ProjectID.UUID(), f.DomainID.UUID())
	}
	if len(ids) == 0 {
		return nil
	}
	if err := s.q.LockSessionCreateOwners(ctx, tx, ids); err != nil {
		return fmt.Errorf("lock the owners of the sessions to create: %w", err)
	}
	return nil
}

func plansOf(facts []sqlgen.GroupScaleFactsRow) ([]deployment.ScalePlan, error) {
	out := make([]deployment.ScalePlan, 0, len(facts))
	for _, f := range facts {
		plan, err := planOf(f)
		if err != nil {
			return nil, err
		}
		out = append(out, plan)
	}
	return out, nil
}

// replacesUndeclared reports whether the replicas without ports are replaced now. A replacement
// creates replicas, so it waits while the current revision is unfilled.
func replacesUndeclared(f sqlgen.GroupScaleFactsRow) bool {
	return f.UndeclaredCurrent > 0 && !f.TargetRevisionID.Valid && !f.CurrentUnfilled
}

// planOf is the scale plan of a replica group. Without a target revision, the replicas of the
// current one that did not declare its ports are replaced in the steps of the rolling settings,
// the default ones for another strategy.
func planOf(f sqlgen.GroupScaleFactsRow) (deployment.ScalePlan, error) {
	if replacesUndeclared(f) {
		var settings []byte
		if f.Strategy == deployment.StrategyRolling {
			settings = f.StrategySettings
		}
		rolling, err := deployment.ParseRolling(settings)
		if err != nil {
			return deployment.ScalePlan{}, fmt.Errorf("read the rolling settings of the replica group %s: %w", f.ID, err)
		}
		want := f.DesiredCurrentReplicaCount
		return deployment.PlanReplace(deployment.ReplaceInput{
			Want: want, Surge: rolling.MaxSurge.Surge(want), Unavailable: rolling.MaxUnavailable.Unavailable(want),
			Live: f.LiveCurrent, Serving: f.ServingCurrent,
			Undeclared: f.UndeclaredCurrent, UndeclaredServing: f.UndeclaredServingCurrent,
		}), nil
	}
	want := deployment.Counts{Current: f.DesiredCurrentReplicaCount, Target: f.DesiredTargetReplicaCount}
	// An unfilled revision keeps the replicas it has and gets no new one.
	if f.CurrentUnfilled {
		want.Current = min(want.Current, f.LiveCurrent)
	}
	// The replicas of the current revision also stay while the target one has none to replace them.
	if f.TargetUnfilled {
		want.Current = max(want.Current, min(f.LiveCurrent, f.Replicas))
		want.Target = min(want.Target, f.LiveTarget)
	}
	return deployment.PlanScale(deployment.ScaleInput{
		Want:        want,
		Live:        deployment.Counts{Current: f.LiveCurrent, Target: f.LiveTarget},
		FillCurrent: f.State == string(deployment.GroupReady) || !f.TargetRevisionID.Valid,
		HasTarget:   f.TargetRevisionID.Valid,
	}), nil
}

// rejection is the reason a session creation was refused.
type rejection struct {
	code    string
	message string
}

// scaled is what the scaling of one group did: the rows of the replicas it made and ended,
// and the reason a session creation was refused. ended holds the rows of the replicas whose
// session creation was refused; they are recorded after changes, as a second row of the
// same replica.
type scaled struct {
	rejected *rejection
	changes  []history.StateChange
	ended    []history.StateChange
	// stopped are the running replicas the scaling ended.
	stopped []uuid.UUID
	// wakes are the entity types the sessions made by the group have work for.
	wakes []entity.Type
}

// scaleGroup creates and ends the replicas of one group.
func (s *Store) scaleGroup(ctx context.Context, tx pgx.Tx, f sqlgen.GroupScaleFactsRow, plan deployment.ScalePlan) (scaled, error) {
	var out scaled
	stops, err := s.stop(ctx, tx, f, plan)
	if err != nil {
		return scaled{}, err
	}
	out.changes, out.stopped = stops.changes, stops.running
	for _, side := range []struct {
		revision uuid.NullUUID
		n        int32
	}{{f.CurrentRevisionID, plan.CreateCurrent}, {f.TargetRevisionID, plan.CreateTarget}} {
		for range side.n {
			made, err := s.create(ctx, tx, f, side.revision.UUID)
			if err != nil {
				return scaled{}, err
			}
			out.changes = append(out.changes, made.change)
			out.wakes = append(out.wakes, made.wakes...)
			if made.rejected != nil {
				out.rejected = made.rejected
				out.ended = append(out.ended, made.ended)
				return out, nil
			}
		}
	}
	return out, nil
}

// stops is what ending the surplus replicas of one group did: their history rows and the ids of
// the ones that were running.
type stops struct {
	changes []history.StateChange
	running []uuid.UUID
}

// stop ends the surplus replicas of the plan.
func (s *Store) stop(ctx context.Context, tx pgx.Tx, f sqlgen.GroupScaleFactsRow, plan deployment.ScalePlan) (stops, error) {
	var out stops
	// A replacement ends the declared replicas and the undeclared ones apart.
	var declared, undeclared pgtype.Bool
	if replacesUndeclared(f) {
		declared, undeclared = pgtype.Bool{Bool: true, Valid: true}, pgtype.Bool{Valid: true}
	}
	for _, side := range []struct {
		revision uuid.NullUUID
		n        int32
		declared pgtype.Bool
	}{
		{f.CurrentRevisionID, plan.StopCurrent, declared},
		{f.CurrentRevisionID, plan.StopUndeclared, undeclared},
		{f.TargetRevisionID, plan.StopTarget, pgtype.Bool{}},
	} {
		if side.n == 0 {
			continue
		}
		victims, err := s.q.ScaleVictims(ctx, tx, sqlgen.ScaleVictimsParams{GroupID: f.ID, RevisionID: side.revision, PortsDeclared: side.declared, Lim: side.n})
		if err != nil {
			return stops{}, fmt.Errorf("find the replicas of %s to end: %w", f.ID, err)
		}
		ids := make([]uuid.UUID, 0, len(victims))
		for _, v := range victims {
			ids = append(ids, v.ID)
		}
		stopped, err := s.q.StopReplicas(ctx, tx, ids)
		if err != nil {
			return stops{}, fmt.Errorf("end the replicas of %s: %w", f.ID, err)
		}
		for _, r := range stopped {
			out.changes = append(out.changes, stateChange(replicaIDs([]uuid.UUID{r.ID})[0].Runtime(), r.FromState, string(deployment.ReplicaTerminating)))
			if r.FromState == string(deployment.ReplicaRunning) {
				out.running = append(out.running, r.ID)
			}
		}
	}
	return out, nil
}

// created is the replica a creation made. When the session creation was refused, rejected
// is the reason and ended is the row of the replica that ended with it.
type created struct {
	rejected *rejection
	change   history.StateChange
	ended    history.StateChange
	wakes    []entity.Type
}

// create makes one replica and then its session in a savepoint. A refusal of the session
// creation takes the session back and ends the replica with the result failure.
func (s *Store) create(ctx context.Context, tx pgx.Tx, f sqlgen.GroupScaleFactsRow, revision uuid.UUID) (created, error) {
	id, err := s.q.InsertReplica(ctx, tx, sqlgen.InsertReplicaParams{
		DeploymentID: f.DeploymentID, ReplicaGroupID: f.ID, RevisionID: uuid.NullUUID{UUID: revision, Valid: true}})
	if err != nil {
		return created{}, fmt.Errorf("create the replica of %s: %w", f.ID, err)
	}
	replica := replicaIDs([]uuid.UUID{id})[0]
	out := created{change: stateChange(replica.Runtime(), "", string(deployment.ReplicaCreating))}
	in, err := s.sessionInput(ctx, tx, f, revision)
	if err != nil {
		return created{}, err
	}
	in.ReplicaID = replica
	res, err := s.createSession(ctx, tx, in)
	if err != nil {
		return out, err
	}
	rejected := res.rejected
	if rejected == nil {
		out.wakes = res.wakes
		key := runtimeobject.ObjectKey{Kind: deployment.HealthCheckObjectKind, ID: id.String()}
		if _, err := s.objects.Register(ctx, tx, key, replica.Runtime()); err != nil {
			return created{}, fmt.Errorf("register the health check of the replica %s: %w", id, err)
		}
		return out, nil
	}
	if _, err := s.q.MoveReplicasToTerminated(ctx, tx, sqlgen.MoveReplicasToTerminatedParams{
		Ids: []uuid.UUID{id}, FromState: string(deployment.ReplicaCreating)}); err != nil {
		return created{}, fmt.Errorf("end the replica %s whose session was refused: %w", id, err)
	}
	out.rejected = rejected
	out.ended = withFailure(stateChange(replica.Runtime(), string(deployment.ReplicaCreating), string(deployment.ReplicaTerminated)), rejected.code, rejected.message)
	return out, nil
}

// sessionMade is what the session creation of a replica did: the reason it was refused, or the
// entity types the session made has work for.
type sessionMade struct {
	rejected *rejection
	wakes    []entity.Type
}

// createSession makes the session of a replica in a savepoint.
func (s *Store) createSession(ctx context.Context, tx pgx.Tx, in deployment.ReplicaSession) (sessionMade, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return sessionMade{}, fmt.Errorf("begin the session of the replica %s: %w", in.ReplicaID, err)
	}
	defer func() { _ = sp.Rollback(ctx) }()
	res, err := s.collab.Sessions.Create(ctx, sp, in)
	if err != nil {
		return sessionMade{}, fmt.Errorf("create the session of the replica %s: %w", in.ReplicaID, err)
	}
	if res.Rejected != "" {
		return sessionMade{rejected: &rejection{code: cmp.Or(res.Code, deployment.CodeReplicaRejected), message: res.Rejected}}, nil
	}
	if err := sp.Commit(ctx); err != nil {
		return sessionMade{}, fmt.Errorf("keep the session of the replica %s: %w", in.ReplicaID, err)
	}
	return sessionMade{wakes: append([]entity.Type{sessionType()}, res.Wakes...)}, nil
}

// sessionInput reads the revision of a replica group and builds what the session creation
// takes.
func (s *Store) sessionInput(ctx context.Context, db sqlgen.DBTX, f sqlgen.GroupScaleFactsRow, revision uuid.UUID) (deployment.ReplicaSession, error) {
	rev, err := s.q.RevisionForSession(ctx, db, revision)
	if err != nil {
		return deployment.ReplicaSession{}, fmt.Errorf("read the revision of %s: %w", f.ID, err)
	}
	slots, err := s.q.RevisionSlots(ctx, db, revision)
	if err != nil {
		return deployment.ReplicaSession{}, fmt.Errorf("read the resource slots of the revision of %s: %w", f.ID, err)
	}
	mounts, err := s.q.RevisionMounts(ctx, db, revision)
	if err != nil {
		return deployment.ReplicaSession{}, fmt.Errorf("read the mounts of the revision of %s: %w", f.ID, err)
	}
	agents, err := s.q.ScaleAgents(ctx, db, f.DeploymentID)
	if err != nil {
		return deployment.ReplicaSession{}, fmt.Errorf("read the agents of %s: %w", f.DeploymentID, err)
	}
	// main took names no kernel takes: the replica runs without them.
	environ, refused := resourceopts.SplitEnviron(rev.Environ)
	if len(refused) > 0 {
		slog.WarnContext(ctx, "a replica leaves out environment variables no kernel takes",
			"deployment", f.DeploymentID, "revision", revision, "names", refused)
	}
	in := deployment.ReplicaSession{
		SessionGroupID: *f.SessionGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, OwnerID: f.OwnerID,
		ResourceGroupID: f.ResourceGroupID, RevisionID: revision, ImageID: rev.ImageID,
		ClusterMode: rev.ClusterMode, ClusterSize: rev.ClusterSize, Environ: environ, ResourceOpts: rev.ResourceOpts,
		StartupCommand: textPointer(rev.StartupCommand), BootstrapScript: textPointer(rev.BootstrapScript),
		CallbackURL: textPointer(rev.CallbackUrl), AgentIDs: agents,
		AgentSelectionPolicy: deployment.AgentSelectionPolicy(f.AgentSelectionPolicy), DeviceModelID: rev.DeviceModelID,
		CudaDevices: rev.CudaDevices,
	}
	if in.Content, err = revisionContent(rev); err != nil {
		return deployment.ReplicaSession{}, fmt.Errorf("read the content of the revision of %s: %w", f.ID, err)
	}
	// Both columns are NULL or neither is.
	if rev.MetricsPort.Valid {
		in.Metrics = &metricsendpoint.Endpoint{Port: rev.MetricsPort.Int32, Path: rev.MetricsPath.String}
	}
	for _, sl := range slots {
		in.Resources = append(in.Resources, deployment.Slot{TypeID: sl.ResourceSlotTypeID, Quantity: sl.Quantity})
	}
	for _, m := range mounts {
		in.Mounts = append(in.Mounts, deployment.Mount{
			VFolderID: m.VfolderID, Destination: textPointer(m.MountDestination), Subpath: textPointer(m.Subpath), Permission: m.MountPermission})
	}
	return in, nil
}

// revisionContent is the content of a revision. A replica is made of a complete one alone.
func revisionContent(rev sqlgen.RevisionForSessionRow) (deployment.RevisionContent, error) {
	c := deployment.RevisionContent{
		SupplementaryGIDs: rev.SupplementaryGids, UseSudo: rev.UseSudo,
		ImageCommand: rev.ImageCommand, ServicePorts: rev.ImageServicePorts,
	}
	if rev.ContainerUid.Valid {
		c.UID = &rev.ContainerUid.Int32
	}
	if rev.ContainerMainGid.Valid {
		c.MainGID = &rev.ContainerMainGid.Int32
	}
	if rev.InterpolationDelimiters != nil {
		var delimiters []sessionvalues.Delimiter
		if err := json.Unmarshal(rev.InterpolationDelimiters, &delimiters); err != nil {
			return c, fmt.Errorf("read the delimiters: %w", err)
		}
		c.Interpolation = &sessionvalues.Interpolation{Delimiters: delimiters}
	}
	return c, nil
}

func textPointer(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}
