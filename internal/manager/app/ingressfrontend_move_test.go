package app_test

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
)

const moveMutation = `mutation($id: UUID!, $input: MoveIngressFrontendInput!) { moveIngressFrontend(id: $id, input: $input) { fieldId state url ingressGatewayGroupId subdomain port } }`

func (f ingressFrontendFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.pool.Exec(f.t.Context(), sql, args...)
	require.NoError(f.t, err, sql)
}

// allowGroup gives the group a pool and lets the domain and the projects of both deployments use it.
func (f ingressFrontendFixture) allowGroup(group uuid.UUID) {
	f.t.Helper()
	f.exec(`UPDATE ingress_gateway_groups SET https_ports = '{8443,8444,8445,8446}' WHERE id = $1`, group)
	f.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT $1::uuid, s.type, s.id FROM deployments d
		CROSS JOIN LATERAL (VALUES ('domain', d.domain_id), ('project', d.project_id)) AS s(type, id)
		WHERE d.id = ANY($2::uuid[])
		ON CONFLICT DO NOTHING`, group, []uuid.UUID{f.mine.UUID, f.theirs.UUID})
}

// allowMoves lets web and vpn be used with one pool. The failed frontend of the fixture holds 8443
// in vpn.
func (f ingressFrontendFixture) allowMoves() {
	f.t.Helper()
	f.allowWeb()
	f.allowGroup(f.web)
	f.allowGroup(f.vpn)
}

// addressed makes an address of an ingress of the port in web, applied with the URL of its name.
func (f ingressFrontendFixture) addressed(ingressID uuid.UUID, name string, port int) string {
	f.t.Helper()
	made := f.create("admin", ingressID, map[string]any{"ingress_gateway_group_id": f.web, "subdomain": name, "port": port})
	wantStatus(f.t, "create", made, http.StatusCreated)
	id := made.body["id"].(string)
	f.exec(`UPDATE ingress_frontends SET state = 'applied', url = $2 WHERE id = $1`, id, "https://"+name+".web.example.com")
	return id
}

func (f ingressFrontendFixture) move(token, id string, input map[string]any) reply {
	f.t.Helper()
	body, err := json.Marshal(input)
	require.NoError(f.t, err)
	return as(f.t, token).do(http.MethodPost, f.base+"/v2/ingress-frontends/"+id+"/move", string(body))
}

func (f ingressFrontendFixture) moveGQL(token, id string, input map[string]any) reply {
	f.t.Helper()
	return f.gql(token, moveMutation, map[string]any{"id": id, "input": input})
}

// claims is the address of every frontend with the names and ports held.
func (f ingressFrontendFixture) claims() string {
	f.t.Helper()
	var out string
	require.NoError(f.t, f.pool.QueryRow(f.t.Context(), `SELECT concat_ws('/',
		(SELECT string_agg(concat_ws(',', id, ingress_gateway_group_id, subdomain, port, state, url, previous_ingress_gateway_group_id, previous_subdomain, previous_port), ';' ORDER BY id) FROM ingress_frontends),
		(SELECT string_agg(concat_ws(',', ingress_gateway_group_id, subdomain, ingress_frontend_id), ';' ORDER BY ingress_gateway_group_id, subdomain) FROM ingress_frontend_subdomains),
		(SELECT string_agg(concat_ws(',', ingress_gateway_group_id, port, ingress_frontend_id), ';' ORDER BY ingress_gateway_group_id, port, ingress_frontend_id) FROM ingress_frontend_ports))`).Scan(&out))
	return out
}

func (f ingressFrontendFixture) previousGroup(id string) uuid.UUID {
	f.t.Helper()
	return ingressFrontendRows{t: f.t, pool: f.pool}.scan(`SELECT coalesce(previous_ingress_gateway_group_id, $2) FROM ingress_frontends WHERE id = $1`, id, uuid.Nil)
}

func TestServerMovesAnIngressFrontendAndKeepsThePreviousAddress(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowMoves()
	f.serve(f.mine.UUID, 7000, 9000, 9001)
	byREST := f.addressed(f.ingress(f.mine, new(9000)), "r", 8445)
	byGQL := f.addressed(f.ingress(f.mine, new(9001)), "g", 8446)

	moved := f.move("admin", byREST, map[string]any{"ingress_gateway_group_id": f.vpn})
	wantStatus(t, "move", moved, http.StatusOK)
	require.Equal(t, byREST, moved.body["id"])
	require.Equal(t, "pending", moved.body["state"])
	require.Equal(t, "authenticated", moved.body["ingress_gateway_group_purpose"])
	require.Equal(t, "r", moved.body["subdomain"])
	require.EqualValues(t, 8445, moved.body["port"])
	require.Equal(t, "https://r.web.example.com", moved.body["url"])
	read := as(t, "admin").do(http.MethodGet, f.base+"/v2/ingress-frontends/"+byREST, "")
	wantStatus(t, "read", read, http.StatusOK)
	require.Equal(t, "pending", read.body["state"])
	require.Equal(t, "r:8445", f.previous(byREST))
	require.Equal(t, f.web, f.previousGroup(byREST))

	gql := f.moveGQL("admin", byGQL, map[string]any{"ingressGatewayGroupId": f.vpn})
	require.Nil(t, gql.body["errors"], "%v", gql.body)
	got := gql.body["data"].(map[string]any)["moveIngressFrontend"].(map[string]any)
	require.Equal(t, byGQL, got["fieldId"])
	require.Equal(t, "PENDING", got["state"])
	require.Equal(t, f.vpn.String(), got["ingressGatewayGroupId"])
	require.Equal(t, "https://g.web.example.com", got["url"])
	require.Equal(t, "g:8446", f.previous(byGQL))
	require.Equal(t, f.web, f.previousGroup(byGQL))

	// A second move keeps the first address, and a move back to it clears it.
	lan := f.lan()
	wantStatus(t, "a second move", f.move("admin", byREST, map[string]any{"ingress_gateway_group_id": lan, "subdomain": "r2"}), http.StatusOK)
	require.Equal(t, "r:8445", f.previous(byREST))
	require.Equal(t, f.web, f.previousGroup(byREST))
	wantStatus(t, "back to the first address", f.move("admin", byREST, map[string]any{"ingress_gateway_group_id": f.web, "subdomain": "r"}), http.StatusOK)
	require.Empty(t, f.previous(byREST))
	require.Equal(t, uuid.Nil, f.previousGroup(byREST))
}

// lan makes another allowed authenticated group.
func (f ingressFrontendFixture) lan() uuid.UUID {
	f.t.Helper()
	id := ingressFrontendRows{t: f.t, pool: f.pool}.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ('lan', 'authenticated', 'internal', 'lan.example.com') RETURNING id`)
	f.allowGroup(id)
	return id
}

