package metrictargetsrest_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	metrictargetsrest "github.com/lablup/backend.ai/internal/api/rest/metrictargets"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metrictarget"
)

const token = "0123456789abcdef"

type targets struct {
	agents  []metrictarget.Agent
	kernels []metrictarget.Kernel
	err     error
}

func (t targets) ListAgentTargets(context.Context) ([]metrictarget.Agent, error) {
	return t.agents, t.err
}

func (t targets) ListKernelTargets(context.Context) ([]metrictarget.Kernel, error) {
	return t.kernels, t.err
}

type response struct {
	code        int
	contentType string
	body        string
}

func get(t targets, configured, authorization, path string) response {
	mux := http.NewServeMux()
	metrictargetsrest.Mount(mux, "/api", t, metrictargetsrest.Options{Token: configured, MetricPort: 6003})
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return response{code: w.Code, contentType: w.Header().Get("Content-Type"), body: w.Body.String()}
}

const (
	agentsPath   = "/api/v2/agent-metrics/targets"
	sessionsPath = "/api/v2/session-metrics/targets"
)

func TestTargetsRequireTheComponentToken(t *testing.T) {
	for _, c := range []struct {
		name, configured, authorization string
		want                            int
	}{
		{"the token", token, "Bearer " + token, http.StatusOK},
		{"no header", token, "", http.StatusUnauthorized},
		{"another token", token, "Bearer fedcba9876543210", http.StatusUnauthorized},
		{"no scheme", token, token, http.StatusUnauthorized},
		{"no token configured", "", "Bearer " + token, http.StatusUnauthorized},
		{"no token configured, empty token", "", "Bearer ", http.StatusUnauthorized},
	} {
		for _, path := range []string{agentsPath, sessionsPath} {
			got := get(targets{}, c.configured, c.authorization, path)
			if got.code != c.want {
				t.Errorf("%s %s = %d, want %d", c.name, path, got.code, c.want)
			}
			if strings.Contains(got.body, token) {
				t.Errorf("%s %s: the body repeats the token", c.name, path)
			}
		}
	}
}

func TestTargetsAnswerAnEmptyList(t *testing.T) {
	for _, path := range []string{agentsPath, sessionsPath} {
		got := get(targets{}, token, "Bearer "+token, path)
		if got.body != "[]\n" || got.contentType != "application/json" {
			t.Errorf("%s = %q (%s), want [] as application/json", path, got.body, got.contentType)
		}
	}
}

func TestTargetsAnswerTheErrorOfTheStore(t *testing.T) {
	for _, path := range []string{agentsPath, sessionsPath} {
		got := get(targets{err: errors.New("down")}, token, "Bearer "+token, path)
		if got.code != http.StatusInternalServerError {
			t.Errorf("%s = %d, want 500", path, got.code)
		}
	}
}

func id(n byte) uuid.UUID { return uuid.UUID{15: n} }

func TestAgentTargets(t *testing.T) {
	agent := func(n byte, addr string) metrictarget.Agent {
		return metrictarget.Agent{ID: entity.NewID[entity.AgentKind](id(n)), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](id(9)), Addr: addr}
	}
	linked := agent(1, "tcp://host-a:6001")
	linked.DataSource = &metrictarget.DataSource{ID: entity.NewID[datasourceentity.Kind](id(7)), Name: "store"}
	got := get(targets{agents: []metrictarget.Agent{
		linked, agent(2, "tcp://[fd00::2]:6001"), agent(3, ""), agent(4, "host-d:6001"), agent(5, "tcp://:6001"), agent(6, "tcp://%zz"),
	}}, token, "Bearer "+token, agentsPath)
	want := `[{"targets":["host-a:6003"],"labels":{"__meta_backendai_data_source_id":"00000000-0000-0000-0000-000000000007","__meta_backendai_data_source_name":"store","backendai_agent_id":"00000000-0000-0000-0000-000000000001","backendai_resource_group_id":"00000000-0000-0000-0000-000000000009"}},` +
		`{"targets":["[fd00::2]:6003"],"labels":{"backendai_agent_id":"00000000-0000-0000-0000-000000000002","backendai_resource_group_id":"00000000-0000-0000-0000-000000000009"}}]` + "\n"
	if got.code != http.StatusOK || got.body != want {
		t.Fatalf("targets = %d\n got %s\nwant %s", got.code, got.body, want)
	}
}

func TestSessionTargets(t *testing.T) {
	user := entity.NewID[entity.UserKind](id(4))
	deployment := entity.NewID[entity.DeploymentKind](id(5))
	kernel := metrictarget.Kernel{
		Agent: metrictarget.Agent{
			ID: entity.NewID[entity.AgentKind](id(8)), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](id(3)), Addr: "tcp://host-a:6001",
		},
		DomainID: entity.NewID[entity.DomainKind](id(1)), ProjectID: entity.NewID[entity.ProjectKind](id(2)),
		SessionID: entity.NewID[entity.SessionKind](id(6)), KernelID: entity.NewFieldID[entity.KernelKind](id(7)),
	}
	served := kernel
	served.UserID, served.DeploymentID = &user, &deployment
	got := get(targets{kernels: []metrictarget.Kernel{kernel, served}}, token, "Bearer "+token, sessionsPath)
	labels := func(user, deployment string) string {
		return `{"targets":["host-a:6003"],"labels":{"backendai_agent_id":"00000000-0000-0000-0000-000000000008",` +
			`"backendai_deployment_id":"` + deployment + `","backendai_domain_id":"00000000-0000-0000-0000-000000000001",` +
			`"backendai_kernel_id":"00000000-0000-0000-0000-000000000007","backendai_project_id":"00000000-0000-0000-0000-000000000002",` +
			`"backendai_resource_group_id":"00000000-0000-0000-0000-000000000003","backendai_session_id":"00000000-0000-0000-0000-000000000006",` +
			`"backendai_user_id":"` + user + `","backendai_workload_id":"00000000-0000-0000-0000-000000000006"}}`
	}
	want := "[" + labels("undefined", "undefined") + "," + labels("00000000-0000-0000-0000-000000000004", "00000000-0000-0000-0000-000000000005") + "]\n"
	if got.code != http.StatusOK || got.body != want {
		t.Fatalf("targets = %d\n got %s\nwant %s", got.code, got.body, want)
	}
}
