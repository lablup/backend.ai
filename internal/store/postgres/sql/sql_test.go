package sql_test

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	sqlgen "github.com/lablup/backend.ai/internal/store/postgres/sql/gen"
)

func TestGetDomainIDByName(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()

	insert := fmt.Sprintf(
		"INSERT INTO %s (%s, %s, %s, %s, %s, %s, %s) VALUES ($1, $2, $3, $4, $5, $6, $7)",
		schema.Domains,
		schema.DomainsID, schema.DomainsName, schema.DomainsIsActive,
		schema.DomainsTotalResourceSlots, schema.DomainsAllowedVfolderHosts,
		schema.DomainsAllowedDockerRegistries, schema.DomainsDotfiles,
	)

	id := uuid.New()
	if _, err := pool.Exec(ctx, insert, id, "default", true, "{}", "{}", []string{}, []byte{}); err != nil {
		t.Fatal(err)
	}

	q := sqlgen.New()
	got, err := q.GetDomainIDByName(ctx, pool, "default")
	if err != nil {
		t.Fatal(err)
	}
	if got != id {
		t.Errorf("GetDomainIDByName(default) = %s, want %s", got, id)
	}
	if _, err := q.GetDomainIDByName(ctx, pool, "missing"); err == nil {
		t.Error("GetDomainIDByName(missing) succeeded, want an error")
	}
}

// TestVet runs `sqlc vet`, with the EXPLAIN rules of sqlc.yaml, on a database with the migrations applied.
func TestVet(t *testing.T) {
	pool := dbtest.New(t)

	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + pool.Config().ConnConfig.Database

	cmd := exec.CommandContext(t.Context(), "go", "tool", "sqlc", "vet", "-f", "sqlc.yaml")
	cmd.Dir = "../../../.."
	cmd.Env = append(os.Environ(), "SQLC_VET_DATABASE_URL="+u.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlc vet: %v\n%s", err, out)
	}
}
