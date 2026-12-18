package workerregistrycredential_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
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

func TestLoginHoldsTheAccessValuesOfTheRegistryUnderItsHost(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	id := registry(t, pool, "reg", "https://registry.example.com:5000")
	rid := entity.NewID[entity.ContainerRegistryKind](id)
	if _, ok, err := s.Login(t.Context(), rid); err != nil || ok {
		t.Fatalf("a registry with no credential = %v, %v, want false", ok, err)
	}
	login(t, pool, id, credential{"token", `{}`, `{"token":"t0ken"}`})
	got, ok, err := s.Login(t.Context(), rid)
	if err != nil || !ok {
		t.Fatalf("Login = %v, %v", ok, err)
	}
	if want := (containerregistry.Login{Host: "registry.example.com:5000", Username: "token", Password: "t0ken"}); got != want {
		t.Fatalf("Login = %+v, want %+v", got, want)
	}
	login(t, pool, id, credential{"basic", `{"username":"u"}`, `{"password":"p"}`})
	got, _, _ = s.Login(t.Context(), rid)
	if want := (containerregistry.Login{Host: "registry.example.com:5000", Username: "u", Password: "p"}); got != want {
		t.Fatalf("a basic login does not come first: %+v", got)
	}
}

func TestAnEmptySecretIsAnError(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	for _, c := range []credential{{"basic", `{"username":"u"}`, `{"password":""}`}, {"token", `{}`, `{"token":""}`}} {
		empty := registry(t, pool, "empty-"+c.kind, "https://empty-"+c.kind+".example.com")
		login(t, pool, empty, c)
		if _, ok, err := s.Login(t.Context(), entity.NewID[entity.ContainerRegistryKind](empty)); err == nil || ok {
			t.Errorf("%s with an empty secret = %v, %v, want an error", c.kind, ok, err)
		}
	}
}
