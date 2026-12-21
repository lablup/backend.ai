package sessionstore_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// provision gives the user of the world the graph rows a create needs.
func (e *env) provision(t *testing.T) {
	t.Helper()
	user := entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: e.User}
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: e.Domain}
	if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, user, []entity.RuntimeID{domain})
	}); err != nil {
		t.Fatal(err)
	}
}

// createOfSize creates a session of size kernels that joins the network when it is not nil.
func (e *env) createOfSize(name string, size int32, network *entity.NetworkID) (session.Session, error) {
	image := entity.NewID[entity.ImageKind](e.Image)
	return e.store.Create(e.admin, session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name, ClusterSize: &size, NetworkID: network,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
		KernelGroup:     session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}},
	})
}

// networkOf returns the type of the network of the session, the network row it names (its state
// and its desired state) and whether its runtime object is registered.
type networkOf struct {
	networkType string
	rows        int
	state       string
	registered  bool
	owned       bool
}

func (e *env) networkOf(t *testing.T, id entity.SessionID) networkOf {
	t.Helper()
	var out networkOf
	if err := e.Pool.QueryRow(t.Context(), `SELECT network_type FROM sessions WHERE id = $1`, id.UUID()).Scan(&out.networkType); err != nil {
		t.Fatal(err)
	}
	rows, err := e.Pool.Query(t.Context(), `SELECT n.state, EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'network' AND o.external_id = n.id::text), COALESCE(n.owner_session_id = s.id, false)
		FROM sessions s JOIN networks n ON n.id = s.network_id WHERE s.id = $1`, id.UUID())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		out.rows++
		if err := rows.Scan(&out.state, &out.registered, &out.owned); err != nil {
			t.Fatal(err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// A volatile session of more than one kernel owns a network in the state creating, with its
// runtime object, so the worker makes the Service the kernels resolve each other through.
func TestCreateOfAVolatileClusterMakesTheNetworkOfTheSession(t *testing.T) {
	e := newEnvWithDriver(t, "kubernetes")
	e.provision(t)
	s, err := e.createOfSize("cluster", 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.networkOf(t, s.ID); got != (networkOf{networkType: "volatile", rows: 1, state: "creating", registered: true, owned: true}) {
		t.Errorf("network of the session = %+v, want one volatile network in creating with its runtime object", got)
	}
	if s.NetworkID == nil {
		t.Error("the session returned has no network")
	}
	var driver string
	if err := e.Pool.QueryRow(t.Context(), `SELECT driver FROM networks WHERE owner_session_id = $1`, s.ID).Scan(&driver); err != nil || driver != "kubernetes" {
		t.Errorf("driver of the network = %q, %v, want the driver of the resource group", driver, err)
	}
}

// A session of one kernel needs no network: its kernel has no one to resolve.
func TestCreateOfASingleKernelSessionMakesNoNetwork(t *testing.T) {
	e := newEnvWithDriver(t, "kubernetes")
	e.provision(t)
	s, err := e.createOfSize("single", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.networkOf(t, s.ID); got.networkType != "volatile" || got.rows != 0 {
		t.Errorf("network of the session = %+v, want volatile with no network", got)
	}
}

// A server with no network driver makes no network for the session, as before.
func TestCreateOfAClusterWithoutADriverMakesNoNetwork(t *testing.T) {
	e := newEnv(t)
	e.provision(t)
	s, err := e.createOfSize("cluster", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.networkOf(t, s.ID); got.networkType != "volatile" || got.rows != 0 {
		t.Errorf("network of the session = %+v, want volatile with no network", got)
	}
}

// A session that names a network keeps it, persistent, and makes no network of its own.
func TestCreateWithANetworkIDKeepsTheNetworkOfTheRequest(t *testing.T) {
	e := newEnvWithDriver(t, "kubernetes")
	e.provision(t)
	var id entity.NetworkID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO networks (name, driver, project_id, state, state_changed_at)
		VALUES ('shared', 'kubernetes', $1, 'ready', now()) RETURNING id`, e.Project).Scan(&id); err != nil {
		t.Fatal(err)
	}
	s, err := e.createOfSize("cluster", 2, &id)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.networkOf(t, s.ID); got.networkType != "persistent" || got.rows != 1 || got.owned {
		t.Errorf("network of the session = %+v, want persistent with the network of the request", got)
	}
	var n int
	if err := e.Pool.QueryRow(t.Context(), `SELECT count(*) FROM networks`).Scan(&n); err != nil || n != 1 {
		t.Errorf("networks = %d, %v, want only the one of the request", n, err)
	}
}

// A session cannot join the network another session owns, nor a network whose purge is
// requested.
func TestCreateRefusesToJoinAnOwnedNetworkOrOneBeingPurged(t *testing.T) {
	e := newEnvWithDriver(t, "kubernetes")
	e.provision(t)
	owner, err := e.createOfSize("owner", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if owner.NetworkID == nil {
		t.Fatal("the session has no network")
	}
	e.Exec(t, `UPDATE networks SET state = 'ready' WHERE id = @p1`, pgx.NamedArgs{"p1": owner.NetworkID.UUID()})
	_, err = e.createOfSize("joiner", 2, owner.NetworkID)
	wantKind(t, err, errcode.InvalidInput)

	var id entity.NetworkID
	if err := e.Pool.QueryRow(t.Context(), `INSERT INTO networks (name, driver, project_id, state, state_changed_at, desired_state)
		VALUES ('going', 'kubernetes', $1, 'ready', now(), 'purged') RETURNING id`, e.Project).Scan(&id); err != nil {
		t.Fatal(err)
	}
	_, err = e.createOfSize("late", 2, &id)
	wantKind(t, err, errcode.InvalidInput)
}

// A member of the project with no link to the resource group creates a session in it: the
// project and the domain are assigned, and the user needs no assignment of its own.
func TestCreateOfAMemberWithNoUserResourceGroupLinkSucceeds(t *testing.T) {
	e := newEnvWithDriver(t, "kubernetes")
	e.provision(t)
	var n int32
	e.Scan2(t, &n, `SELECT count(*) FROM user_resource_group_relations WHERE user_id = @p1`, pgx.NamedArgs{"p1": e.User})
	if n != 0 {
		t.Fatalf("%d user links, want none", n)
	}
	if _, err := e.createOfSize("member", 1, nil); err != nil {
		t.Fatalf("create of a member with no user link = %v, want success", err)
	}
}

// The owner of a create on behalf of another user must be a member of the project: a user of the
// domain who is not a member is refused.
func TestCreateOnBehalfOfAUserWhoIsNotAMemberIsRefused(t *testing.T) {
	e := newEnvWithDriver(t, "kubernetes")
	e.provision(t)
	owner := entity.NewID[entity.UserKind](e.NewUser(t))
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: e.Domain}
	if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, owner.Runtime(), []entity.RuntimeID{domain})
	}); err != nil {
		t.Fatal(err)
	}
	image := entity.NewID[entity.ImageKind](e.Image)
	name := "outsider"
	_, err := e.store.Create(e.admin, session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), UserID: &owner, Name: &name,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
		KernelGroup:     session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{slot("cpu", "1")}},
	})
	wantKind(t, err, errcode.InvalidInput)
}
