package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// gatewayOf makes the ingress gateway of the group and returns the name of its Gateway.
func (a *addressed) gatewayOf(group uuid.UUID) (uuid.UUID, string) {
	id := a.ingressGateway(group)
	return id, a.text(`SELECT gateway_name FROM ingress_gateways WHERE id = $1`, id)
}

func (a *addressed) group(purpose, domain string) uuid.UUID {
	return a.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ($1, $2, 'external', NULLIF($3, '')) RETURNING id`, "g"+tail(), purpose, domain)
}

func (a *addressed) claim(frontend uuid.UUID) {
	a.exec(`INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
		SELECT ingress_gateway_group_id, subdomain, id FROM ingress_frontends WHERE id = $1 ON CONFLICT DO NOTHING`, frontend)
	a.exec(`INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id)
		SELECT ingress_gateway_group_id, port, id FROM ingress_frontends WHERE id = $1 ON CONFLICT DO NOTHING`, frontend)
}

// move moves the frontend as a change of its group or name does: the first address stays as the
// previous one.
func (a *addressed) move(frontend, group uuid.UUID, name string) {
	a.claim(frontend)
	a.exec(`UPDATE ingress_frontends SET
		previous_ingress_gateway_group_id = COALESCE(previous_ingress_gateway_group_id, ingress_gateway_group_id),
		previous_subdomain = COALESCE(previous_subdomain, subdomain), previous_port = COALESCE(previous_port, port),
		ingress_gateway_group_id = $2, subdomain = $3, state = 'pending', failure_reason = NULL
		WHERE id = $1`, frontend, group, name)
	a.claim(frontend)
}

func (a *addressed) previousRoute(frontend uuid.UUID) (appaddress.Address, bool) {
	return a.env.AppAddress.PreviousAddress(entity.NewFieldID[ingressfrontend.Kind](frontend))
}

// wantRoutes checks the hostnames of the route of the frontend and of the route of its previous
// address, empty for none.
func (a *addressed) wantRoutes(frontend uuid.UUID, current, previous string) {
	a.t.Helper()
	now, _ := a.written(frontend)
	old, _ := a.previousRoute(frontend)
	if now.Hostname != current || old.Hostname != previous {
		a.t.Fatalf("routes = %q, %q, want %q, %q", now.Hostname, old.Hostname, current, previous)
	}
}

// wantPrevious checks whether the frontend still holds a previous address, with its name.
func (a *addressed) wantPrevious(frontend uuid.UUID, held bool) {
	a.t.Helper()
	got := a.text(`SELECT concat_ws('|', previous_subdomain IS NOT NULL,
		(SELECT count(*) FROM ingress_frontend_subdomains s WHERE s.ingress_frontend_id = f.id))
		FROM ingress_frontends f WHERE f.id = $1`, frontend)
	want := "f|1"
	if held {
		want = "t|2"
	}
	if got != want {
		a.t.Fatalf("previous address, names = %s, want %s", got, want)
	}
}

// served makes a frontend with the name old that is applied.
func (a *addressed) served(purpose, domain string) (uuid.UUID, uuid.UUID) {
	frontend, group := a.publish(purpose, domain)
	ingressGateway := a.ingressGateway(group)
	if purpose == "authenticated" {
		a.extAuthz(ingressGateway, "applied")
	}
	a.exec(`UPDATE ingress_frontends SET subdomain = 'old' WHERE id = $1`, frontend)
	a.claim(frontend)
	a.pass()
	a.wantAddress(frontend, "applied", "https://old."+domain, "")
	return frontend, group
}

func TestThePreviousAddressStaysUntilTheNewOneIsApplied(t *testing.T) {
	a := newAddressed(t)
	frontend, group := a.served("public", "s.example.com")
	// The frontend of another deployment.
	moved := a.dep
	a.dep = a.newDeployed(deployment.StrategyRolling, `{}`, 1).id
	other, otherGroup := a.publish("public", "t.example.com")
	a.ingressGateway(otherGroup)
	a.dep = moved
	a.pass()
	kept, _ := a.written(other)
	const url = "https://old.s.example.com"

	a.accept = false
	a.move(frontend, group, "new")
	a.pass()
	a.wantAddress(frontend, "pending", url, "not accepted yet")
	a.wantRoutes(frontend, "new.s.example.com", "old.s.example.com")
	a.wantPrevious(frontend, true)

	if err := a.env.AppAddress.SetStatus(entity.NewFieldID[ingressfrontend.Kind](frontend),
		appaddress.Status{State: appaddress.StateRefused, Reason: "NotAllowedByListeners"}); err != nil {
		t.Fatal(err)
	}
	a.pend(frontend)
	a.pass()
	a.wantAddress(frontend, "failed", url, "the cluster refused the address: NotAllowedByListeners")
	a.wantRoutes(frontend, "new.s.example.com", "old.s.example.com")

	a.exec(`UPDATE replica_groups SET traffic_weight = 70 WHERE deployment_id = $1`, a.dep)
	a.pend(frontend)
	a.pass()
	if old, _ := a.previousRoute(frontend); len(old.Groups) != 1 || old.Groups[0].Weight != 70 {
		t.Fatalf("groups of the previous address = %+v", old.Groups)
	}
	a.wantPrevious(frontend, true)

	a.accept = true
	a.exec(`UPDATE replica_groups SET traffic_weight = 80 WHERE deployment_id = $1`, a.dep)
	a.pend(frontend)
	a.pass()
	a.wantAddress(frontend, "applied", "https://new.s.example.com", "")
	a.wantRoutes(frontend, "new.s.example.com", "")
	a.wantPrevious(frontend, false)
	if got, ok := a.written(other); !ok || got.Hostname != kept.Hostname {
		t.Fatalf("the route of the other frontend = %+v, %v", got, ok)
	}
}

func TestANewAddressThatCannotBeWrittenKeepsThePreviousOneInTheRatioOfNow(t *testing.T) {
	a := newAddressed(t)
	frontend, _ := a.served("public", "u.example.com")
	group := a.group("public", "")
	a.ingressGateway(group)
	a.exec(`UPDATE replica_groups SET traffic_weight = 70 WHERE deployment_id = $1`, a.dep)
	a.move(frontend, group, "new")
	a.pass()
	a.wantAddress(frontend, "failed", "https://old.u.example.com", appaddress.ReasonNoDomain)
	a.wantRoutes(frontend, "old.u.example.com", "old.u.example.com")
	if got := a.weights(frontend); !slices.Equal(got, []int32{70}) {
		t.Fatalf("weights of the route of the frontend = %v, want [70]", got)
	}
	a.wantPrevious(frontend, true)
}

func TestTheStepsOfAMoveThatFailAreDoneAgain(t *testing.T) {
	a := newAddressed(t)
	a.retry = true
	frontend, group := a.served("public", "v.example.com")
	backoff := func() {
		a.exec(`UPDATE transition_history SET updated_at = now() - interval '1 hour' WHERE target_id = $1`, a.dep)
	}

	// The new address is not written while the previous one has no route of its own.
	a.move(frontend, group, "new")
	a.env.AppAddress.FailNext(errors.New("connection refused"))
	a.pass()
	a.wantAddress(frontend, "pending", "https://old.v.example.com", appaddress.ReasonUnreached)
	a.wantRoutes(frontend, "old.v.example.com", "")

	a.failDelete = errors.New("connection refused")
	backoff()
	a.pass()
	a.wantAddress(frontend, "pending", "https://old.v.example.com", appaddress.ReasonUnreached)
	a.wantRoutes(frontend, "new.v.example.com", "old.v.example.com")
	a.wantPrevious(frontend, true)

	// The worker stops after the delete and before the record.
	if err := a.router.DeleteAppPreviousRoute(a.ctx, nil, entity.NewFieldID[ingressfrontend.Kind](frontend)); err != nil {
		t.Fatal(err)
	}
	backoff()
	a.pass()
	a.wantAddress(frontend, "applied", "https://new.v.example.com", "")
	a.wantRoutes(frontend, "new.v.example.com", "")
	a.wantPrevious(frontend, false)
}

func TestAMoveBackDeletesTheRouteOfThePreviousAddress(t *testing.T) {
	a := newAddressed(t)
	frontend, group := a.served("public", "w.example.com")
	a.accept = false
	a.move(frontend, group, "new")
	a.pass()
	a.wantRoutes(frontend, "new.w.example.com", "old.w.example.com")

	a.accept = true
	a.claim(frontend)
	a.exec(`UPDATE ingress_frontends SET subdomain = 'old', previous_ingress_gateway_group_id = NULL,
		previous_subdomain = NULL, previous_port = NULL, state = 'pending', failure_reason = NULL WHERE id = $1`, frontend)
	a.exec(`DELETE FROM ingress_frontend_subdomains WHERE ingress_frontend_id = $1 AND subdomain = 'new'`, frontend)
	a.pass()
	a.wantAddress(frontend, "applied", "https://old.w.example.com", "")
	a.wantRoutes(frontend, "old.w.example.com", "")
}

func TestAMoveBetweenPurposesDoesNotPutAnAuthenticatedHostOnThePublicGateway(t *testing.T) {
	for name, c := range map[string]struct{ from, to string }{
		"public to authenticated": {"public", "authenticated"},
		"authenticated to public": {"authenticated", "public"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAddressed(t)
			domains := map[string]string{"public": "open.example.com", "authenticated": "auth.example.com"}
			frontend, group := a.served(c.from, domains[c.from])
			next := a.group(c.to, domains[c.to])
			ingressGateway, gateway := a.gatewayOf(next)
			gateways := map[string]string{
				domains[c.to]:   gateway,
				domains[c.from]: a.text(`SELECT gateway_name FROM ingress_gateways WHERE ingress_gateway_group_id = $1`, group),
			}

			a.accept = false
			a.move(frontend, next, "new")
			a.pass()
			if c.to == "authenticated" {
				// The settings are not applied: the public address stays and nothing new is written.
				a.wantAddress(frontend, "pending", "https://old."+domains[c.from], appaddress.ReasonNoExtAuthz)
				a.wantRoutes(frontend, "old."+domains[c.from], "old."+domains[c.from])
				a.extAuthz(ingressGateway, "applied")
				a.due(frontend)
				a.pass()
			}
			a.wantRoutes(frontend, "new."+domains[c.to], "old."+domains[c.from])
			a.accept = true
			a.pend(frontend)
			a.exec(`UPDATE replica_groups SET traffic_weight = 70 WHERE deployment_id = $1`, a.dep)
			a.pass()
			a.wantRoutes(frontend, "new."+domains[c.to], "")

			for _, address := range a.asked {
				_, domain, _ := strings.Cut(address.Hostname, ".")
				authenticated := domain == domains["authenticated"]
				if address.Gateway.Name != gateways[domain] || (len(address.AllowedOrigins) > 0) != authenticated {
					t.Errorf("written = %+v", address)
				}
			}
		})
	}
}

func TestAPreviousAuthenticatedAddressIsNotWrittenWithoutItsSettings(t *testing.T) {
	a := newAddressed(t)
	frontend, group := a.served("authenticated", "x.example.com")
	a.extAuthz(a.scan(`SELECT id FROM ingress_gateways WHERE ingress_gateway_group_id = $1`, group), "failed")
	next := a.group("public", "y.example.com")
	a.ingressGateway(next)
	a.accept = false
	a.move(frontend, next, "new")
	a.pass()
	a.wantRoutes(frontend, "new.y.example.com", "")
}
