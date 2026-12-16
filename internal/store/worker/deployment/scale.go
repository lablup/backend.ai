package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// ScaleCandidates returns at most limit replica groups in from whose live replicas differ
// from their counts.
func (s *Store) ScaleCandidates(ctx context.Context, from deployment.GroupState, in deployment.Scan[deployment.ReplicaGroupKind]) ([]deployment.ReplicaGroupID, error) {
	ids, err := s.scaleScan(ctx, s.pool, from, candidates(nil, groupUUIDs(in.Skip), in.Backoff, in.Limit))
	if err != nil {
		return nil, fmt.Errorf("find the replica groups to scale: %w", err)
	}
	return groupIDs(ids), nil
}

func (s *Store) scaleScan(ctx context.Context, db sqlgen.DBTX, from deployment.GroupState, sc scan) ([]uuid.UUID, error) {
	return s.q.GroupScaleTargets(ctx, db, sqlgen.GroupScaleTargetsParams{
		FromState: string(from), Ids: sc.ids, Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim})
}

// ScaleGroups brings the replicas of the replica groups of ids in from to their counts. It
// makes a replica and its session for each missing one, and ends the surplus ones: the
// replicas that are still creating first, then the oldest running. A refusal of the session
// creation stops the group and writes its failure row.
func (s *Store) ScaleGroups(ctx context.Context, from deployment.GroupState, ids []deployment.ReplicaGroupID) (deployment.Scaled, error) {
	var out deployment.Scaled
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
		var c history.Changes
		for _, f := range facts {
			rejected, err := s.scaleGroup(ctx, tx, f, &c)
			if err != nil {
				return err
			}
			id := groupIDs([]uuid.UUID{f.ID})[0]
			if rejected != nil {
				out.Rejected = append(out.Rejected, id)
				c.Failures = append(c.Failures, failure(id.Runtime(), phaseKey{string(from), deployment.PhaseScale}, rejected.code, rejected.message))
				continue
			}
			out.Changed = append(out.Changed, id)
		}
		done, err := s.completions(ctx, tx, groupRuntimes(groupUUIDs(out.Changed)), phaseKey{string(from), deployment.PhaseScale})
		if err != nil {
			return err
		}
		c.States = append(c.States, done...)
		return s.history.Record(ctx, tx, c)
	})
	if err != nil {
		return deployment.Scaled{}, err
	}
	if len(out.Changed) > 0 {
		s.notify(replicaType(), deploymentType())
	}
	return out, nil
}

// rejection is the reason a session creation was refused.
type rejection struct {
	code    string
	message string
}

// scaleGroup creates and ends the replicas of one group and adds their history rows to c.
func (s *Store) scaleGroup(ctx context.Context, tx pgx.Tx, f sqlgen.GroupScaleFactsRow, c *history.Changes) (*rejection, error) {
	plan := deployment.PlanScale(deployment.ScaleInput{
		Want:        deployment.Counts{Current: f.DesiredCurrentReplicaCount, Target: f.DesiredTargetReplicaCount},
		Live:        deployment.Counts{Current: f.LiveCurrent, Target: f.LiveTarget},
		FillCurrent: f.State == string(deployment.GroupReady),
		HasTarget:   f.TargetRevisionID.Valid,
	})
	stopped, err := s.stop(ctx, tx, f, plan)
	if err != nil {
		return nil, err
	}
	c.States = append(c.States, stopped...)
	for _, side := range []struct {
		revision uuid.NullUUID
		n        int32
	}{{f.CurrentRevisionID, plan.CreateCurrent}, {f.TargetRevisionID, plan.CreateTarget}} {
		for range side.n {
			made, err := s.create(ctx, tx, f, side.revision.UUID)
			if err != nil || made.rejected != nil {
				return made.rejected, err
			}
			c.States = append(c.States, made.change)
		}
	}
	return nil, nil
}

