package ingressclaim

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim/internal/sqlgen"
)

// The states of a frontend the package decides by.
const (
	stateReleasing = "releasing"
	stateApplied   = "applied"
)

// The finished states of a session.
const (
	sessionTerminated = "terminated"
	sessionCancelled  = "cancelled"
)

// The changes below take the locks in the order of Create: the groups of the frontends, their
// current, previous and new ones, FOR SHARE in the order of their ids, then the backend, then the
// frontends. A writer of a group locks it and then its frontends, so the groups come first. The
// caller holds the row lock of the target. Pend is the exception: it changes the state alone, so
// it locks only the frontends, and its caller needs no lock of the target. ReleaseSessionFrontends
// deletes the backends after the frontends: the one other writer of a backend of a session is
// Create, and the row lock of the session orders the two. RemoveReleased locks the row of the
// target FOR SHARE, so that its state does not change under it, then the groups and the backend,
// then the frontends of the target in the order of their ids.

// Regroup is the move of a frontend to another group.
type Regroup struct {
	// Target is the session or the deployment of the frontend.
	Target   entity.RuntimeID
	Frontend uuid.UUID
	Group    entity.RuntimeID
	// Protocol is the protocol of the app of the frontend.
	Protocol Protocol
	// Subdomain and Port are the name and port in the new group. Nil keeps the current one.
	Subdomain   *string
	Port        *int
	Enforcement PortEnforcement
	// GroupPath is the field of the group in the request of the caller. The conflict with another
	// frontend of the backend in the group names it; empty names no field.
	GroupPath string
}

// Regroup moves the frontend to the group and makes it pending.
// The address it had first stays in previous_* until the worker closes it: a second move keeps
// it, and a move back to it clears it. A frontend in the group already stays as it is.
//
// A preferred port another frontend holds takes a free port of the pool.
//
// A frontend of another target is not found. A group the domain and the project of the target do
// not both allow, a name that breaks Rules, a port that is not in the pool of the group and a TCP
// app in a group with no allowed client network are invalid input. A releasing frontend, a name or
// a strict port another frontend holds, one given in the input with its entityext.FieldErrors, and a second
// frontend of the backend in the group are a conflict, and so is a frontend whose groups changed
// while the locks were taken. An error leaves rows behind until the caller rolls the transaction
// back.
func (w *Writer) Regroup(ctx context.Context, tx pgx.Tx, in Regroup) error {
	claim := Input{Target: in.Target, Group: in.Group, Protocol: in.Protocol, Subdomain: in.Subdomain,
		Enforcement: in.Enforcement, op: errcode.Update}
	if err := w.checkInput(claim); err != nil {
		return err
	}
	locked, err := w.lockBackend(ctx, tx, claim, in.Frontend)
	if err != nil {
		return err
	}
	cur := locked.frontend
	if cur.IngressGatewayGroupID == in.Group.UUID {
		return nil
	}
	pool, err := w.lockGroup(ctx, tx, claim)
	if err != nil {
		return err
	}
	next := cur
	if in.Subdomain != nil {
		next.Subdomain = *in.Subdomain
	}
	if in.Port != nil {
		next.Port = int32(*in.Port)
	}
	if err := w.checkPort(claim, int(next.Port), pool); err != nil {
		return err
	}
	if slices.ContainsFunc(locked.others, func(o sqlgen.LockClaimFrontendsRow) bool { return o.IngressGatewayGroupID == in.Group.UUID }) {
		const msg = "the app already has an address in the ingress gateway group"
		if in.GroupPath == "" {
			return refuse(claim, errcode.Conflict, msg)
		}
		return inUse(claim, in.GroupPath, msg)
	}
	held, err := w.holdName(ctx, tx, claim, next)
	if err != nil {
		return err
	}
	if !held {
		const msg = "the name is in use in the ingress gateway group"
		if in.Subdomain == nil {
			return refuse(claim, errcode.Conflict, msg)
		}
		return inUse(claim, "subdomain", msg)
	}
	want := portClaim{in: claim, frontend: cur.ID, port: next.Port, pool: pool}
	held, err = w.holdOwnPort(ctx, tx, want)
	if err != nil {
		return err
	}
	if !held {
		if in.Enforcement != PortPreferred {
			const msg = "the port is in use in the ingress gateway group"
			if in.Port == nil {
				return refuse(claim, errcode.Conflict, msg)
			}
			return inUse(claim, "port", msg)
		}
		if next.Port, err = w.freePort(ctx, tx, want); err != nil {
			return err
		}
	}
	return w.move(ctx, tx, claim, next)
}

