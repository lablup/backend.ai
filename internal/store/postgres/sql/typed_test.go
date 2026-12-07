package sql_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const typedImports = `package %s

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/postgres/schema"
	"github.com/lablup/backend.ai/internal/store/postgres/search"
	sqlgen %q
)

var _ = query.StringFilter{}
var _ = time.Time{}
var _ = uuid.Nil
`

// typedPackages generates the code of testdata/queries and of the domain store with the types of sqlc.yaml into a
// package next to this test and returns the import path of that package and a function that
// writes and builds a package that uses it. The directory starts with `_`, so `./...` skips
// it, and it is removed with the test.
func typedPackages(t *testing.T) (build func(name, body string) (string, error)) {
	t.Helper()
	p := newProject(t, "testdata/queries", "../service/domain")
	if out, err := p.sqlc("generate"); err != nil {
		t.Fatalf("sqlc generate: %v\n%s", err, out)
	}
	dir, err := os.MkdirTemp(".", "_typedcheck")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.CopyFS(filepath.Join(dir, "sqlgen"), os.DirFS(p.gen)); err != nil {
		t.Fatal(err)
	}
	gen := "github.com/lablup/backend.ai/internal/store/postgres/sql/" + filepath.Base(dir) + "/sqlgen"
	return func(name, body string) (string, error) {
		pkg := filepath.Join(dir, name)
		if err := os.Mkdir(pkg, 0o755); err != nil {
			t.Fatal(err)
		}
		src := fmt.Sprintf(typedImports, name, gen) + body
		if err := os.WriteFile(filepath.Join(pkg, name+".go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "go", "build", "-gcflags=-e", "./"+filepath.ToSlash(pkg))
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
}

const typedParams = `func use(ctx context.Context, db sqlgen.DBTX, domainID entity.DomainID, userID entity.UserID,
	rawID uuid.UUID, name entity.DomainName, plain string, domainIDs []entity.DomainID) {
	q := sqlgen.New()
	_, _, _, _, _, _, _, _ = q, ctx, db, domainID, userID, rawID, name, plain
	_ = domainIDs
`

// TestTypedValuesFollowTheColumns checks that an id of another kind, a uuid and a plain
// string do not compile where a domain id or a domain name is expected, in a generated sqlc
// function and in a search condition, and that the right types compile. An array argument is
// converted at the sqlc call.
func TestTypedValuesFollowTheColumns(t *testing.T) {
	build := typedPackages(t)

	okBody := typedParams + `
	row, _ := q.GetDomain(ctx, db, domainID)
	var _ entity.DomainID = row.ID
	byName, _ := q.GetDomainByName(ctx, db, name)
	var _ entity.DomainName = byName.Name
	raw := make([]uuid.UUID, 0, len(domainIDs))
	for _, id := range domainIDs {
		raw = append(raw, id.UUID())
	}
	_, _ = q.ListDomainsByIDs(ctx, db, raw)
	user, _ := q.GetUser(ctx, db, userID)
	var _ entity.UserID = user.Uuid
	var _ entity.DomainID = user.DomainID
	var _ entity.DomainName = user.DomainName
	group, _ := q.GetGroupCreator(ctx, db, rawID)
	var _ *entity.UserID = group.CreatorID
	_ = search.Eq(schema.DomainsID, domainID)
	_ = search.Eq(schema.DomainsName, name)
	_ = search.Eq(schema.DomainsName, "default")
	_ = search.Eq(schema.UsersDomainID, domainID)
	_ = search.Eq(schema.UsersUUID, userID)
	_ = search.IsNull(schema.GroupsCreatorID)
	_ = search.Match(schema.DomainsName, query.StringFilter{})
	_ = search.Match(schema.DomainsDescription, query.StringFilter{})
	_ = search.Match(schema.UsersEmail, query.StringFilter{})
	_ = search.Match(schema.UsersUsername, query.StringFilter{})
	_ = search.Match(schema.DomainsStatus, query.StringFilter{})
	_ = search.Eq(schema.DomainsIsActive, true)
	_ = search.Eq(schema.DomainsCreatedAt, time.Time{})
	_ = search.IsNull(schema.DomainsTotalResourceSlots)
}
`
	if out, err := build("good", okBody); err != nil {
		t.Fatalf("the right types do not compile: %v\n%s", err, out)
	}

	cases := []struct{ name, stmt, want string }{
		{"sqlc: user id for a domain id", `_, _ = q.GetDomain(ctx, db, userID)`, "cannot use userID"},
		{"sqlc: uuid for a domain id", `_, _ = q.GetDomain(ctx, db, rawID)`, "cannot use rawID"},
		{"sqlc: string for a domain name", `_, _ = q.GetDomainByName(ctx, db, plain)`, "cannot use plain"},
		{"sqlc: domain id for a user id", `_, _ = q.GetUser(ctx, db, domainID)`, "cannot use domainID"},
		{"sqlc: ids for an array of uuids", `_, _ = q.ListDomainsByIDs(ctx, db, domainIDs)`, "cannot use domainIDs"},
		{"search: user id for a domain id", `_ = search.Eq(schema.DomainsID, userID)`, "does not match inferred type"},
		{"search: uuid for a domain id", `_ = search.Eq(schema.DomainsID, rawID)`, "does not match inferred type"},
		{"search: string for a domain name", `_ = search.Eq(schema.DomainsName, plain)`, "cannot use plain"},
		{"search: domain id for a user column", `_ = search.Eq(schema.UsersUUID, domainID)`, "does not match inferred type"},
		{"search: Match on an id column", `_ = search.Match(schema.DomainsID, query.StringFilter{})`, "does not satisfy"},
		{"search: string for a bool column", `_ = search.Eq(schema.DomainsIsActive, "문자열")`, "cannot use"},
		{"search: string for a timestamp column", `_ = search.Eq(schema.DomainsCreatedAt, "문자열")`, "cannot use"},
		{"search: Eq on a json column", `_ = search.Eq(schema.DomainsTotalResourceSlots, []byte("{}"))`, "does not satisfy comparable"},
		{"search: Eq on an array column", `_ = search.Eq(schema.DomainsAllowedDockerRegistries, []string{"a"})`, "does not satisfy comparable"},
		{"search: Match on a bool column", `_ = search.Match(schema.DomainsIsActive, query.StringFilter{})`, "does not satisfy"},
	}
	var body strings.Builder
	body.WriteString(typedParams)
	lines := map[int]string{}
	// The header of the file is typedImports (formatted) and typedParams precedes the statements.
	first := strings.Count(fmt.Sprintf(typedImports, "bad", "x"), "\n") + strings.Count(typedParams, "\n")
	for i, c := range cases {
		body.WriteString("\t" + c.stmt + "\n")
		lines[first+i+1] = c.want
	}
	body.WriteString("}\n")

	out, err := build("bad", body.String())
	if err == nil {
		t.Fatalf("the wrong types compile:\n%s", out)
	}
	t.Logf("compiler output:\n%s", out)
	got := map[int]string{}
	for _, m := range regexp.MustCompile(`(?m)\.go:(\d+):\d+: (.*)$`).FindAllStringSubmatch(out, -1) {
		n, _ := strconv.Atoi(m[1])
		got[n] = m[2]
	}
	for i, c := range cases {
		line := first + i + 1
		msg, ok := got[line]
		if !ok || !strings.Contains(msg, c.want) {
			t.Errorf("%s: line %d has the diagnostic %q, want %q", c.name, line, msg, c.want)
		}
	}
	if len(got) != len(cases) {
		t.Errorf("%d diagnostics for %d cases", len(got), len(cases))
	}
}
