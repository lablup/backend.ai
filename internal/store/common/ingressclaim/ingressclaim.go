package ingressclaim

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/row"
	"github.com/lablup/backend.ai/internal/store/common/runtimeobject"
)

const (
	// defaultHTTPSPort is the port of an HTTP app that names none. Frontends share it.
	defaultHTTPSPort = 443
	// defaultNameAttempts is how many ids are tried for an assigned name. A name taken is one a
	// user chose that equals the new id.
	defaultNameAttempts = 3

	field = "ingress_frontend"
)

// Protocol is the protocol of an app, which selects the ports of the pool of the group.
type Protocol string

// The protocols.
const (
	ProtocolHTTP Protocol = "http"
	ProtocolTCP  Protocol = "tcp"
)

// PortEnforcement is what a create does when another frontend holds the port asked for. The zero
// value is PortStrict.
type PortEnforcement string

// The enforcements.
const (
	PortStrict    PortEnforcement = "strict"
	PortPreferred PortEnforcement = "preferred"
)

// Rules are the format rules of the backend and of the name and port of an address. Each
// returns the invalid input of a value that breaks its rule.
type Rules interface {
	CheckAppName(owner entity.Type, op errcode.Operation, name string) error
	CheckTargetPort(owner entity.Type, op errcode.Operation, port int) error
	CheckSubdomain(owner entity.Type, op errcode.Operation, name string) error
	// CheckHTTPSPort takes the HTTPS ports of the pool of the group.
	CheckHTTPSPort(owner entity.Type, op errcode.Operation, port int, pool []int) error
	// CheckTCPPort takes the TCP ports of the pool of the group.
	CheckTCPPort(owner entity.Type, op errcode.Operation, port int, pool []int) error
}

// Options are the tunable values of a Writer.
type Options struct {
	// NameAttempts is how many names a create assigns before it gives up. Zero is the default.
	NameAttempts int
}

// Writer creates ingress frontends and writes their ingresses. Build it once with New and share it.
type Writer struct {
	rules        Rules
	nameAttempts int
	q            *sqlgen.Queries
	graph        row.Graph
	history      *history.Writer
	// objects deletes what was registered for a removed frontend.
	objects *runtimeobject.Writer
	// defaults reads the default group of an ingress that names none.
	defaults *ingressuse.Writer
}

// New returns a Writer.
func New(rules Rules, o Options) (*Writer, error) {
	switch {
	case rules == nil:
		return nil, errors.New("ingress claim: Rules is required")
	case o.NameAttempts < 0:
		return nil, errors.New("ingress claim: NameAttempts is negative")
	}
	if o.NameAttempts == 0 {
		o.NameAttempts = defaultNameAttempts
	}
	return &Writer{rules: rules, nameAttempts: o.NameAttempts, q: sqlgen.New(), graph: row.NewGraph(), history: history.New(), objects: runtimeobject.New(), defaults: ingressuse.New()}, nil
}

// Input is the address to create.
type Input struct {
	// Target is the session or the deployment.
	Target entity.RuntimeID
	// AppName is the app of a session, and nil for a deployment.
	AppName *string
	// TargetPort is the port of a deployment. Nil is the first port of the revision.
	TargetPort *int
	// Group is the ingress gateway group.
	Group    entity.RuntimeID
	Protocol Protocol
	// Subdomain is the name. Nil assigns the id of the frontend without `-`.
	Subdomain *string
	// Port is the port of the address. Nil is 443 for HTTP and a free port of the pool for TCP.
	Port        *int
	Enforcement PortEnforcement
	// Path is the field path of this address in the request of the caller, `ingress_frontends[0]`.
	// A refusal of Create names it, or the field under it. Empty names the field alone.
	Path string
	// WholePath makes every refusal name Path itself, for a value that is not a field of the
	// request under it.
	WholePath bool
	// IngressID, when set, adds the address to that ingress: only its backend is taken, of
	// Target, AppName and TargetPort, and nothing is made. One that is not there is a conflict.
	// The request names no port, so a second frontend of the backend in the group names
	// `ingress_gateway_group_id`.
	IngressID uuid.UUID
	// Made, shared by the calls of one transaction, tells a later call that the transaction made
	// the ingress. Nil is for a transaction with one call.
	Made *NewIngresses

	// op is the operation the errors name. Empty is errcode.Create.
	op errcode.Operation
}