// move writes the address of f, whose name and port are held, to the group of in, drops the
// names and ports the frontend no longer has and syncs the ingress gateway scopes.
func (w *Writer) move(ctx context.Context, tx pgx.Tx, in Input, f sqlgen.LockClaimFrontendsRow) error {
	ingress, err := w.q.MoveClaimFrontend(ctx, tx, sqlgen.MoveClaimFrontendParams{
		ID: f.ID, IngressGatewayGroupID: in.Group.UUID, Subdomain: f.Subdomain, Port: f.Port,
	})
	if err != nil {
		return translate(err, in)
	}
	if err := w.q.DeleteUnusedSubdomainClaims(ctx, tx, f.ID); err != nil {
		return translate(err, in)
	}
	if err := w.q.DeleteUnusedPortClaims(ctx, tx, f.ID); err != nil {
		return translate(err, in)
	}
	return w.syncGateways(ctx, tx, gatewaySync{ingresses: []uuid.UUID{ingress}})
}

// ClosePrevious forgets the previous address of the frontend and gives up its name and port. The
// worker calls it in the transaction that records the current address as applied, holding the row
// lock of the frontend. A frontend with no previous address stays as it is.
func (w *Writer) ClosePrevious(ctx context.Context, tx pgx.Tx, frontend uuid.UUID) error {
	claim := Input{op: errcode.Update}
	cleared, err := w.q.ClearClaimPrevious(ctx, tx, frontend)
	if err != nil {
		return translate(err, claim)
	}
	if len(cleared) == 0 {
		return nil
	}
	if err := w.q.DeleteUnusedSubdomainClaims(ctx, tx, frontend); err != nil {
		return translate(err, claim)
	}
	if err := w.q.DeleteUnusedPortClaims(ctx, tx, frontend); err != nil {
		return translate(err, claim)
	}
	return w.syncGateways(ctx, tx, gatewaySync{ingresses: cleared})
}

// LockFrontends locks the frontends in the order of their ids, before RecordAddress of each. The
// caller holds the row lock of their target.
func (w *Writer) LockFrontends(ctx context.Context, tx pgx.Tx, frontends []uuid.UUID) error {
	if err := w.q.LockAddressFrontends(ctx, tx, frontends); err != nil {
		return fmt.Errorf("lock the frontends: %w", err)
	}
	return nil
}

// AddressRecord is what a write of the address leaves a frontend as.
type AddressRecord struct {
	Frontend uuid.UUID
	// State is pending, applied or failed.
	State string
	// Reason says why it is not applied, empty for none.
	Reason string
	// URL is the URL of an applied address. An empty one keeps the URL the frontend has.
	URL string
}

// RecordAddress sets the state of a frontend that is locked. An applied one gives up its previous
// address (ClosePrevious).
func (w *Writer) RecordAddress(ctx context.Context, tx pgx.Tx, r AddressRecord) error {
	set := sqlgen.SetFrontendAddressParams{ID: r.Frontend, State: r.State, FailureReason: r.Reason, Url: r.URL}
	if err := w.q.SetFrontendAddress(ctx, tx, set); err != nil {
		return fmt.Errorf("record the address: %w", err)
	}
	if r.State != stateApplied {
		return nil
	}
	return w.ClosePrevious(ctx, tx, r.Frontend)
}

