package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	workerdeployment "github.com/lablup/backend.ai/internal/store/worker/deployment"
)

// recordedRoutes keeps the last route put for each deployment.
type recordedRoutes struct {
	noRoutes
	put map[entity.DeploymentID]deployment.Route
}

func (r recordedRoutes) Put(_ context.Context, route deployment.Route) (string, error) {
	r.put[route.DeploymentID] = route
	return "http://route.example.com", nil
}

func (h *harness) ports(revision uuid.UUID, ports ...int32) {
	for i, p := range ports {
		h.exec(`INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol) VALUES ($1, $2, $3, 'http')`, revision, i, p)
	}
}

// Each replica of a route takes the port of its own revision: the chosen port when the revision
// has it, else the first one; a model revision with no port yet leaves it unknown.
func TestARouteHoldsThePortOfTheRevisionOfEachReplica(t *testing.T) {
	routes := recordedRoutes{put: map[entity.DeploymentID]deployment.Route{}}
	h := newHarnessCollab(t, workerdeployment.Collaborators{Sessions: fakeSessions{}, Routes: routes})
	d := h.newDeployed("rolling", `{}`, 1)
	id := entity.NewID[entity.DeploymentKind](d.id)
	second := h.revision(d.id, 2)
	h.serving(d.id, d.group, second)

	served := func() []int32 {
		t.Helper()
		put, err := h.store.PutRoutes(h.ctx, []entity.DeploymentID{id})
		if err != nil || len(put) != 1 {
			t.Fatalf("put = %v %v", put, err)
		}
		var out []int32
		for _, g := range routes.put[id].Groups {
			for _, r := range g.Replicas {
				if r.Port == nil {
					out = append(out, 0)
					continue
				}
				out = append(out, r.Port.Port)
			}
		}
		slices.Sort(out)
		return out
	}
	want := func(ports ...int32) {
		t.Helper()
		if got := served(); !slices.Equal(got, ports) {
			t.Errorf("ports = %v, want %v", got, ports)
		}
	}
	changed := func() {
		t.Helper()
		ids, err := h.store.RouteCandidates(h.ctx, deployment.StateReady, deployment.Scan[entity.DeploymentKind]{Backoff: deployment.Backoff{Base: time.Second, Max: time.Minute}, Limit: 10})
		if err != nil || !slices.Contains(ids, id) {
			t.Fatalf("the route is not put again: %v %v", ids, err)
		}
	}
	want(0, 0)
	h.ports(d.current, 8000, 8001)
	h.ports(second, 9000, 8001)
	h.exec(`UPDATE deployments SET route_changed_at = clock_timestamp() WHERE id = $1`, d.id)
	changed()
	want(8000, 9000)
	h.exec(`UPDATE deployments SET route_port = 8001, route_changed_at = clock_timestamp() WHERE id = $1`, d.id)
	changed()
	want(8001, 8001)
}