func TestServerRefusesAMoveOfAnIngressFrontendToAGroupNotAllowed(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.mine.UUID, 7000, 9000)
	id := f.addressed(f.ingress(f.mine, new(9000)), "r", 8443)
	before := f.claims()

	wantStatus(t, "REST", f.move("admin", id, map[string]any{"ingress_gateway_group_id": f.vpn}), http.StatusBadRequest)
	gql := f.moveGQL("admin", id, map[string]any{"ingressGatewayGroupId": f.vpn})
	require.Equal(t, "deployment-ingress-frontend_update_bad-request", gqlExtensions(t, gql)["code"])
	require.Equal(t, before, f.claims())
}

func TestServerRefusesAMoveToTheGroupOfAnotherFrontendOfTheIngress(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowMoves()
	f.serve(f.mine.UUID, 7000, 9000)
	ingressID := f.ingress(f.mine, new(9000))
	id := f.addressed(ingressID, "r", 8445)
	wantStatus(t, "create", f.create("admin", ingressID, map[string]any{"ingress_gateway_group_id": f.vpn, "subdomain": "s", "port": 8444}), http.StatusCreated)
	before := f.claims()

	rest := f.move("admin", id, map[string]any{"ingress_gateway_group_id": f.vpn})
	wantStatus(t, "REST", rest, http.StatusConflict)
	require.Equal(t, []string{"ingress_gateway_group_id"}, fieldsInUse(t, rest.body["data"].(map[string]any)["errors"]))
	gql := f.moveGQL("admin", id, map[string]any{"ingressGatewayGroupId": f.vpn})
	require.Contains(t, gqlExtensions(t, gql)["code"], "conflict", "%v", gql.body)
	require.Equal(t, []string{"ingressGatewayGroupId"}, fieldsInUse(t, gqlExtensions(t, gql)["errors"]))
	require.Equal(t, before, f.claims())
}