// Readdress is the change of the name and port of a frontend in its group.
type Readdress struct {
	// Target is the session or the deployment of the frontend.
	Target   entity.RuntimeID
	Frontend uuid.UUID
	// Protocol is the protocol of the app of the frontend.
	Protocol Protocol
	// Subdomain and Port are the new name and port. Nil keeps the current one.
	Subdomain   *string
	Port        *int
	Enforcement PortEnforcement
}

// Readdress changes the name and port of the frontend and makes it pending. The address it had
// first stays in previous_* as with Regroup. A name and port the frontend has already stay as
// they are. A preferred port another frontend holds keeps the current one while the pool rule
// takes it. It reports whether it changed the frontend.
//
// A frontend of another target is not found. A group the domain and the project of the target no
// longer both allow, a name that breaks Rules and a port that is not in the pool of the group are
// invalid input. A releasing frontend and a name or a strict port another frontend holds are a
// conflict, the last two with their entityext.FieldErrors, `subdomain` or `port`. An error leaves
// rows behind until the caller rolls the transaction back.
func (w *Writer) Readdress(ctx context.Context, tx pgx.Tx, in Readdress) (bool, error) {
	claim := Input{Target: in.Target, Protocol: in.Protocol, Subdomain: in.Subdomain, Enforcement: in.Enforcement, op: errcode.Update}
	if err := w.checkInput(claim); err != nil {
		return false, err
	}
	locked, err := w.lockBackend(ctx, tx, claim, in.Frontend)
	if err != nil {
		return false, err
	}
	cur := locked.frontend
	claim.Group = entity.RuntimeID{UUID: cur.IngressGatewayGroupID}
	pool, err := w.lockGroup(ctx, tx, claim)
	if err != nil {
		return false, err
	}
	next := cur
	if in.Subdomain != nil {
		next.Subdomain = *in.Subdomain
	}
	if in.Port != nil && *in.Port != int(cur.Port) {
		if err := w.checkPort(claim, *in.Port, pool); err != nil {
			return false, err
		}
		next.Port = int32(*in.Port)
	}
	if next.Subdomain == cur.Subdomain && next.Port == cur.Port {
		return false, nil
	}
	held, err := w.holdName(ctx, tx, claim, next)
	if err != nil {
		return false, err
	}
	if !held {
		return false, inUse(claim, "subdomain", "the name is in use in the ingress gateway group")
	}
	if next.Port != cur.Port {
		next.Port, err = w.holdNewPort(ctx, tx, portClaim{in: claim, frontend: cur.ID, port: next.Port, pool: pool}, cur.Port)
		if err != nil {
			return false, err
		}
		// holdNewPort may keep the current port.
		if next.Subdomain == cur.Subdomain && next.Port == cur.Port {
			return false, nil
		}
	}
	err = w.move(ctx, tx, claim, next)
	return err == nil, err
}

// holdNewPort holds the port asked for and returns the one the frontend takes. When another
// frontend holds it and the enforcement is preferred, that is current while the pool rule takes
// it, 443 included, and a free port of the pool otherwise.
func (w *Writer) holdNewPort(ctx context.Context, tx pgx.Tx, c portClaim, current int32) (int32, error) {
	held, err := w.holdOwnPort(ctx, tx, c)
	if err != nil || held {
		return c.port, err
	}
	if c.in.Enforcement != PortPreferred {
		return 0, inUse(c.in, "port", "the port is in use in the ingress gateway group")
	}
	if w.checkPort(c.in, int(current), c.pool) == nil {
		return current, nil
	}
	return w.freePort(ctx, tx, c)
}

