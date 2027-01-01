package metrictargetstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/metrictarget"
	metrictargetstore "github.com/lablup/backend.ai/internal/store/api/metrictarget"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type env struct {
	t                            *testing.T
	pool                         *pgxpool.Pool
	store                        *metrictargetstore.Store
	domain, project, group, user uuid.UUID
}

// insert runs one INSERT ... RETURNING id with the foreign keys off.
func (e *env) insert(sql string, args ...any) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	err := pgx.BeginFunc(e.t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(e.t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		return tx.QueryRow(e.t.Context(), sql, args...).Scan(&id)
	})
	if err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := metrictargetstore.New(metrictargetstore.Deps{Pipeline: pipeline.Env{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons),
	}})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, store: store, group: uuid.New(), user: uuid.New()}
	e.domain = e.insert(`INSERT INTO domains (name, state) VALUES ('home', 'ready') RETURNING id`)
	e.project = e.insert(`INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id) VALUES ('p', '{}', '{}', 'pp', 'general', $1) RETURNING id`, e.domain)
	return e
}

func (e *env) agent(name, addr string, environment *uuid.UUID) uuid.UUID {
	e.t.Helper()
	return e.insert(`INSERT INTO agents (name, resource_group_id, version, architecture, addr, execution_environment_id) VALUES ($1, $2, '1', 'x86_64', $3, $4) RETURNING id`, name, e.group, addr, environment)
}

func (e *env) session(replica *uuid.UUID) uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	return e.insert(`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, state_changed_at, updated_at, replica_id)
		VALUES ($1, $2, 'interactive', 0, 1, $3, $4, $5, 'running', 'strict', '{}', now(), now(), $6) RETURNING id`, id, id.String(), e.group, e.project, e.user, replica)
}

func (e *env) kernel(session, agent uuid.UUID, state string, current bool) uuid.UUID {
	e.t.Helper()
	return e.insert(`INSERT INTO kernels (session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, is_current, state_changed_at, updated_at)
		VALUES ($1, $2, $3, 0, 0, 'main', $4, $5, now(), now()) RETURNING id`, session, uuid.New(), agent, state, current)
}

func (e *env) dataSource(name string, isDefault bool) uuid.UUID {
	e.t.Helper()
	return e.insert(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ($1, 'metric', 'prometheus', $2) RETURNING id`, name, isDefault)
}

func (e *env) link(agent, source uuid.UUID) {
	e.t.Helper()
	e.insert(`INSERT INTO agent_data_sources (agent_id, signal, data_source_id) VALUES ($1, 'metric', $2)
		ON CONFLICT (agent_id, signal) DO UPDATE SET data_source_id = EXCLUDED.data_source_id RETURNING agent_id`, agent, source)
}

// sources are the names of the data sources of the agents, empty for none.
func (e *env) sources() map[uuid.UUID]string {
	e.t.Helper()
	agents, err := e.store.ListAgentTargets(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[uuid.UUID]string{}
	for _, a := range agents {
		out[a.ID.UUID()] = name(a.DataSource)
	}
	return out
}

func name(s *metrictarget.DataSource) string {
	if s == nil {
		return ""
	}
	return s.Name
}

func TestTargetsOfBareMetalAgents(t *testing.T) {
	e := newEnv(t)
	fake := e.insert(`INSERT INTO execution_environments (name, kind) VALUES ('plain', 'fake') RETURNING id`)
	cluster := e.insert(`INSERT INTO execution_environments (name, kind, api_address, credential_id, namespace) VALUES ('cluster', 'kubernetes', 'https://kube.example.com', $1, 'ns') RETURNING id`, uuid.New())
	bare, reported := e.agent("bare", "tcp://host-a:6001", nil), e.agent("reported", "tcp://host-b:6001", &fake)
	kubernetes := e.agent("kubernetes", "tcp://host-c:6001", &cluster)

	if got := e.sources(); len(got) != 2 || got[bare] != "" || got[reported] != "" {
		t.Fatalf("with no data source: %v, want the two bare-metal agents with none", got)
	}
	e.dataSource("default", true)
	other := e.dataSource("other", false)
	if got := e.sources(); got[bare] != "default" || got[reported] != "default" {
		t.Fatalf("with a default data source: %v", got)
	}
	e.link(bare, other)
	if got := e.sources(); got[bare] != "other" || got[reported] != "default" {
		t.Fatalf("after the link of one agent: %v", got)
	}

	deployment, replica := uuid.New(), uuid.New()
	e.insert(`INSERT INTO replicas (id, deployment_id, replica_group_id, revision_id, state, state_changed_at, traffic)
		VALUES ($1, $2, $3, $4, 'running', now(), 'active') RETURNING id`, replica, deployment, uuid.New(), uuid.New())
	plain, served := e.session(nil), e.session(&replica)
	first := e.kernel(plain, bare, "running", true)
	second := e.kernel(served, reported, "running", true)
	e.kernel(e.session(nil), bare, "preparing", true)
	e.kernel(e.session(nil), bare, "terminated", true)
	e.kernel(e.session(nil), bare, "running", false)
	e.kernel(e.session(nil), kubernetes, "running", true)

	kernels, err := e.store.ListKernelTargets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(kernels) != 2 {
		t.Fatalf("kernel targets = %+v, want the two running kernels on bare-metal agents", kernels)
	}
	for _, k := range kernels {
		session, agent, source, addr := plain, bare, "other", "tcp://host-a:6001"
		switch k.KernelID.UUID() {
		case first:
			if k.DeploymentID != nil {
				t.Errorf("deployment of a session with none = %v", k.DeploymentID)
			}
		case second:
			session, agent, source, addr = served, reported, "default", "tcp://host-b:6001"
			if k.DeploymentID == nil || k.DeploymentID.UUID() != deployment {
				t.Errorf("deployment = %v, want %s", k.DeploymentID, deployment)
			}
		default:
			t.Fatalf("unexpected kernel %s", k.KernelID.UUID())
		}
		if k.SessionID.UUID() != session || k.ID.UUID() != agent || k.Addr != addr || name(k.DataSource) != source ||
			k.DomainID.UUID() != e.domain || k.ProjectID.UUID() != e.project || k.ResourceGroupID.UUID() != e.group ||
			k.UserID == nil || k.UserID.UUID() != e.user {
			t.Errorf("kernel target = %+v", k)
		}
	}
}