func (in Input) operation() errcode.Operation {
	if in.op == "" {
		return errcode.Create
	}
	return in.op
}

// NewIngresses holds the ingresses a transaction made with Create. The zero value holds none.
// A transaction that runs again starts with a new value.
type NewIngresses struct {
	ids []uuid.UUID
}

// made adds the ingress of a call that made it and reports whether the transaction made it.
func (n *NewIngresses) made(ingress uuid.UUID, now bool) bool {
	if n == nil {
		return now
	}
	if now {
		n.ids = append(n.ids, ingress)
	}
	return slices.Contains(n.ids, ingress)
}

// Create holds the name and port of the address and writes its frontend, pending and with no URL,
// and the backend with its ingress unless it is there. The ingress is created in the project and
// the user of the target. It returns the id of the frontend.
//
// A group the domain and the project of the target do not both allow, a value that breaks
// Rules and a TCP app in a group with no allowed client network are invalid input. A name or a
// strict port another frontend holds, a pool with no free port and a second frontend of the
// backend in the group are a conflict. The conflict of a name, a port or a target port given
// carries its entityext.FieldErrors, `subdomain`, `port` or `target_port`. With Path, the field
// is under it and every other refusal of the input carries Path.
func (w *Writer) Create(ctx context.Context, tx pgx.Tx, in Input) (uuid.UUID, error) {
	if err := w.checkInput(in); err != nil {
		return uuid.Nil, atPath(in, err)
	}
	if err := w.lockSession(ctx, tx, in); err != nil {
		return uuid.Nil, err
	}
	// After the target and before the ingress gateway groups: a change of the execution
	// environment of the resource group counts the frontends under this lock.
	if err := w.q.LockClaimTargetResourceGroup(ctx, tx, in.Target.UUID); err != nil {
		return uuid.Nil, db.TranslateError(err, in.Target.Type, errcode.Create)
	}
	pool, err := w.lockGroup(ctx, tx, in)
	if err != nil {
		return uuid.Nil, err
	}
	port, err := w.wantedPort(in, pool)
	if err != nil {
		return uuid.Nil, atPath(in, err)
	}
	backend, created, err := w.backend(ctx, tx, in)
	if err != nil {
		return uuid.Nil, err
	}
	frontend, err := w.claimName(ctx, tx, newFrontend{in: in, backend: backend, port: port})
	if err != nil {
		return uuid.Nil, err
	}
	if err := w.claimPort(ctx, tx, portClaim{in: in, frontend: frontend.ID, port: port, pool: pool}); err != nil {
		return uuid.Nil, err
	}
	if err := w.syncGateways(ctx, tx, gatewaySync{ingresses: []uuid.UUID{frontend.IngressID}, created: in.Made.made(frontend.IngressID, created)}); err != nil {
		return uuid.Nil, err
	}
	return frontend.ID, nil
}

// lockSession locks a session target and refuses one that has ended: the end of a session
// releases its frontends, so none is made after it.
func (w *Writer) lockSession(ctx context.Context, tx pgx.Tx, in Input) error {
	if in.Target.Type != (entity.SessionKind{}).Type() {
		return nil
	}
	state, err := w.q.LockClaimSession(ctx, tx, in.Target.UUID)
	if err != nil {
		return db.TranslateError(err, in.Target.Type, errcode.Create)
	}
	if state == sessionTerminated || state == sessionCancelled {
		return refuse(in, errcode.Conflict, "the session has ended")
	}
	return nil
}