// ReleaseFrontend makes the frontend of the target releasing. It keeps its address until the worker
// removes it. A frontend of another target is not found, and a releasing one is a conflict.
func (w *Writer) ReleaseFrontend(ctx context.Context, tx pgx.Tx, target entity.RuntimeID, frontend uuid.UUID) error {
	claim := Input{Target: target, op: errcode.Purge}
	if _, err := w.lockBackend(ctx, tx, claim, frontend); err != nil {
		return err
	}
	if err := w.q.ReleaseClaimFrontend(ctx, tx, frontend); err != nil {
		return translate(err, claim)
	}
	// The release may be of the last frontend of a deployment that waited.
	if target.Type != (entity.DeploymentKind{}).Type() {
		return nil
	}
	return w.RecordTrafficApplied(ctx, tx, target.UUID)
}

// PendRatio is Pend for the deployments whose traffic ratio the transaction wrote. One with no
// frontend to wait for has the ratio recorded applied at once, so that a frontend added later
// does not move that time. The caller holds the locks of the deployments.
func (w *Writer) PendRatio(ctx context.Context, tx pgx.Tx, deployments []uuid.UUID) error {
	if err := w.Pend(ctx, tx, deployments); err != nil {
		return err
	}
	for _, deployment := range deployments {
		if err := w.RecordTrafficApplied(ctx, tx, deployment); err != nil {
			return err
		}
	}
	return nil
}

// RecordTrafficApplied records, once for the present ratio of the deployment, since when no
// ingress frontend of it waits to apply. It records nothing while one does. The caller holds the
// lock of the deployment.
func (w *Writer) RecordTrafficApplied(ctx context.Context, tx pgx.Tx, deployment uuid.UUID) error {
	if err := w.q.RecordTrafficApplied(ctx, tx, deployment); err != nil {
		return db.TranslateError(err, (entity.DeploymentKind{}).Type(), errcode.Update)
	}
	return nil
}

// checkPort is the invalid input of a port the pool of a group does not have.
func (w *Writer) checkPort(in Input, port int, pool []int32) error {
	ports := make([]int, len(pool))
	for i, p := range pool {
		ports[i] = int(p)
	}
	check := w.rules.CheckTCPPort
	if in.Protocol == ProtocolHTTP {
		check = w.rules.CheckHTTPSPort
	}
	return check(in.Target.Type, in.operation(), port, ports)
}

// holdName holds the name of f in the group of in. A row the frontend holds there already, as
// its current or previous name, is kept and counts as held.
func (w *Writer) holdName(ctx context.Context, tx pgx.Tx, in Input, f sqlgen.LockClaimFrontendsRow) (bool, error) {
	n, err := w.q.InsertSubdomainClaim(ctx, tx, sqlgen.InsertSubdomainClaimParams{
		IngressGatewayGroupID: in.Group.UUID, Subdomain: f.Subdomain, IngressFrontendID: f.ID,
	})
	if err != nil {
		return false, translate(err, in)
	}
	if n > 0 {
		return true, nil
	}
	own, err := w.q.HasSubdomainClaim(ctx, tx, sqlgen.HasSubdomainClaimParams{
		IngressGatewayGroupID: in.Group.UUID, Subdomain: f.Subdomain, IngressFrontendID: f.ID,
	})
	if err != nil {
		return false, translate(err, in)
	}
	return own, nil
}

// holdOwnPort is holdPort, where a row the frontend holds already counts as held.
func (w *Writer) holdOwnPort(ctx context.Context, tx pgx.Tx, c portClaim) (bool, error) {
	held, err := w.holdPort(ctx, tx, c)
	if err != nil || held {
		return held, err
	}
	own, err := w.q.HasPortClaim(ctx, tx, sqlgen.HasPortClaimParams{
		IngressGatewayGroupID: c.in.Group.UUID, Port: c.port, IngressFrontendID: c.frontend,
	})
	if err != nil {
		return false, translate(err, c.in)
	}
	return own, nil
}

// TargetPort is the change of the port of the deployment a frontend sends to.
type TargetPort struct {
	// Target is the deployment of the frontend.
	Target   entity.RuntimeID
	Frontend uuid.UUID
	// Port is the port of the deployment. Nil is the first port of the revision.
	Port *int
}

