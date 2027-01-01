package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func TestStartAssemblesTheDomainStore(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	s, err := app.New(t.Context(), completedAt(t, dbtest.URL(t, pool)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if app.DomainStore(s) != nil {
		t.Error("the domain store exists before Start")
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	store := app.DomainStore(s)
	if store == nil {
		t.Fatal("the domain store is nil after Start")
	}

	ctx := requestctx.WithRequestID(t.Context(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: rbac.Superadmin}
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	d, err := store.Create(ctx, domain.CreateInput{Name: "assembled"})
	if err != nil {
		t.Fatal(err)
	}
	var audits, nodes int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = 'create_domain' AND entity_id = $1`, d.ID.UUID()).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities WHERE entity_type = 'domain' AND entity_id = $1`, d.ID.UUID()).Scan(&nodes); err != nil {
		t.Fatal(err)
	}
	if audits != 1 || nodes != 1 {
		t.Errorf("audit rows = %d, graph nodes = %d, want 1 and 1", audits, nodes)
	}
}

// positionsAuth authenticates every request as one user.
type positionsAuth struct{ user entity.UserID }

func (a positionsAuth) Authenticate(*http.Request) (requestctx.ActorUser, error) {
	return requestctx.ActorUser{ID: a.user, Role: rbac.User}, nil
}

type positionsFromPool struct {
	rec  *writepos.Recorder
	pool *pgxpool.Pool
}

func (p positionsFromPool) ReadPositions(ctx context.Context, user entity.UserID) (requestctx.WritePositions, error) {
	return p.rec.Read(ctx, p.pool, user)
}

func TestAPIPutsTheWritePositionsOfTheActingUserInTheContext(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	ctx := t.Context()
	var domainID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('home', 'ready') RETURNING id`).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p', 0, 0, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT 'alice', 'alice@example.com', $1, 'user', 'p', false, rp.id, sp.id FROM rp, sp RETURNING id`, domainID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	user := entity.NewID[entity.UserKind](id)
	if _, err := pool.Exec(ctx, `INSERT INTO user_write_positions (user_id, lsn) VALUES ($1, '0/10')`, user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE permission_write_position SET lsn = '0/20'`); err != nil {
		t.Fatal(err)
	}

	probe := func(mux *http.ServeMux, baseURL string, _ *validate.Validator) {
		mux.HandleFunc("GET "+baseURL+"/probe", func(w http.ResponseWriter, r *http.Request) {
			p, ok := requestctx.WritePositionsFrom(r.Context())
			_ = json.NewEncoder(w).Encode(map[string]any{"set": ok, "user": p.User, "permission": p.Permission})
		})
	}
	mounts := []func(*http.ServeMux, string, *validate.Validator){probe}
	reader := positionsFromPool{rec: writepos.New(), pool: pool}
	h := app.APIHandlerFrom(app.APIParts{Mounts: mounts, Auth: positionsAuth{user: user}, Validator: validate.New(), Positions: reader})

	rec := serve(h, http.MethodGet, app.APIPrefix+"/probe", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	got := decode(t, rec)
	if got["set"] != true || got["user"] != float64(0x10) || got["permission"] != float64(0x20) {
		t.Errorf("positions in the context = %v, want user 0x10 and permission 0x20", got)
	}

	h = app.APIHandler(mounts, nil, positionsAuth{user: user}, validate.New())
	if got := decode(t, serve(h, http.MethodGet, app.APIPrefix+"/probe", "")); got["set"] != false {
		t.Errorf("without a reader the context has positions: %v", got)
	}
}

// Without a standby every read runs on the primary, so the server does not add the query
// of the write positions to each request.
func TestPositionReaderExistsOnlyWithAStandby(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	plain, err := app.New(t.Context(), completedAt(t, dbtest.URL(t, pool)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = plain.Stop(t.Context()) }()
	if app.PositionReader(plain) != nil {
		t.Error("a server without a standby reads the write positions")
	}

	c, err := app.Options{
		ListenAddr: "127.0.0.1:0",
		Postgres: db.Options{
			URL:                    dbtest.URL(t, pool),
			StandbyURL:             unreachableURL,
			StandbyApplicationName: "standby-1",
			StandbyProbeInterval:   time.Second,
		},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	withStandby, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = withStandby.Stop(t.Context()) }()
	if app.PositionReader(withStandby) == nil {
		t.Error("a server with a standby does not read the write positions")
	}
}

// Every store the server assembles is built at Start, and the GraphQL schema of the
// assembly refuses to build without any one of them. A store added to the fields of stores
// is checked without a change here; the store of a slot is checked by
// TestSlotsConnectOnlyWhenBuilt.
func TestStartAssemblesEveryStoreTheRoutesNeed(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	s, err := app.New(t.Context(), completedAt(t, dbtest.URL(t, pool)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if missing := app.MissingStores(s); len(missing) != 0 {
		t.Fatalf("stores missing after Start: %v", missing)
	}
	for _, name := range app.StoreNames() {
		if err := app.SchemaWithout(s, name); err == nil {
			t.Errorf("the GraphQL schema builds without the %s store", name)
		}
	}
}

// A slot that holds a store fails to connect before its build and connects after it. A slot
// that holds no store (an emptySlot) or has no state to refuse before a build (the slots named in
// export_test.go: REST only, or filled when made) is left out. A slot added to newSlots is
// checked without a change here.
func TestSlotsConnectOnlyWhenBuilt(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	s, err := app.New(t.Context(), completedAt(t, dbtest.URL(t, pool)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	unbuilt, built := app.SlotConnects(s)
	for name, err := range unbuilt {
		if err == nil {
			t.Errorf("slot %s connects without a build", name)
		}
	}
	for name, err := range built {
		if err != nil {
			t.Errorf("built slot %s does not connect: %v", name, err)
		}
	}
}