// checkInput is what needs no row.
func (w *Writer) checkInput(in Input) error {
	owner := in.Target.Type
	if owner != (entity.SessionKind{}).Type() && owner != (entity.DeploymentKind{}).Type() {
		return refuse(in, errcode.InvalidInput, "the target is not a session or a deployment")
	}
	switch in.Enforcement {
	case "", PortStrict, PortPreferred:
	default:
		return refuse(in, errcode.InvalidInput, "unknown port enforcement")
	}
	if in.AppName != nil {
		if err := w.rules.CheckAppName(owner, in.operation(), *in.AppName); err != nil {
			return err
		}
	}
	if in.TargetPort != nil {
		if err := w.rules.CheckTargetPort(owner, in.operation(), *in.TargetPort); err != nil {
			return err
		}
	}
	if in.Subdomain == nil {
		return nil
	}
	return w.rules.CheckSubdomain(owner, in.operation(), *in.Subdomain)
}

// lockGroup locks the group, checks that the target may use it for the protocol and returns the
// ports of its pool for the protocol.
func (w *Writer) lockGroup(ctx context.Context, tx pgx.Tx, in Input) ([]int32, error) {
	scopes, err := w.targetScopes(ctx, tx, in.Target)
	if err != nil {
		return nil, err
	}
	const notAllowed = "the domain and the project of the target do not both allow the ingress gateway group"
	group, found, err := db.Optional(w.q.LockClaimGroup(ctx, tx, in.Group.UUID))
	if err != nil {
		return nil, translate(err, in)
	}
	if !found {
		return nil, refuse(in, errcode.InvalidInput, notAllowed)
	}
	allowed, err := w.allowed(ctx, tx, sqlgen.CountClaimGroupHoldersParams{
		IngressGatewayGroupID: in.Group.UUID, DomainID: scopes.DomainID, ProjectID: scopes.ProjectID,
	})
	if err != nil {
		return nil, translate(err, in)
	}
	if !allowed {
		return nil, refuse(in, errcode.InvalidInput, notAllowed)
	}
	switch in.Protocol {
	case ProtocolHTTP:
		return group.HttpsPorts, nil
	case ProtocolTCP:
		if !group.RestrictsClients {
			return nil, refuse(in, errcode.InvalidInput, "the ingress gateway group has no allowed client IPs, which a TCP app needs")
		}
		return group.TcpPorts, nil
	}
	return nil, refuse(in, errcode.InvalidInput, "unknown protocol")
}

// groupHolders is the relations of a group a domain and a project that both allow it have.
const groupHolders = 2

// allowed reports whether the domain and the project both have the group.
func (w *Writer) allowed(ctx context.Context, tx pgx.Tx, p sqlgen.CountClaimGroupHoldersParams) (bool, error) {
	holders, err := w.q.CountClaimGroupHolders(ctx, tx, p)
	return holders == groupHolders, err
}

// targetScopes returns the domain and the project of the target.
func (w *Writer) targetScopes(ctx context.Context, tx pgx.Tx, target entity.RuntimeID) (sqlgen.GetDeploymentTargetScopesRow, error) {
	var (
		scopes sqlgen.GetDeploymentTargetScopesRow
		err    error
	)
	if target.Type == (entity.SessionKind{}).Type() {
		var row sqlgen.GetSessionTargetScopesRow
		row, err = w.q.GetSessionTargetScopes(ctx, tx, target.UUID)
		scopes = sqlgen.GetDeploymentTargetScopesRow(row)
	} else {
		scopes, err = w.q.GetDeploymentTargetScopes(ctx, tx, target.UUID)
	}
	if err != nil {
		return sqlgen.GetDeploymentTargetScopesRow{}, db.TranslateError(err, target.Type, errcode.Create)
	}
	return scopes, nil
}

// wantedPort is the port the input asks for, checked against the pool, and 0 when any free one
// does.
func (w *Writer) wantedPort(in Input, pool []int32) (int32, error) {
	ports := make([]int, len(pool))
	for i, p := range pool {
		ports[i] = int(p)
	}
	check, port := w.rules.CheckTCPPort, 0
	if in.Protocol == ProtocolHTTP {
		check, port = w.rules.CheckHTTPSPort, defaultHTTPSPort
	}
	if in.Port != nil {
		port = *in.Port
	} else if in.Protocol == ProtocolTCP {
		return 0, nil
	}
	if err := check(in.Target.Type, errcode.Create, port, ports); err != nil {
		return 0, err
	}
	return int32(port), nil
}

