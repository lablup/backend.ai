package workerdeployment

import (
	"context"
	"fmt"
	"net"
	"reflect"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressrules "github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/store/common/history"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// The reasons the store gives for an address it does not write.
const (
	reasonNoIngress   = "the cluster of the deployment has no ingress of the ingress group"
	reasonNoDomain    = "the ingress group has no domain"
	reasonNoExtAuthz  = "the ext_authz settings of the ingress are not applied"
	reasonNoGroups    = "the deployment has no replica group to send requests to"
	frontendIsPending = "pending"
)

// AddressCandidates returns at most limit deployments of state with a pending ingress frontend to
// write: not tried since it was pended, one whose cluster could not be asked (its backoff
// decides) or one tried Options.AddressRecheck ago.
func (s *Store) AddressCandidates(ctx context.Context, state deployment.State, in deployment.Scan[entity.DeploymentKind]) ([]entity.DeploymentID, error) {
	sc := candidates(nil, deploymentUUIDs(in.Skip), in.Backoff, in.Limit)
	ids, err := s.q.AddressCandidates(ctx, s.pool, sqlgen.AddressCandidatesParams{
		FromState: string(state), Skip: sc.skip, BaseSeconds: sc.base, MaxExponent: maxExponent, MaxSeconds: sc.max, Lim: sc.lim,
		RecheckSecs: s.addressRecheck.Seconds(), UnreachedReason: appaddress.ReasonUnreached})
	if err != nil {
		return nil, fmt.Errorf("find the addresses to write: %w", err)
	}
	return ids, nil
}

// PendingFrontends returns the pending ingress frontends of the deployment.
func (s *Store) PendingFrontends(ctx context.Context, id entity.DeploymentID) ([]ingressfrontend.FrontendID, error) {
	ids, err := s.q.PendingAddressFrontends(ctx, s.pool, id.UUID())
	if err != nil {
		return nil, fmt.Errorf("read the pending frontends: %w", err)
	}
	return ids, nil
}

// AddressPlan reads what the frontend is to be written as, right before its write. ok is false
// when it is not pending any more.
func (s *Store) AddressPlan(ctx context.Context, id ingressfrontend.FrontendID) (appaddress.Plan, bool, error) {
	read, err := s.readAddress(ctx, s.pool, id)
	if err != nil {
		return appaddress.Plan{}, false, err
	}
	return read.plan, read.state == frontendIsPending, nil
}

// addressRead is the plan of a frontend and its state, empty for a frontend that is gone or
// releasing.
type addressRead struct {
	plan  appaddress.Plan
	state string
}

func (s *Store) readAddress(ctx context.Context, db sqlgen.DBTX, id ingressfrontend.FrontendID) (addressRead, error) {
	var none addressRead
	rows, err := s.q.AddressTarget(ctx, db, id)
	if err != nil || len(rows) == 0 {
		if err != nil {
			err = fmt.Errorf("read the frontend: %w", err)
		}
		return none, err
	}
	t := rows[0]
	backends, err := s.q.AddressBackends(ctx, db, t.DeploymentID)
	if err != nil {
		return none, fmt.Errorf("read the backends: %w", err)
	}
	groups, err := s.q.AddressGroups(ctx, db, t.DeploymentID)
	if err != nil {
		return none, fmt.Errorf("read the replica groups: %w", err)
	}
	host := t.Subdomain + "." + t.Domain
	plan := appaddress.Plan{
		EnvironmentID: t.ExecutionEnvironmentID, Authenticated: t.Authenticated, URL: "https://" + host, Timeout: s.addressTimeout,
		Address: appaddress.Address{
			Frontend: id, Hostname: host, Backend: t.BackendID, Groups: addressGroups(groups),
			Gateway: appaddress.Gateway{Namespace: t.GatewayNamespace, Name: t.GatewayName, Port: t.Port},
		},
	}
	if t.Port != ingressrules.DefaultHTTPSPort {
		plan.URL = "https://" + net.JoinHostPort(host, strconv.Itoa(int(t.Port)))
	}
	for _, b := range backends {
		backend := appaddress.Backend{ID: b.ID}
		if b.Port.Valid {
			backend.Port = &b.Port.Int32
		}
		plan.Address.Backends = append(plan.Address.Backends, backend)
	}
	switch {
	case !t.HasIngress:
		plan.State, plan.Reason = appaddress.FrontendFailed, reasonNoIngress
	case t.Domain == "":
		plan.State, plan.Reason = appaddress.FrontendFailed, reasonNoDomain
	case t.Authenticated && !t.ExtAuthzApplied:
		plan.State, plan.Reason = appaddress.FrontendPending, reasonNoExtAuthz
	case len(groups) == 0:
		plan.State, plan.Reason = appaddress.FrontendPending, reasonNoGroups
	}
	return addressRead{plan: plan, state: t.State}, nil
}

// addressGroups gives each group its ratio. A group with no replica to receive requests gets 0
// when another has one; when none has, the ratios stay.
func addressGroups(rows []sqlgen.AddressGroupsRow) []appaddress.Group {
	receiving := slices.ContainsFunc(rows, func(r sqlgen.AddressGroupsRow) bool { return r.Receiving })
	out := make([]appaddress.Group, 0, len(rows))
	for _, r := range rows {
		g := appaddress.Group{ID: r.ID, Weight: r.TrafficWeight}
		if receiving && !r.Receiving {
			g.Weight = 0
		}
		out = append(out, g)
	}
	return out
}

// RecordAddresses records what writing the frontends of a deployment of state gave. A frontend
// whose plan is no longer the one written is left pending, one another writer had applied too,
// so that it is written again. A cluster that could not be asked writes the failure row of the
// deployment. The URL of the deployment follows its frontends. While another deployment of the
// state has a frontend not tried yet, it wakes the deployment Machine, so that the ones past the
// limit of a scan do not wait for the poll.
func (s *Store) RecordAddresses(ctx context.Context, state deployment.State, id entity.DeploymentID, writes []appaddress.Write) error {
	moved, more := false, false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The deployment comes before its frontends, as in every write that pends them.
		if err := s.q.LockAddressDeployment(ctx, tx, id); err != nil {
			return fmt.Errorf("lock the deployment: %w", err)
		}
		frontends := make([]uuid.UUID, 0, len(writes))
		for _, w := range writes {
			frontends = append(frontends, w.Plan.Address.Frontend.UUID())
		}
		if err := s.q.LockAddressFrontends(ctx, tx, frontends); err != nil {
			return fmt.Errorf("lock the frontends: %w", err)
		}
		unreached := ""
		for _, w := range writes {
			now, err := s.readAddress(ctx, tx, w.Plan.Address.Frontend)
			if err != nil {
				return err
			}
			if now.state == "" {
				continue
			}
			set := sqlgen.SetFrontendAddressParams{ID: w.Plan.Address.Frontend, State: string(w.State), FailureReason: w.Reason}
			if !reflect.DeepEqual(now.plan, w.Plan) {
				set.State, set.FailureReason = frontendIsPending, ""
			} else if w.State == appaddress.FrontendApplied {
				set.Url = w.Plan.URL
			}
			if err := s.q.SetFrontendAddress(ctx, tx, set); err != nil {
				return fmt.Errorf("record the address: %w", err)
			}
			if w.Unreached {
				unreached = w.Reason
			}
		}
		key := phaseKey{string(state), deployment.PhaseWriteAddress}
		if unreached != "" {
			err := s.history.Record(ctx, tx, history.Changes{Failures: []history.Failure{
				failure(id.Runtime(), key, deployment.CodeAddressUnreached, unreached)}})
			if err != nil {
				return err
			}
		} else if err := s.recordCompletions(ctx, tx, []entity.RuntimeID{id.Runtime()}, key); err != nil {
			return err
		}
		var err error
		if moved, err = s.setDeploymentURL(ctx, tx, id); err != nil {
			return err
		}
		more, err = s.q.HasUntriedAddresses(ctx, tx, sqlgen.HasUntriedAddressesParams{FromState: string(state), ID: id.UUID()})
		if err != nil {
			return fmt.Errorf("find the addresses not tried: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if moved {
		s.notify(deploymentGroupType())
	}
	if more {
		s.notify(deploymentType())
	}
	return nil
}

// setDeploymentURL sets the URL of the deployment to the one its frontends show, and reports a
// change. The components that depend on the deployment wait for it.
func (s *Store) setDeploymentURL(ctx context.Context, tx pgx.Tx, id entity.DeploymentID) (bool, error) {
	all, err := s.addresses.Frontends(ctx, tx, deploymentUUIDs([]entity.DeploymentID{id}))
	if err != nil {
		return false, err
	}
	publications := make([]ingressrules.Publication, 0, len(all[id.UUID()]))
	for _, f := range all[id.UUID()] {
		publications = append(publications, ingressrules.Publication{
			ID: entity.NewFieldID[ingressfrontend.Kind](f.ID), Port: f.Port, Position: f.Position,
			Public: f.Public, Default: f.Default, Releasing: f.Releasing, URL: f.URL,
		})
	}
	var url pgtype.Text
	if shown := ingressrules.PublicAddressOf(publications).URL; shown != nil {
		url = pgtype.Text{String: *shown, Valid: true}
	}
	n, err := s.q.SetDeploymentURL(ctx, tx, sqlgen.SetDeploymentURLParams{ID: id, Url: url})
	if err != nil {
		return false, fmt.Errorf("record the URL of the deployment: %w", err)
	}
	return n > 0, nil
}