// SetTargetPort changes the port of the backend of the frontend and makes the frontends of the
// backend pending, the releasing ones left as they are. Their addresses stay. A backend with the
// port already stays as it is.
//
// A target that is not a deployment and a port that breaks Rules are invalid input, a frontend of
// another target is not found, and a releasing frontend and a port another backend of the
// deployment has are a conflict, as is a frontend whose groups changed while the locks were taken.
// A backend whose addresses were all released keeps its port for its tokens; the conflict with it
// says so.
func (w *Writer) SetTargetPort(ctx context.Context, tx pgx.Tx, in TargetPort) error {
	claim := Input{Target: in.Target, TargetPort: in.Port, op: errcode.Update}
	if in.Target.Type != (entity.DeploymentKind{}).Type() {
		return refuse(claim, errcode.InvalidInput, "the target is not a deployment")
	}
	var port pgtype.Int4
	if in.Port != nil {
		if err := w.rules.CheckTargetPort(in.Target.Type, errcode.Update, *in.Port); err != nil {
			return err
		}
		port = pgtype.Int4{Int32: int32(*in.Port), Valid: true}
	}
	locked, err := w.lockBackend(ctx, tx, claim, in.Frontend)
	if err != nil {
		return err
	}
	if locked.port == port {
		return nil
	}
	bare, err := w.q.HasBareClaimBackend(ctx, tx, sqlgen.HasBareClaimBackendParams{DeploymentID: in.Target.UUID, Port: port})
	if err != nil {
		return translate(err, claim)
	}
	if bare {
		return refuse(claim, errcode.Conflict, "an app with no address remains on the port: "+
			"release the present address and create a new one on the port")
	}
	err = w.q.SetClaimBackendPort(ctx, tx, sqlgen.SetClaimBackendPortParams{ID: locked.backend, Port: port})
	if db.UniqueViolated(err) {
		return refuse(claim, errcode.Conflict, "the deployment has a backend of the port")
	}
	if err != nil {
		return translate(err, claim)
	}
	if err := w.q.PendClaimBackendFrontends(ctx, tx, locked.backend); err != nil {
		return translate(err, claim)
	}
	return nil
}

// Pend makes the frontends of the deployments pending, the releasing ones left as they are, so
// that the worker writes their addresses again. A change of the replica groups, their ratio or
// their receiving replicas calls it. It locks the frontends alone, after every lock of the caller
// on a deployment and its replica groups: call it once in a transaction, with every deployment
// the transaction changes.
func (w *Writer) Pend(ctx context.Context, tx pgx.Tx, deployments []uuid.UUID) error {
	if len(deployments) == 0 {
		return nil
	}
	typ := (entity.DeploymentKind{}).Type()
	err := w.q.PendClaimTargetFrontends(ctx, tx, sqlgen.PendClaimTargetFrontendsParams{EntityType: string(typ), EntityIds: deployments})
	if err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	return nil
}

// PendSessions makes the frontends of the sessions that are not being released pending, so that
// they are written again for the main kernels of the next run. The caller holds the row locks of
// the sessions.
func (w *Writer) PendSessions(ctx context.Context, tx pgx.Tx, sessions []entity.SessionID) error {
	if len(sessions) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(sessions))
	for _, s := range sessions {
		ids = append(ids, s.UUID())
	}
	typ := (entity.SessionKind{}).Type()
	err := w.q.PendClaimTargetFrontends(ctx, tx, sqlgen.PendClaimTargetFrontendsParams{EntityType: string(typ), EntityIds: ids})
	if err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	return nil
}

// lockedBackend is a backend and its frontends under their locks.
type lockedBackend struct {
	backend uuid.UUID
	port    pgtype.Int4
	// frontend is the one asked for and others the rest of the backend.
	frontend sqlgen.LockClaimFrontendsRow
	others   []sqlgen.LockClaimFrontendsRow
}