// backend returns the backend of the target, app and target port, locked. One that is not there
// is made with its ingress, and the call then reports true.
func (w *Writer) backend(ctx context.Context, tx pgx.Tx, in Input) (uuid.UUID, bool, error) {
	p := sqlgen.UpsertClaimBackendParams{EntityType: string(in.Target.Type), EntityID: in.Target.UUID}
	if in.AppName != nil {
		p.AppName = pgtype.Text{String: *in.AppName, Valid: true}
	}
	if in.TargetPort != nil {
		p.Port = pgtype.Int4{Int32: int32(*in.TargetPort), Valid: true}
	}
	if in.IngressID != uuid.Nil {
		id, err := w.backendOfIngress(ctx, tx, in, p)
		return id, false, err
	}
	there, found, err := db.Optional(w.q.LockClaimTargetBackend(ctx, tx, sqlgen.LockClaimTargetBackendParams{
		EntityType: p.EntityType, EntityID: p.EntityID, AppName: p.AppName, Port: p.Port,
	}))
	if err != nil {
		return uuid.Nil, false, translate(err, in)
	}
	if found {
		return there, false, nil
	}
	ingress, err := w.createIngress(ctx, tx, in)
	if err != nil {
		return uuid.Nil, false, err
	}
	p.IngressID = ingress
	got, err := w.q.UpsertClaimBackend(ctx, tx, p)
	if err != nil {
		return uuid.Nil, false, translate(err, in)
	}
	// Another create made the backend first: it has an ingress of its own.
	if got.IngressID != ingress {
		if err := w.purgeIngresses(ctx, tx, []uuid.UUID{ingress}); err != nil {
			return uuid.Nil, false, err
		}
	}
	return got.ID, got.IngressID == ingress, nil
}

// backendOfIngress returns the backend of in.IngressID, locked, when it is the one of p.
func (w *Writer) backendOfIngress(ctx context.Context, tx pgx.Tx, in Input, p sqlgen.UpsertClaimBackendParams) (uuid.UUID, error) {
	id, found, err := db.Optional(w.q.LockClaimIngressBackend(ctx, tx, sqlgen.LockClaimIngressBackendParams{
		IngressID: in.IngressID, EntityType: p.EntityType, EntityID: p.EntityID, AppName: p.AppName, Port: p.Port,
	}))
	if err != nil {
		return uuid.Nil, translate(err, in)
	}
	if !found {
		return uuid.Nil, refuse(in, errcode.Conflict, "the ingress has no backend of the port")
	}
	return id, nil
}

// newFrontend is the frontend to insert. port is 0 until a free one is picked.
type newFrontend struct {
	in      Input
	backend uuid.UUID
	port    int32
}

// claimName inserts the frontend and holds its name in the group. The row of the name refers to
// the frontend, so the frontend goes first; one whose assigned name is taken is deleted and
// inserted again under another id.
func (w *Writer) claimName(ctx context.Context, tx pgx.Tx, f newFrontend) (sqlgen.InsertClaimFrontendRow, error) {
	var none sqlgen.InsertClaimFrontendRow
	p := sqlgen.InsertClaimFrontendParams{IngressBackendID: f.backend, IngressGatewayGroupID: f.in.Group.UUID, Port: f.port}
	if f.in.Subdomain != nil {
		p.Subdomain = pgtype.Text{String: *f.in.Subdomain, Valid: true}
	}
	for range w.nameAttempts {
		row, err := w.q.InsertClaimFrontend(ctx, tx, p)
		if db.UniqueViolated(err) {
			const msg = "the app already has an address in the ingress gateway group"
			if f.in.IngressID != uuid.Nil {
				return none, inUse(f.in, "ingress_gateway_group_id", msg)
			}
			if f.in.TargetPort != nil {
				return none, inUse(f.in, "target_port", msg)
			}
			return none, refuse(f.in, errcode.Conflict, msg)
		}
		if err != nil {
			return none, translate(err, f.in)
		}
		held, err := w.q.InsertSubdomainClaim(ctx, tx, sqlgen.InsertSubdomainClaimParams{
			IngressGatewayGroupID: f.in.Group.UUID, Subdomain: row.Subdomain, IngressFrontendID: row.ID,
		})
		if err != nil {
			return none, translate(err, f.in)
		}
		if held > 0 {
			return row, nil
		}
		if f.in.Subdomain != nil {
			return none, inUse(f.in, "subdomain", "the name is in use in the ingress gateway group")
		}
		if err := w.q.DeleteClaimFrontend(ctx, tx, row.ID); err != nil {
			return none, translate(err, f.in)
		}
	}
	return none, refuse(f.in, errcode.Conflict, "no free name was found")
}