// stop ends the surplus replicas of the plan and returns their history rows.
func (s *Store) stop(ctx context.Context, tx pgx.Tx, f sqlgen.GroupScaleFactsRow, plan deployment.ScalePlan) ([]history.StateChange, error) {
	var changes []history.StateChange
	for _, side := range []struct {
		revision uuid.NullUUID
		n        int32
	}{{f.CurrentRevisionID, plan.StopCurrent}, {f.TargetRevisionID, plan.StopTarget}} {
		if side.n == 0 {
			continue
		}
		victims, err := s.q.ScaleVictims(ctx, tx, sqlgen.ScaleVictimsParams{GroupID: f.ID, RevisionID: side.revision, Lim: side.n})
		if err != nil {
			return nil, fmt.Errorf("find the replicas of %s to end: %w", f.ID, err)
		}
		ids := make([]uuid.UUID, 0, len(victims))
		for _, v := range victims {
			ids = append(ids, v.ID)
		}
		stopped, err := s.q.StopReplicas(ctx, tx, ids)
		if err != nil {
			return nil, fmt.Errorf("end the replicas of %s: %w", f.ID, err)
		}
		for _, r := range stopped {
			changes = append(changes, stateChange(replicaIDs([]uuid.UUID{r.ID})[0].Runtime(), r.FromState, string(deployment.ReplicaTerminating)))
		}
	}
	return changes, nil
}

// created is the replica a creation made, or the reason the session creation was refused.
type created struct {
	rejected *rejection
	change   history.StateChange
}

// create makes one replica and its session in a savepoint. A refusal of the session creation
// takes the replica back and returns the reason.
func (s *Store) create(ctx context.Context, tx pgx.Tx, f sqlgen.GroupScaleFactsRow, revision uuid.UUID) (created, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return created{}, fmt.Errorf("begin the replica of %s: %w", f.ID, err)
	}
	defer func() { _ = sp.Rollback(ctx) }()
	id, err := s.q.InsertReplica(ctx, sp, sqlgen.InsertReplicaParams{
		DeploymentID: f.DeploymentID, ReplicaGroupID: f.ID, RevisionID: uuid.NullUUID{UUID: revision, Valid: true}})
	if err != nil {
		return created{}, fmt.Errorf("create the replica of %s: %w", f.ID, err)
	}
	in, err := s.sessionInput(ctx, sp, f, revision)
	if err != nil {
		return created{}, err
	}
	in.ReplicaID = replicaIDs([]uuid.UUID{id})[0]
	res, err := s.collab.Sessions.Create(ctx, sp, in)
	if err != nil {
		return created{}, fmt.Errorf("create the session of the replica %s: %w", id, err)
	}
	if res.Rejected != "" {
		return created{rejected: &rejection{code: res.Code, message: res.Rejected}}, nil
	}
	if err := sp.Commit(ctx); err != nil {
		return created{}, fmt.Errorf("keep the replica of %s: %w", f.ID, err)
	}
	return created{change: stateChange(in.ReplicaID.Runtime(), "", string(deployment.ReplicaCreating))}, nil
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
	in := deployment.ReplicaSession{
		SessionGroupID: f.SessionGroupID, DomainID: f.DomainID, ProjectID: f.ProjectID, OwnerID: f.OwnerID,
		ResourceGroupID: f.ResourceGroupID, RevisionID: revision, ImageID: rev.ImageID,
		ClusterMode: rev.ClusterMode, ClusterSize: rev.ClusterSize, Environ: rev.Environ, ResourceOpts: rev.ResourceOpts,
		StartupCommand: textPointer(rev.StartupCommand), BootstrapScript: textPointer(rev.BootstrapScript),
		CallbackURL: textPointer(rev.CallbackUrl), AgentIDs: agents,
		AgentSelectionPolicy: deployment.AgentSelectionPolicy(f.AgentSelectionPolicy),
	}
	for _, sl := range slots {
		in.Resources = append(in.Resources, deployment.Slot{TypeID: sl.ResourceSlotTypeID, Quantity: sl.Quantity})
	}
	if rev.ModelVfolderID != nil {
		dest := rev.ModelMountDestination
		in.Mounts = append(in.Mounts, deployment.Mount{
			VFolderID: rev.ModelVfolderID, Destination: &dest, Subpath: textPointer(rev.ModelMountSubpath), Permission: rev.ModelMountPermission})
	}
	for _, m := range mounts {
		in.Mounts = append(in.Mounts, deployment.Mount{
			VFolderID: m.VfolderID, Destination: textPointer(m.MountDestination), Subpath: textPointer(m.Subpath), Permission: m.MountPermission})
	}
	return in, nil
}

func textPointer(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}