// lockBackend locks the groups of the backend of the frontend and in.Group when it is set, the
// backend and its frontends. A releasing frontend asked for is a conflict.
func (w *Writer) lockBackend(ctx context.Context, tx pgx.Tx, in Input, frontend uuid.UUID) (lockedBackend, error) {
	var none lockedBackend
	const notFound = "the target has no such ingress frontend"
	of, found, err := db.Optional(w.q.GetClaimFrontendBackend(ctx, tx, frontend))
	if err != nil {
		return none, translate(err, in)
	}
	if !found || of.EntityType != string(in.Target.Type) || of.EntityID != in.Target.UUID {
		return none, refuse(in, errcode.NotFound, notFound)
	}
	groups, err := w.q.ListClaimBackendGroups(ctx, tx, of.BackendID)
	if err != nil {
		return none, translate(err, in)
	}
	if in.Group.UUID != uuid.Nil {
		groups = append(groups, in.Group.UUID)
	}
	groups, err = w.lockGroups(ctx, tx, groups)
	if err != nil {
		return none, translate(err, in)
	}
	port, found, err := db.Optional(w.q.LockClaimBackend(ctx, tx, of.BackendID))
	if err != nil {
		return none, translate(err, in)
	}
	if !found {
		return none, refuse(in, errcode.NotFound, notFound)
	}
	frontends, err := w.q.LockClaimFrontends(ctx, tx, of.BackendID)
	if err != nil {
		return none, translate(err, in)
	}
	// The groups are read again: one that is not locked would be locked after the frontends.
	now, err := w.q.ListClaimBackendGroups(ctx, tx, of.BackendID)
	if err != nil {
		return none, translate(err, in)
	}
	if slices.ContainsFunc(now, func(g uuid.UUID) bool { return !slices.Contains(groups, g) }) {
		return none, refuse(in, errcode.Conflict, "the ingress frontend changed, try again")
	}
	out := lockedBackend{backend: of.BackendID, port: port}
	for _, f := range frontends {
		if f.ID == frontend {
			out.frontend = f
		} else {
			out.others = append(out.others, f)
		}
	}
	switch {
	case out.frontend.ID == uuid.Nil:
		return none, refuse(in, errcode.NotFound, notFound)
	case out.frontend.State == stateReleasing:
		return none, refuse(in, errcode.Conflict, "the ingress frontend is being released")
	}
	return out, nil
}