// portClaim is the port to hold for a frontend. port is 0 when any free one does.
type portClaim struct {
	in       Input
	frontend uuid.UUID
	port     int32
	pool     []int32
}

// claimPort holds the port of the frontend. A free port another create holds first is passed
// over for the next one.
func (w *Writer) claimPort(ctx context.Context, tx pgx.Tx, c portClaim) error {
	if c.port != 0 {
		held, err := w.holdPort(ctx, tx, c)
		if err != nil || held {
			return err
		}
		if c.in.Enforcement != PortPreferred {
			return inUse(c.in, "port", "the port is in use in the ingress gateway group")
		}
	}
	port, err := w.freePort(ctx, tx, c)
	if err != nil {
		return err
	}
	if err := w.q.SetClaimFrontendPort(ctx, tx, sqlgen.SetClaimFrontendPortParams{ID: c.frontend, Port: port}); err != nil {
		return translate(err, c.in)
	}
	return nil
}

// freePort holds the lowest free port of the pool for the frontend and returns it.
func (w *Writer) freePort(ctx context.Context, tx pgx.Tx, c portClaim) (int32, error) {
	after := int32(0)
	for {
		port, found, err := db.Optional(w.q.NextFreePort(ctx, tx, sqlgen.NextFreePortParams{
			Pool: c.pool, After: after, IngressGatewayGroupID: c.in.Group.UUID,
		}))
		if err != nil {
			return 0, translate(err, c.in)
		}
		if !found {
			return 0, refuse(c.in, errcode.Conflict, "the ingress gateway group has no free port")
		}
		next := c
		next.port, after = port, port
		held, err := w.holdPort(ctx, tx, next)
		if err != nil || held {
			return port, err
		}
	}
}

func (w *Writer) holdPort(ctx context.Context, tx pgx.Tx, c portClaim) (bool, error) {
	n, err := w.q.InsertPortClaim(ctx, tx, sqlgen.InsertPortClaimParams{
		IngressGatewayGroupID: c.in.Group.UUID, Port: c.port, IngressFrontendID: c.frontend,
	})
	if err != nil {
		return false, translate(err, c.in)
	}
	return n > 0, nil
}

func refuse(in Input, kind errcode.Kind, msg string) error {
	return atPath(in, errcode.NewField(in.Target.Type, field, in.operation(), kind).WithMsg(msg))
}

// atPath names in.Path on a refusal of the input. An error of the database takes no field.
func atPath(in Input, err error) error {
	if in.Path == "" {
		return err
	}
	return errors.Join(err, entityext.FieldErrors{{Path: in.Path, Rule: "refused", Msg: "the address is refused"}})
}

// inUse is the conflict of a value of the input another frontend holds, with the field of it.
func inUse(in Input, path, msg string) error {
	switch {
	case in.WholePath:
		path = in.Path
	case in.Path != "":
		path = in.Path + "." + path
	}
	return errcode.NewField(in.Target.Type, field, in.operation(), errcode.Conflict).WithMsg(msg).
		Wrap(entityext.FieldErrors{{Path: path, Rule: "in_use", Msg: msg}})
}

func translate(err error, in Input) error {
	return db.TranslateError(err, in.Target.Type, in.operation())
}