// The refusals of a move leave the addresses and the names and ports held as they are.
func TestServerRefusesMovesOfIngressFrontends(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowMoves()
	f.serve(f.mine.UUID, 7000, 9000, 9001)
	f.serve(f.theirs.UUID, 9000)
	id := f.addressed(f.ingress(f.mine, new(9000)), "r", 8445)
	other := f.ingress(f.theirs, new(9000))
	wantStatus(t, "the holder", f.create("admin", other, map[string]any{"ingress_gateway_group_id": f.vpn, "subdomain": "taken", "port": 8444}), http.StatusCreated)
	before := f.claims()
	to := func(more map[string]any) map[string]any {
		out := map[string]any{"ingress_gateway_group_id": f.vpn}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	refuse := func(what, frontend string, input map[string]any, status int) reply {
		r := f.move("admin", frontend, input)
		wantStatus(t, what, r, status)
		require.Equal(t, before, f.claims(), what)
		return r
	}

	refuse("the same group", id, map[string]any{"ingress_gateway_group_id": f.web}, http.StatusConflict)
	gql := f.moveGQL("admin", id, map[string]any{"ingressGatewayGroupId": f.web})
	require.Contains(t, gqlExtensions(t, gql)["code"], "conflict", "%v", gql.body)
	name := refuse("a name in use", id, to(map[string]any{"subdomain": "taken"}), http.StatusConflict)
	require.Equal(t, []string{"subdomain"}, fieldsInUse(t, name.body["data"].(map[string]any)["errors"]))
	port := refuse("a strict port in use", id, to(map[string]any{"port": 8444}), http.StatusConflict)
	require.Equal(t, []string{"port"}, fieldsInUse(t, port.body["data"].(map[string]any)["errors"]))
	refuse("a port outside the pool", id, to(map[string]any{"port": 9443}), http.StatusBadRequest)
	f.exec(`UPDATE sessions SET desired_state = 'terminated' WHERE id = $1`, f.session.UUID)
	refuse("a session being terminated", f.ofSession, map[string]any{"ingress_gateway_group_id": f.web}, http.StatusConflict)

	rows := ingressFrontendRows{t: t, pool: f.pool}
	ingressID := rows.scan(`SELECT ingress_id FROM ingress_frontends WHERE id = $1`, id)
	f.exec(`UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, ingressID)
	refuse("an ingress being deleted", id, to(nil), http.StatusConflict)
	f.exec(`UPDATE ingresses SET desired_state = NULL WHERE id = $1`, ingressID)
	f.exec(`UPDATE deployments SET desired_state = 'terminated' WHERE id = $1`, f.mine.UUID)
	refuse("a terminating deployment", id, to(nil), http.StatusConflict)
	f.exec(`UPDATE deployments SET desired_state = 'ready' WHERE id = $1`, f.mine.UUID)

	preferred := f.move("admin", id, to(map[string]any{"port": 8444, "port_enforcement": "preferred"}))
	wantStatus(t, "a preferred port in use", preferred, http.StatusOK)
	require.EqualValues(t, 8445, preferred.body["port"])
	wantStatus(t, "purge", f.purge("admin", id), http.StatusAccepted)
	before = f.claims()
	refuse("a releasing one", id, map[string]any{"ingress_gateway_group_id": f.web}, http.StatusConflict)
}

// An existing token of the ingress opens the new address, before and after the worker applies it
// and closes the previous one.
func TestServerAcceptsAnExistingTokenAtTheNewAddressOfAMovedIngressFrontend(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowMoves()
	f.serve(f.mine.UUID, 7000, 9000, 9001)
	byREST := f.addressed(f.ingress(f.mine, new(9000)), "r", 8445)
	byGQL := f.addressed(f.ingress(f.mine, new(9001)), "g", 8446)
	const component = "component-token-of-vpn"
	rows := ingressFrontendRows{t: t, pool: f.pool}
	environment := rows.scan(`INSERT INTO execution_environments (name, kind) VALUES ('env', 'fake') RETURNING id`)
	gateway := rows.scan(`INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind) VALUES ($1, $2, 'fake') RETURNING id`, f.vpn, environment)
	hash := sha256.Sum256([]byte(component))
	f.exec(`INSERT INTO ingress_component_tokens (ingress_gateway_id, token_hash) VALUES ($1, $2)`, gateway, hash[:])
	token := func(frontend string) string {
		id, secret := uuid.Must(uuid.NewV7()), "secret-"+uuid.Must(uuid.NewV7()).String()
		hash := sha256.Sum256([]byte(secret))
		f.exec(`INSERT INTO ingress_access_tokens (id, ingress_id, token_hash, expires_at)
			VALUES ($1, (SELECT ingress_id FROM ingress_frontends WHERE id = $2), $3, now() + interval '1 hour')`, id, frontend, hash[:])
		return "Bearer " + id.String() + "." + secret
	}
	ofREST, ofGQL := token(byREST), token(byGQL)

	wantStatus(t, "REST", f.move("admin", byREST, map[string]any{"ingress_gateway_group_id": f.vpn}), http.StatusOK)
	gql := f.moveGQL("admin", byGQL, map[string]any{"ingressGatewayGroupId": f.vpn})
	require.Nil(t, gql.body["errors"], "%v", gql.body)

	writer, err := ingressclaim.New(ingressfrontend.Rules{}, ingressclaim.Options{})
	require.NoError(t, err)
	for _, c := range []struct{ frontend, host, token string }{
		{byREST, "r.vpn.example.com:8445", ofREST}, {byGQL, "g.vpn.example.com:8446", ofGQL},
	} {
		// What the worker records once the address is written.
		require.NoError(t, pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `UPDATE ingress_frontends SET state = 'applied' WHERE id = $1`, c.frontend); err != nil {
				return err
			}
			return writer.ClosePrevious(t.Context(), tx, uuid.MustParse(c.frontend))
		}))
		got := sendAppRequest(t, strings.TrimSuffix(f.base, app.APIPrefix), appRequest{host: c.host, path: "/", component: component, authorization: []string{c.token}})
		require.Equal(t, http.StatusOK, got.status, c.host)
	}
}

// Of two addresses of an ingress moved to one group at once, one is moved.
func TestConcurrentMovesOfIngressFrontendsToOneGroupTakeOne(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowMoves()
	lan := f.lan()
	f.serve(f.mine.UUID, 7000, 9000)
	ingressID := f.ingress(f.mine, new(9000))
	first := f.addressed(ingressID, "r", 8445)
	made := f.create("admin", ingressID, map[string]any{"ingress_gateway_group_id": lan, "subdomain": "s", "port": 8445})
	wantStatus(t, "create", made, http.StatusCreated)

	got := make(chan int, 2)
	for _, id := range []string{first, made.body["id"].(string)} {
		go func() { got <- f.move("admin", id, map[string]any{"ingress_gateway_group_id": f.vpn}).status }()
	}
	require.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, []int{<-got, <-got})
}

func TestAMoveOfAnIngressFrontendAndAWriteOfTheDeploymentDoNotDeadlock(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowMoves()
	f.changeDuringAWrite("move", func() reply {
		return f.move("admin", f.pending, map[string]any{"ingress_gateway_group_id": f.vpn})
	}, http.StatusOK)
}
