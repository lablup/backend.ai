package workerregistrycredential_test

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/secret"
	workerregistrycredential "github.com/lablup/backend.ai/internal/store/worker/registrycredential"
)

func newStore(t *testing.T, pool *pgxpool.Pool) *workerregistrycredential.Store {
	t.Helper()
	secrets, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	s, err := workerregistrycredential.New(pool, secrets)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func registry(t *testing.T, pool *pgxpool.Pool, name, url string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id`, name, url).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

type credential struct{ kind, settings, secret string }

func login(t *testing.T, pool *pgxpool.Pool, registry uuid.UUID, c credential) {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO credentials (name, type, settings, secret) VALUES ($1, $2, $3::jsonb, $4) RETURNING id`,
		"cred-"+uuid.Must(uuid.NewV7()).String(), c.kind, c.settings, c.secret).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO container_registry_credentials (credential_id, registry_id) VALUES ($1, $2)`, id, registry); err != nil {
		t.Fatal(err)
	}
}

func TestDockerConfigJSONHoldsTheLoginOfTheRegistryUnderItsHost(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := registry(t, pool, "reg", "https://registry.example.com:5000")
	rid := entity.NewID[entity.ContainerRegistryKind](id)
	if _, ok, err := s.DockerConfigJSON(t.Context(), rid); err != nil || ok {
		t.Fatalf("a registry with no credential = %v, %v, want false", ok, err)
	}
	login(t, pool, id, credential{"token", `{}`, `{"token":"t0ken"}`})
	got, ok, err := s.DockerConfigJSON(t.Context(), rid)
	if err != nil || !ok {
		t.Fatalf("DockerConfigJSON = %v, %v", ok, err)
	}
	var cfg struct {
		Auths map[string]struct{ Username, Password, Auth string } `json:"auths"`
	}
	if err := json.Unmarshal(got, &cfg); err != nil {
		t.Fatal(err)
	}
	e := cfg.Auths["registry.example.com:5000"]
	if e.Username != "token" || e.Password != "t0ken" || e.Auth != base64.StdEncoding.EncodeToString([]byte("token:t0ken")) {
		t.Fatalf("auths = %+v", cfg.Auths)
	}
	login(t, pool, id, credential{"basic", `{"username":"u"}`, `{"password":"p"}`})
	got, _, _ = s.DockerConfigJSON(t.Context(), rid)
	if err := json.Unmarshal(got, &cfg); err != nil {
		t.Fatal(err)
	}
	if e := cfg.Auths["registry.example.com:5000"]; e.Username != "u" || e.Password != "p" {
		t.Fatalf("a basic login does not come first: %+v", e)
	}
}

func TestTheHostOfDockerHubIsTheKeyTheKubeletMatchesAndAnEmptySecretIsAnError(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	hub := registry(t, pool, "hub", "https://registry-1.docker.io")
	login(t, pool, hub, credential{"basic", `{"username":"u"}`, `{"password":"p"}`})
	got, ok, err := s.DockerConfigJSON(t.Context(), entity.NewID[entity.ContainerRegistryKind](hub))
	if err != nil || !ok {
		t.Fatalf("DockerConfigJSON = %v, %v", ok, err)
	}
	var cfg struct {
		Auths map[string]struct{ Username string } `json:"auths"`
	}
	if err := json.Unmarshal(got, &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Auths["https://index.docker.io/v1/"]; !ok || len(cfg.Auths) != 1 {
		t.Fatalf("auths = %+v, want the key of docker.io", cfg.Auths)
	}
	for _, c := range []credential{{"basic", `{"username":"u"}`, `{"password":""}`}, {"token", `{}`, `{"token":""}`}} {
		empty := registry(t, pool, "empty-"+c.kind, "https://empty-"+c.kind+".example.com")
		login(t, pool, empty, c)
		if _, ok, err := s.DockerConfigJSON(t.Context(), entity.NewID[entity.ContainerRegistryKind](empty)); err == nil || ok {
			t.Errorf("%s with an empty secret = %v, %v, want an error", c.kind, ok, err)
		}
	}
}