// lockGroups locks each group of ids FOR SHARE in the order of the ids and returns them. One that
// does not exist is left to the check of its use.
func (w *Writer) lockGroups(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]uuid.UUID, error) {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	ids = slices.Compact(ids)
	for _, id := range ids {
		if _, _, err := db.Optional(w.q.LockClaimGroup(ctx, tx, id)); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// LockGroups locks each of the groups FOR SHARE in the order of their ids until the end of the
// transaction, for a caller that checks their use (Allowed) and writes after it: an unlink or a
// purge of one of them waits for the caller, and the check reads what an earlier one committed.
// A group that does not exist is left to the check of its use.
func (w *Writer) LockGroups(ctx context.Context, tx pgx.Tx, groups []entity.RuntimeID) error {
	ids := make([]uuid.UUID, len(groups))
	for i, g := range groups {
		ids[i] = g.UUID
	}
	if _, err := w.lockGroups(ctx, tx, ids); err != nil {
		return db.TranslateError(err, groups[0].Type, errcode.Read)
	}
	return nil
}

// DeleteFrontends removes the frontends of the target, releasing ones too, with their names,
// ports and logins. The backends and their ingresses, with the tokens, stay: DeleteIngresses
// removes them.
func (w *Writer) DeleteFrontends(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) error {
	claim := Input{Target: target, op: errcode.Purge}
	of := sqlgen.ListClaimTargetGroupsParams{EntityType: string(target.Type), EntityID: target.UUID}
	groups, err := w.q.ListClaimTargetGroups(ctx, tx, of)
	if err != nil {
		return translate(err, claim)
	}
	if _, err := w.lockGroups(ctx, tx, groups); err != nil {
		return translate(err, claim)
	}
	removed, err := w.q.DeleteClaimTargetFrontends(ctx, tx, sqlgen.DeleteClaimTargetFrontendsParams(of))
	if err != nil {
		return translate(err, claim)
	}
	return w.syncGateways(ctx, tx, gatewaySync{ingresses: removed})
}

// Targets judges the state of a session or a deployment.
type Targets interface {
	// Ended reports whether the session or the deployment in the state has ended.
	Ended(target entity.Type, state string) bool
}

// RemoveReleased removes a releasing frontend whose address is closed, with its names, ports
// and logins. The ingress of a backend left with no frontend stays with its tokens, unless its
// deletion is wanted or its session or deployment has ended: then it goes with them, and its
// purge is recorded with the actor of the context. A frontend that is gone or not releasing
// stays as it is.
//
// A deployment that lost a backend with the ingress has its other frontends made pending, as a
// write of one has to follow (appaddress.Address.Backends), and the call reports true: wake the deployment Machine
// after the commit.
func (w *Writer) RemoveReleased(ctx context.Context, tx pgx.Tx, frontend uuid.UUID, targets Targets) (bool, error) {
	claim := Input{op: errcode.Purge}
	of, found, err := db.Optional(w.q.GetClaimFrontendBackend(ctx, tx, frontend))
	if err != nil {
		return false, translate(err, claim)
	}
	if !found {
		return false, nil
	}
	claim.Target = entity.RuntimeID{Type: entity.Type(of.EntityType), UUID: of.EntityID}
	state, err := w.lockTarget(ctx, tx, claim.Target)
	if err != nil {
		return false, translate(err, claim)
	}
	groups, err := w.q.ListClaimBackendGroups(ctx, tx, of.BackendID)
	if err != nil {
		return false, translate(err, claim)
	}
	if _, err := w.lockGroups(ctx, tx, groups); err != nil {
		return false, translate(err, claim)
	}
	// The lock makes a create on the backend wait, so that it is not taken from under it.
	if _, _, err := db.Optional(w.q.LockClaimBackend(ctx, tx, of.BackendID)); err != nil {
		return false, translate(err, claim)
	}
	// Pend below updates the other frontends, which are locked with this one in the order of their
	// ids before it is deleted.
	target := sqlgen.LockClaimTargetFrontendsParams{EntityType: of.EntityType, EntityID: of.EntityID}
	if err := w.q.LockClaimTargetFrontends(ctx, tx, target); err != nil {
		return false, translate(err, claim)
	}
	from, err := w.q.DeleteReleasedClaimFrontend(ctx, tx, frontend)
	if err != nil {
		return false, translate(err, claim)
	}
	if len(from) == 0 {
		return false, nil
	}
	// The object registered for the frontend is gone once its address is closed.
	removed := entity.RuntimeID{Type: frontendType, UUID: frontend}
	if _, err := w.objects.PurgeTargets(ctx, tx, []entity.RuntimeID{removed}); err != nil {
		return false, err
	}
	empty, err := w.q.ListEmptyClaimBackendIngresses(ctx, tx, of.BackendID)
	if err != nil {
		return false, translate(err, claim)
	}
	ended := targets.Ended(claim.Target.Type, state)
	var gone []uuid.UUID
	for _, e := range empty {
		if e.Purged || ended {
			gone = append(gone, e.ID)
		}
	}
	if err := w.purgeIngresses(ctx, tx, gone); err != nil {
		return false, err
	}
	if err := recordPurged(ctx, tx, w.history, gone); err != nil {
		return false, err
	}
	if err := w.syncGateways(ctx, tx, gatewaySync{ingresses: from}); err != nil {
		return false, err
	}
	if len(gone) == 0 || claim.Target.Type != (entity.DeploymentKind{}).Type() {
		return false, nil
	}
	return true, w.Pend(ctx, tx, []uuid.UUID{of.EntityID})
}

// lockTarget locks the row of the session or the deployment FOR SHARE and returns its state,
// empty for one with no row.
func (w *Writer) lockTarget(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) (string, error) {
	lock := w.q.LockClaimDeployment
	if target.Type == (entity.SessionKind{}).Type() {
		lock = w.q.LockClaimSession
	}
	state, _, err := db.Optional(lock(ctx, tx, target.UUID))
	return state, err
}

// HasFrontends reports whether the target has a frontend, a releasing one included.
func (w *Writer) HasFrontends(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) (bool, error) {
	groups, err := w.q.ListClaimTargetGroups(ctx, tx, sqlgen.ListClaimTargetGroupsParams{
		EntityType: string(target.Type), EntityID: target.UUID,
	})
	if err != nil {
		return false, db.TranslateError(err, target.Type, errcode.Read)
	}
	return len(groups) > 0, nil
}

// ReleaseSessionFrontends gives back the addresses of the sessions that ended. A frontend with
// no external object registered for it in runtime_objects, under the target ingress_frontend and
// its id, is deleted with its names, ports and logins. A backend left with no frontend, one whose
// addresses were released before too, goes with its ingress and the tokens of the ingress. A registered one becomes releasing and keeps its address until it is
// removed outside; a releasing one stays as it is. The caller holds the row locks of the
// sessions, and the writer of an external object registers it under the same locks.
func (w *Writer) ReleaseSessionFrontends(ctx context.Context, tx pgx.Tx, sessions []entity.SessionID) error {
	ids := make([]uuid.UUID, len(sessions))
	for i, s := range sessions {
		ids[i] = s.UUID()
	}
	typ := entity.SessionKind{}.Type()
	groups, err := w.q.ListClaimSessionGroups(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	if _, err := w.lockGroups(ctx, tx, groups); err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	frontends, err := w.q.LockClaimSessionFrontends(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	removed, err := w.q.DeleteUnwrittenClaimFrontends(ctx, tx, frontends)
	if err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	if err := w.q.ReleaseClaimFrontends(ctx, tx, frontends); err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	empty, err := w.q.ListEmptyClaimSessionIngresses(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, typ, errcode.Update)
	}
	if err := w.purgeIngresses(ctx, tx, empty); err != nil {
		return err
	}
	return w.syncGateways(ctx, tx, gatewaySync{ingresses: removed})
}

// Frontend is a frontend of a target and its group.
type Frontend struct {
	ID    uuid.UUID
	Group uuid.UUID
}

// Frontends returns the frontends of the target that are not being released, in the order of
// their ids.
func (w *Writer) Frontends(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) ([]Frontend, error) {
	rows, err := w.q.ListClaimTargetFrontends(ctx, tx, sqlgen.ListClaimTargetFrontendsParams{
		EntityType: string(target.Type), EntityID: target.UUID,
	})
	if err != nil {
		return nil, db.TranslateError(err, target.Type, errcode.Read)
	}
	out := make([]Frontend, len(rows))
	for i, r := range rows {
		out[i] = Frontend{ID: r.ID, Group: r.IngressGatewayGroupID}
	}
	return out, nil
}

// Use is a group, and the domain and the project of a target that would use it.
type Use struct {
	Group   entity.RuntimeID
	Domain  uuid.UUID
	Project uuid.UUID
}

// Allowed reports whether the domain and the project both allow the group. It takes no lock, so
// Create still refuses one taken away after it.
func (w *Writer) Allowed(ctx context.Context, tx pgx.Tx, u Use) (bool, error) {
	ok, err := w.allowed(ctx, tx, sqlgen.CountClaimGroupHoldersParams{
		IngressGatewayGroupID: u.Group.UUID, DomainID: u.Domain, ProjectID: u.Project,
	})
	if err != nil {
		return false, db.TranslateError(err, u.Group.Type, errcode.Read)
	}
	return ok, nil
}
