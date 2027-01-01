package useridentitystore_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/user/userstoretest"
	useridentitystore "github.com/lablup/backend.ai/internal/store/api/useridentity"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

const testKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

// env is a database with the stores of a first login and a domain.
type env struct {
	pool   *pgxpool.Pool
	ctx    context.Context
	store  *useridentitystore.Store
	deps   useridentitystore.Deps
	users  userstoretest.Creator
	admin  context.Context
	domain entity.DomainID
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	for _, q := range []string{
		`UPDATE resource_policies SET is_user_default = false, is_project_default = false`,
		`UPDATE storage_policies SET is_user_default = false, is_project_default = false`,
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('user-default', true, false, 'UNLIMITED'), ('project-default', false, true, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('user-default', true, false), ('project-default', false, true)`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	provisionPolicies(t, pool, singletons.Global)
	pools := db.NewPools(pool, nil, nil, "")
	users := userstoretest.New(t, pool, nil)
	cp, err := secret.NewConfigProvider(secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{"v1": testKey}})
	if err != nil {
		t.Fatal(err)
	}
	sp, err := secret.NewPool([]secret.KeyProvider{cp}, secret.ProviderConfig)
	if err != nil {
		t.Fatal(err)
	}
	col, err := secretcol.NewRowBound(sp, schema.UserIdentitiesRefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	deps := useridentitystore.Deps{
		Pipeline:     pipeline.Env{Pools: pools, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:        graph.New(),
		Users:        users,
		RefreshToken: col,
	}
	store, err := useridentitystore.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	admin := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	actor := requestctx.ActorUser{ID: admin, Role: rbac.Superadmin}
	adminCtx := requestctx.WithActor(ctx, requestctx.UserActor(actor, actor))
	return env{pool: pool, ctx: ctx, store: store, deps: deps, users: users, admin: adminCtx, domain: newDomain(t, pool)}
}

func provisionPolicies(t *testing.T, pool *pgxpool.Pool, global entity.RuntimeID) {
	t.Helper()
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		for _, id := range policyIDs(t, tx, `SELECT id FROM resource_policies`) {
			if err := graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.ResourcePolicyKind](id).Runtime(), []entity.RuntimeID{global}); err != nil {
				return err
			}
		}
		for _, id := range policyIDs(t, tx, `SELECT id FROM storage_policies`) {
			if err := graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.StoragePolicyKind](id).Runtime(), []entity.RuntimeID{global}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func policyIDs(t *testing.T, tx pgx.Tx, query string) []uuid.UUID {
	t.Helper()
	rows, err := tx.Query(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

func newDomain(t *testing.T, pool *pgxpool.Pool) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	d := entity.NewID[entity.DomainKind](id)
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionGlobal(t.Context(), tx, d.Runtime())
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// spec is an instance row.
type spec struct {
	provisioning    string
	requireApproval bool
	trustEmail      bool
	emailDomains    []string
	groupClaim      string
}

func (e env) provider(t *testing.T, s spec) entity.AuthProviderID {
	t.Helper()
	var claim *string
	if s.groupClaim != "" {
		claim = &s.groupClaim
	}
	if s.emailDomains == nil {
		s.emailDomains = []string{}
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `
		INSERT INTO auth_providers (slug, kind, name, provisioning, require_approval, trust_email, email_domains,
			create_domain_id, create_resource_policy_id, group_claim)
		VALUES ($1, 'fakecredential', 'Fake', $2, $3, $4, $5, $6,
			(SELECT id FROM resource_policies WHERE is_user_default), $7)
		RETURNING id`, "corp-"+suffix(), s.provisioning, s.requireApproval, s.trustEmail, s.emailDomains, e.domain.UUID(), claim).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.AuthProviderKind](id)
}

// assertion is what the fake credential plugin verifies for name.
func assertion(name string) useridentity.Identity {
	return useridentity.Identity{
		Issuer: authplugintest.FakeIssuer, Subject: "sub-" + name,
		Claims:  map[string]json.RawMessage{"groups": json.RawMessage(`["fake"]`)},
		Profile: useridentity.Profile{Username: name, Email: name + "@fake.example", EmailVerified: true},
	}
}

func (e env) resolve(provider entity.AuthProviderID, id useridentity.Identity) (useridentity.Result, error) {
	return e.store.Resolve(e.ctx, useridentity.ResolveInput{Provider: provider, Identity: id})
}

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// existingUser makes a user in the domain with the name and the email, through the creation of an administrator.
func (e env) existingUser(t *testing.T, name, email, role string) entity.UserID {
	t.Helper()
	u, err := e.users.Create(e.admin, user.CreateInput{
		DomainID: e.domain, Email: email, Username: name, Role: ptr(user.Role(role)), IsActive: ptr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("err = %v, want %v", got, want)
	}
}

func TestTheFirstLoginOfACreatePolicyMakesTheUserOfTheTemplate(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	name := "alice" + suffix()
	res, err := e.resolve(p, assertion(name))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindCreated {
		t.Fatalf("Kind = %q, want created", res.Kind)
	}
	var role string
	var active bool
	var domain uuid.UUID
	err = e.pool.QueryRow(t.Context(), `SELECT role, is_active, domain_id FROM users WHERE id = $1`, res.UserID.UUID()).Scan(&role, &active, &domain)
	if err != nil {
		t.Fatal(err)
	}
	if role != string(user.RoleUser) || !active || domain != e.domain.UUID() {
		t.Fatalf("user = role %q active %v domain %v, want user, active, the template domain", role, active, domain)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE user_id = $1 AND auth_provider_id = $2`, res.UserID.UUID(), p.UUID()); n != 1 {
		t.Fatalf("identities = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM projects WHERE creator_id = $1 AND type = 'personal'`, res.UserID.UUID()); n != 1 {
		t.Fatalf("personal projects = %d, want 1: the creation follows the path of an administrator", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_logs WHERE action_name = 'create_user' AND triggered_by = $1 AND acted_as = $1 AND status = 'success'`, res.UserID.UUID()); n != 1 {
		t.Fatalf("audit entries = %d, want 1", n)
	}
}

func TestALinkedSubjectIsTheSameUserWhateverTheEmailIs(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	name := "bob" + suffix()
	first, err := e.resolve(p, assertion(name))
	if err != nil {
		t.Fatal(err)
	}
	again := assertion(name)
	again.Profile.Email = "moved-" + suffix() + "@elsewhere.example"
	again.Profile.Username = "renamed" + suffix()
	second, err := e.resolve(p, again)
	if err != nil {
		t.Fatal(err)
	}
	if second.Kind != useridentity.KindExisting || second.UserID != first.UserID {
		t.Fatalf("second = %+v, want the existing user %v", second, first.UserID)
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE domain_id = $1`, e.domain.UUID()); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestTwoConcurrentFirstLoginsMakeOneUser(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	id := assertion("carol" + suffix())
	const callers = 8
	results := make([]useridentity.Result, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = e.resolve(p, id)
		}()
	}
	wg.Wait()
	created := 0
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if results[i].UserID != results[0].UserID {
			t.Fatalf("caller %d is user %v, caller 0 is %v", i, results[i].UserID, results[0].UserID)
		}
		if results[i].Kind == useridentity.KindCreated {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("created = %d, want 1", created)
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE domain_id = $1`, e.domain.UUID()); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE auth_provider_id = $1`, p.UUID()); n != 1 {
		t.Fatalf("identities = %d, want 1", n)
	}
}

func TestAUsernameOrEmailOfAnotherUserCreatesNothing(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	name := "dave" + suffix()
	e.existingUser(t, name, "other-"+suffix()+"@example.com", "user")
	_, err := e.resolve(p, assertion(name))
	wantErr(t, err, useridentity.ErrConflict)

	name2 := "erin" + suffix()
	id := assertion(name2)
	e.existingUser(t, "someone"+suffix(), id.Profile.Email, "user")
	before := e.count(t, `SELECT count(*) FROM users`)
	_, err = e.resolve(p, id)
	wantErr(t, err, useridentity.ErrConflict)
	if n := e.count(t, `SELECT count(*) FROM users`); n != before {
		t.Fatalf("users = %d, want %d: a conflict creates nothing", n, before)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE auth_provider_id = $1`, p.UUID()); n != 0 {
		t.Fatalf("identities = %d, want 0", n)
	}
}

func TestADeniedAccountIsRejectedAndNothingIsWritten(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "deny"})
	before := e.count(t, `SELECT count(*) FROM users`)
	_, err := e.resolve(p, assertion("frank"+suffix()))
	wantErr(t, err, useridentity.ErrDenied)
	if n := e.count(t, `SELECT count(*) FROM users`); n != before {
		t.Fatalf("users = %d, want %d", n, before)
	}
}

func TestADisabledInstanceRejects(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	if _, err := e.pool.Exec(t.Context(), `UPDATE auth_providers SET enabled = false WHERE id = $1`, p.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err := e.resolve(p, assertion("gina"+suffix()))
	wantErr(t, err, useridentity.ErrDenied)
}

func TestAUserCreatedForApprovalCannotLogInUntilActivated(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create", requireApproval: true})
	id := assertion("hank" + suffix())
	_, err := e.resolve(p, id)
	wantErr(t, err, useridentity.ErrApprovalPending)
	var uid uuid.UUID
	var active bool
	if err := e.pool.QueryRow(t.Context(), `SELECT id, is_active FROM users WHERE email = $1`, id.Profile.Email).Scan(&uid, &active); err != nil {
		t.Fatalf("the user is not created: %v", err)
	}
	if active {
		t.Fatal("the user is active, want inactive until approved")
	}
	// A later login of the user that waits for approval is ErrApprovalPending too, and the error
	// carries the user.
	_, err = e.resolve(p, id)
	wantErr(t, err, useridentity.ErrApprovalPending)
	var ue *useridentity.UserError
	if !errors.As(err, &ue) || ue.UserID.UUID() != uid {
		t.Fatalf("err = %v, want a UserError of the created user %v", err, uid)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET is_active = true, updated_at = now() WHERE id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	res, err := e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindExisting || res.UserID.UUID() != uid {
		t.Fatalf("res = %+v, want the existing user after approval", res)
	}
	// An administrator deactivates the user after: that is not a wait for approval.
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET is_active = false, updated_at = now() WHERE id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	_, err = e.resolve(p, id)
	wantErr(t, err, useridentity.ErrInactive)
	if !errors.As(err, &ue) || ue.UserID.UUID() != uid {
		t.Fatalf("err = %v, want a UserError of the user %v", err, uid)
	}
	if errors.Is(err, useridentity.ErrApprovalPending) {
		t.Fatal("a deactivated user is not waiting for approval")
	}
}

func TestTheLosersOfAConcurrentFirstLoginForApprovalAreApprovalPending(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create", requireApproval: true})
	id := assertion("ivan" + suffix())
	const callers = 6
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.resolve(p, id)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if !errors.Is(err, useridentity.ErrApprovalPending) {
			t.Errorf("caller %d: err = %v, want ErrApprovalPending", i, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE domain_id = $1`, e.domain.UUID()); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestConcurrentFirstLoginsOfOneEmailMakeOneUserAndTheOthersConflict(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	base := assertion("jane" + suffix())
	const callers = 6
	errs := make([]error, callers)
	results := make([]useridentity.Result, callers)
	var wg sync.WaitGroup
	for i := range callers {
		id := base
		id.Subject = fmt.Sprintf("%s-%d", base.Subject, i)
		id.Profile.Username = fmt.Sprintf("%s-%d", base.Profile.Username, i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = e.resolve(p, id)
		}()
	}
	wg.Wait()
	created := 0
	for i, err := range errs {
		switch {
		case err == nil && results[i].Kind == useridentity.KindCreated:
			created++
		case errors.Is(err, useridentity.ErrConflict):
		default:
			t.Errorf("caller %d: result %+v, err %v, want created or ErrConflict", i, results[i], err)
		}
	}
	if created != 1 {
		t.Fatalf("created = %d, want 1", created)
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE domain_id = $1`, e.domain.UUID()); n != 1 {
		t.Fatalf("users = %d, want 1", n)
	}
}

func TestAnEmailThatDiffersOnlyInCaseConflicts(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	id := assertion("kara" + suffix())
	e.existingUser(t, "kara-other"+suffix(), strings.ToUpper(id.Profile.Email), "user")
	_, err := e.resolve(p, id)
	wantErr(t, err, useridentity.ErrConflict)
}

func TestATrustedEmailMatchesWithoutRegardToCase(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("lena" + suffix())
	owner := e.existingUser(t, "lena-existing"+suffix(), strings.ToUpper(id.Profile.Email), "user")
	res, err := e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindLinked || res.UserID != owner {
		t.Fatalf("res = %+v, want linked to %v", res, owner)
	}
}

func TestConcurrentTrustedLinksOfOneUserLinkItOnce(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	base := assertion("mona" + suffix())
	owner := e.existingUser(t, "mona-existing"+suffix(), base.Profile.Email, "user")
	const callers = 6
	errs := make([]error, callers)
	results := make([]useridentity.Result, callers)
	var wg sync.WaitGroup
	for i := range callers {
		id := base
		id.Subject = fmt.Sprintf("%s-%d", base.Subject, i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = e.resolve(p, id)
		}()
	}
	wg.Wait()
	linked := 0
	for i, err := range errs {
		switch {
		case err == nil && results[i].Kind == useridentity.KindLinked && results[i].UserID == owner:
			linked++
		case errors.Is(err, useridentity.ErrDenied):
		default:
			t.Errorf("caller %d: result %+v, err %v, want linked or ErrDenied", i, results[i], err)
		}
	}
	if linked != 1 {
		t.Fatalf("linked = %d, want 1", linked)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE auth_provider_id = $1`, p.UUID()); n != 1 {
		t.Fatalf("identities = %d, want 1", n)
	}
}

func TestACreationWhoseDomainIsNotReadyIsDenied(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	if _, err := e.pool.Exec(t.Context(), `UPDATE domains SET state = 'deleted', deleted_at = now() WHERE id = $1`, e.domain.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err := e.resolve(p, assertion("nell"+suffix()))
	wantErr(t, err, useridentity.ErrDenied)
}

func TestAFullNameOverTheColumnIsCut(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	id := assertion("opal" + suffix())
	id.Profile.FullName = strings.Repeat("가", 100)
	res, err := e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	var full string
	if err := e.pool.QueryRow(t.Context(), `SELECT full_name FROM users WHERE id = $1`, res.UserID.UUID()).Scan(&full); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(full)); n != 64 {
		t.Fatalf("full name has %d characters, want 64", n)
	}
}

func TestReauthLinkAsksForTheLoginOfTheExistingAccountThenLinks(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "reauth_link"})
	id := assertion("ivy" + suffix())
	owner := e.existingUser(t, "ivy-existing"+suffix(), "ivy-existing-"+suffix()+"@example.com", "user")
	res, err := e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindLinkRequired || res.Account.Issuer != id.Issuer || res.Account.AccountName != id.Profile.Username {
		t.Fatalf("res = %+v, want link_required with the issuer and the account name", res)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities`); n != 0 {
		t.Fatalf("identities = %d before the confirmation, want 0", n)
	}
	linked, err := e.store.Link(e.ctx, useridentity.LinkInput{Provider: p, Identity: id, User: owner})
	if err != nil {
		t.Fatal(err)
	}
	if linked.Kind != useridentity.KindLinked || linked.UserID != owner {
		t.Fatalf("linked = %+v, want linked to %v", linked, owner)
	}
	res, err = e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindExisting || res.UserID != owner {
		t.Fatalf("res = %+v, want the linked user", res)
	}
}

func TestALinkExcludesASuperadminAndAUserWithAnIdentityOfTheInstance(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "reauth_link"})
	root := e.existingUser(t, "root"+suffix(), "root-"+suffix()+"@example.com", "superadmin")
	_, err := e.store.Link(e.ctx, useridentity.LinkInput{Provider: p, Identity: assertion("jon" + suffix()), User: root})
	wantErr(t, err, useridentity.ErrDenied)

	owner := e.existingUser(t, "kim"+suffix(), "kim-"+suffix()+"@example.com", "user")
	if _, err := e.store.Link(e.ctx, useridentity.LinkInput{Provider: p, Identity: assertion("kim-a" + suffix()), User: owner}); err != nil {
		t.Fatal(err)
	}
	_, err = e.store.Link(e.ctx, useridentity.LinkInput{Provider: p, Identity: assertion("kim-b" + suffix()), User: owner})
	wantErr(t, err, useridentity.ErrDenied)

	other := e.existingUser(t, "lee"+suffix(), "lee-"+suffix()+"@example.com", "user")
	taken := assertion("kim-c" + suffix())
	if _, err := e.store.Link(e.ctx, useridentity.LinkInput{Provider: p, Identity: taken, User: other}); err != nil {
		t.Fatal(err)
	}
	third := e.existingUser(t, "mia"+suffix(), "mia-"+suffix()+"@example.com", "user")
	_, err = e.store.Link(e.ctx, useridentity.LinkInput{Provider: p, Identity: taken, User: third})
	wantErr(t, err, useridentity.ErrDenied)
}

func TestLinkNeedsTheReauthLinkPolicy(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	owner := e.existingUser(t, "ned"+suffix(), "ned-"+suffix()+"@example.com", "user")
	_, err := e.store.Link(e.ctx, useridentity.LinkInput{Provider: p, Identity: assertion("ned-x" + suffix()), User: owner})
	wantErr(t, err, useridentity.ErrDenied)
}

func TestATrustedEmailLinksTheUserOfThatEmail(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	name := "olga" + suffix()
	id := assertion(name)
	owner := e.existingUser(t, "olga-existing"+suffix(), id.Profile.Email, "user")
	res, err := e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindLinked || res.UserID != owner {
		t.Fatalf("res = %+v, want linked to %v", res, owner)
	}
}

func TestAnEmailThatIsNotTrustedLinksNothing(t *testing.T) {
	e := newEnv(t)
	trusted := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	for name, c := range map[string]struct {
		p    entity.AuthProviderID
		edit func(*useridentity.Identity)
	}{
		"unverified email": {trusted, func(i *useridentity.Identity) { i.Profile.EmailVerified = false }},
		"another domain":   {trusted, func(i *useridentity.Identity) { i.Profile.Email = "x" + suffix() + "@other.example" }},
		"trust off":        {e.provider(t, spec{provisioning: "trusted_email_link", emailDomains: []string{"fake.example"}}), func(*useridentity.Identity) {}},
		"no such user":     {trusted, func(i *useridentity.Identity) { i.Profile.Email = "nobody" + suffix() + "@fake.example" }},
	} {
		id := assertion("pat" + suffix())
		e.existingUser(t, "pat-existing"+suffix(), id.Profile.Email, "user")
		c.edit(&id)
		_, err := e.resolve(c.p, id)
		if !errors.Is(err, useridentity.ErrDenied) {
			t.Errorf("%s: err = %v, want ErrDenied", name, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities`); n != 0 {
		t.Fatalf("identities = %d, want 0", n)
	}
}

func TestATrustedEmailDoesNotLinkASuperadmin(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("quin" + suffix())
	e.existingUser(t, "quin-root"+suffix(), id.Profile.Email, "superadmin")
	_, err := e.resolve(p, id)
	wantErr(t, err, useridentity.ErrDenied)
}

func TestALoginReplacesTheRefreshTokenEncrypted(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	id := assertion("rae" + suffix())
	id.RefreshToken = "refresh-1"
	if _, err := e.resolve(p, id); err != nil {
		t.Fatal(err)
	}
	stored := func() *string {
		var s *string
		if err := e.pool.QueryRow(t.Context(), `SELECT refresh_token FROM user_identities WHERE auth_provider_id = $1`, p.UUID()).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := stored()
	if first == nil || *first == "refresh-1" {
		t.Fatalf("stored = %v, want the encrypted form", first)
	}
	id.RefreshToken = "refresh-2"
	if _, err := e.resolve(p, id); err != nil {
		t.Fatal(err)
	}
	if second := stored(); second == nil || *second == *first {
		t.Fatalf("stored = %v, want a replaced token", second)
	}
	id.RefreshToken = ""
	if _, err := e.resolve(p, id); err != nil {
		t.Fatal(err)
	}
	if stored() != nil {
		t.Fatal("an empty token does not clear the stored one")
	}
}

// project makes a general project of the domain of the environment.
func (e env) project(t *testing.T) entity.ProjectID {
	t.Helper()
	policy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'general'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, e.domain.UUID(), suffix(), policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ProjectKind](id)
}

func (e env) mapGroup(t *testing.T, p entity.AuthProviderID, group string, project entity.ProjectID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO auth_provider_project_relations (auth_provider_id, group_value, project_id) VALUES ($1, $2, $3)`, p.UUID(), group, project.UUID()); err != nil {
		t.Fatal(err)
	}
}

// member returns the instance that marked the membership of the user in the project, and whether
// the membership exists.
func (e env) member(t *testing.T, project entity.ProjectID, u entity.UserID) (*uuid.UUID, bool) {
	t.Helper()
	var src *uuid.UUID
	err := e.pool.QueryRow(t.Context(), `
		SELECT em.source_auth_provider_id
		FROM entity_memberships em
		JOIN virtual_entities pv ON pv.id = em.virtual_entity_id AND pv.entity_type = 'project' AND pv.entity_id = $1
		JOIN virtual_entities uv ON uv.id = em.member_entity_id AND uv.entity_type = 'user' AND uv.entity_id = $2`,
		project.UUID(), u.UUID()).Scan(&src)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return src, true
}

func withGroups(id useridentity.Identity, groups ...string) useridentity.Identity {
	raw, err := json.Marshal(groups)
	if err != nil {
		panic(err)
	}
	id.Claims = map[string]json.RawMessage{"groups": raw}
	return id
}

func TestTheSyncAddsAndRemovesOnlyTheMembershipsOfTheInstance(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create", groupClaim: "groups"})
	other := e.provider(t, spec{provisioning: "create", groupClaim: "groups"})
	alpha, beta, keep := e.project(t), e.project(t), e.project(t)
	e.mapGroup(t, p, "alpha", alpha)
	e.mapGroup(t, p, "beta", beta)
	e.mapGroup(t, p, "keep", keep)
	e.mapGroup(t, other, "alpha", alpha)
	id := assertion("sam" + suffix())

	res, err := e.resolve(p, withGroups(id, "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	u := res.UserID
	if src, ok := e.member(t, alpha, u); !ok || src == nil || *src != p.UUID() {
		t.Fatalf("membership of alpha = %v %v, want marked with the instance", src, ok)
	}

	// The administrator puts the user in keep. The instance maps keep too but did not make it.
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		g := graph.New()
		if err := g.ProvisionGlobal(t.Context(), tx, keep.Runtime()); err != nil {
			return err
		}
		return pipeline.NewRoster(g).Enroll(t.Context(), tx, graph.Link{Scope: keep.Runtime(), Entity: u.Runtime()}, false)
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.resolve(p, withGroups(id, "beta", "keep")); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.member(t, alpha, u); ok {
		t.Error("the user is still in alpha: the groups do not map to it any more")
	}
	if src, ok := e.member(t, beta, u); !ok || src == nil || *src != p.UUID() {
		t.Errorf("membership of beta = %v %v, want marked with the instance", src, ok)
	}
	if src, ok := e.member(t, keep, u); !ok || src != nil {
		t.Errorf("membership of keep = %v %v, want present and not marked: the administrator made it", src, ok)
	}

	if _, err := e.resolve(p, withGroups(id)); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.member(t, beta, u); ok {
		t.Error("the user is still in beta after a login with no groups")
	}
	if _, ok := e.member(t, keep, u); !ok {
		t.Error("the sync removed the membership of keep, which the instance did not make")
	}
}

func TestTheSyncSkipsProjectsOfAnotherDomainAndAnInstanceWithoutAGroupClaim(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create", groupClaim: "groups"})
	noClaim := e.provider(t, spec{provisioning: "create"})
	otherDomain := newDomain(t, e.pool)
	var id uuid.UUID
	policy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'general'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, otherDomain.UUID(), suffix(), policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	abroad := entity.NewID[entity.ProjectKind](id)
	home := e.project(t)
	e.mapGroup(t, p, "alpha", abroad)
	e.mapGroup(t, p, "alpha", home)
	e.mapGroup(t, noClaim, "alpha", home)

	res, err := e.resolve(p, withGroups(assertion("tia"+suffix()), "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := e.member(t, abroad, res.UserID); ok {
		t.Error("the user is in a project of another domain")
	}
	if _, ok := e.member(t, home, res.UserID); !ok {
		t.Error("the user is not in the project of its domain")
	}
	res, err = e.resolve(noClaim, withGroups(assertion("uma"+suffix()), "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := e.member(t, home, res.UserID); ok {
		t.Error("an instance with no group claim synced a membership")
	}
}

func TestAnInvalidIdentityIsRefusedBeforeTheTransaction(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	_, err := e.resolve(p, useridentity.Identity{Issuer: "https://idp.example"})
	wantErr(t, err, useridentity.ErrInvalidIdentity)
}

func TestTheStoreIsAResolver(t *testing.T) {
	var _ useridentity.Resolver = (*useridentitystore.Store)(nil)
}

func TestTheSyncGrantsAndTakesBackTheRolesOfTheProject(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create", groupClaim: "groups"})
	alpha := e.project(t)
	e.mapGroup(t, p, "alpha", alpha)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('project', $1) ON CONFLICT DO NOTHING`, alpha.UUID()); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, scope_type, scope_id, auto_assign, state)
		VALUES ('r-'||$1::text, 'custom', 'project', $2, true, 'ready') RETURNING id`, suffix(), alpha.UUID()).Scan(&role)
	if err != nil {
		t.Fatal(err)
	}
	id := assertion("rita" + suffix())
	res, err := e.resolve(p, withGroups(id, "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	held := `SELECT count(*) FROM role_user_relations WHERE user_id = $1 AND role_id = $2`
	if n := e.count(t, held, res.UserID.UUID(), role); n != 1 {
		t.Fatalf("roles of the project held = %d, want 1 after the join", n)
	}
	if _, err := e.resolve(p, withGroups(id)); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.member(t, alpha, res.UserID); ok {
		t.Fatal("the user is still in alpha")
	}
	if n := e.count(t, held, res.UserID.UUID(), role); n != 0 {
		t.Fatalf("roles of the project held = %d, want 0 after the leave", n)
	}
}

// A user that the project reaches through a resource group before the login is added by the sync.
func TestTheSyncAddsAUserAResourceGroupAlreadyLinksToTheProject(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create", groupClaim: "groups"})
	alpha := e.project(t)
	e.mapGroup(t, p, "alpha", alpha)
	id := assertion("vic" + suffix())
	res, err := e.resolve(p, withGroups(id))
	if err != nil {
		t.Fatal(err)
	}
	group := entity.RuntimeID{Type: "resource_group", UUID: uuid.Must(uuid.NewV7())}
	if err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		g := graph.New()
		for _, n := range []entity.RuntimeID{alpha.Runtime(), group} {
			if err := g.ProvisionGlobal(t.Context(), tx, n); err != nil {
				return err
			}
		}
		for _, scope := range []entity.RuntimeID{alpha.Runtime(), res.UserID.Runtime()} {
			if err := g.Govern(t.Context(), tx, graph.Link{Scope: scope, Entity: group}, rbac.PermissionRead); err != nil {
				return err
			}
			if err := g.WidenShare(t.Context(), tx, graph.Link{Scope: group, Entity: scope}, rbac.PermissionRead); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := e.resolve(p, withGroups(id, "alpha")); err != nil {
		t.Fatal(err)
	}
	if src, ok := e.member(t, alpha, res.UserID); !ok || src == nil || *src != p.UUID() {
		t.Errorf("membership of alpha = %v %v, want marked with the instance", src, ok)
	}
}

func TestTheCreationIsAuditedAndMovesTheWritePosition(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "create"})
	res, err := e.resolve(p, assertion("sara"+suffix()))
	if err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_logs WHERE acted_as = $1 AND status = 'success'`, res.UserID.UUID()); n < 1 {
		t.Fatalf("audit entries of the first login = %d, want at least 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM user_write_positions WHERE user_id = $1`, res.UserID.UUID()); n != 1 {
		t.Fatalf("write positions of the user = %d, want 1", n)
	}
}

// failingCreator is a UserCreator that returns err.
type failingCreator struct{ err error }

func (c failingCreator) CreateLoginUser(context.Context, pgx.Tx, user.CreateInput) (user.User, error) {
	return user.User{}, c.err
}

func TestAFailureOfTheCreationIsDeniedOnlyWhenTheStoreRejectedTheInput(t *testing.T) {
	for name, tc := range map[string]struct {
		err      error
		want     error
		internal bool
	}{
		"invalid input":                          {err: errcode.NewEntity(user.Type(), errcode.Create, errcode.InvalidInput), want: useridentity.ErrDenied},
		"a unique violation":                     {err: errcode.NewEntity(user.Type(), errcode.Create, errcode.Conflict).Wrap(&pgconn.PgError{Code: "23505"}), want: useridentity.ErrConflict},
		"a conflict that is no unique violation": {err: errcode.NewEntity(user.Type(), errcode.Create, errcode.Conflict).WithMsg("the domain is not ready"), want: useridentity.ErrDenied},
		"not found":                              {err: errcode.NewEntity(user.Type(), errcode.Create, errcode.NotFound), want: useridentity.ErrDenied},
		"a database error":                       {err: errors.New("connection reset"), internal: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			p := e.provider(t, spec{provisioning: "create"})
			deps := e.deps
			deps.Users = failingCreator{err: tc.err}
			store, err := useridentitystore.New(deps)
			if err != nil {
				t.Fatal(err)
			}
			_, err = store.Resolve(e.ctx, useridentity.ResolveInput{Provider: p, Identity: assertion("tess" + suffix())})
			if tc.internal {
				if errors.Is(err, useridentity.ErrDenied) || errors.Is(err, useridentity.ErrConflict) || err == nil {
					t.Fatalf("err = %v, want an internal failure", err)
				}
				return
			}
			wantErr(t, err, tc.want)
		})
	}
}

func TestTwoUsersThatDifferOnlyInCaseOfTheEmailAreNotLinked(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("uma" + suffix())
	e.existingUser(t, "uma-lower"+suffix(), id.Profile.Email, "user")
	e.existingUser(t, "uma-upper"+suffix(), strings.ToUpper(id.Profile.Email), "user")
	_, err := e.resolve(p, id)
	wantErr(t, err, useridentity.ErrConflict)
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE auth_provider_id = $1`, p.UUID()); n != 0 {
		t.Fatalf("identities = %d, want 0", n)
	}
}

func TestALinkAndTheMembershipsTheSyncChangedAreAudited(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}, groupClaim: "groups"})
	alpha, beta := e.project(t), e.project(t)
	e.mapGroup(t, p, "alpha", alpha)
	e.mapGroup(t, p, "beta", beta)
	id := assertion("vera" + suffix())
	owner := e.existingUser(t, "vera-existing"+suffix(), id.Profile.Email, "user")
	audits := func() int {
		return e.count(t, `SELECT count(*) FROM audit_logs WHERE acted_as = $1`, owner.UUID())
	}
	if _, err := e.resolve(p, withGroups(id, "alpha")); err != nil {
		t.Fatal(err)
	}
	// The link and the addition to alpha.
	if n := audits(); n != 2 {
		t.Fatalf("audit entries after the link = %d, want 2", n)
	}
	// A login that changes nothing records no entry.
	if _, err := e.resolve(p, withGroups(id, "alpha")); err != nil {
		t.Fatal(err)
	}
	if n := audits(); n != 2 {
		t.Fatalf("audit entries after a login that changed nothing = %d, want 2", n)
	}
	// alpha is removed and beta is added.
	if _, err := e.resolve(p, withGroups(id, "beta")); err != nil {
		t.Fatal(err)
	}
	if n := audits(); n != 4 {
		t.Fatalf("audit entries after the sync = %d, want 4", n)
	}
}

func ptr[T any](v T) *T { return &v }

func TestAVerifiedEmailOfALinkedUserConfirmsItsOwnershipOnce(t *testing.T) {
	e := newEnv(t)
	trusted := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	reauth := e.provider(t, spec{provisioning: "reauth_link"})
	for name, link := range map[string]func(useridentity.Identity, entity.UserID) error{
		"trusted email link": func(id useridentity.Identity, _ entity.UserID) error {
			_, err := e.resolve(trusted, id)
			return err
		},
		"reauth link": func(id useridentity.Identity, u entity.UserID) error {
			_, err := e.store.Link(e.ctx, useridentity.LinkInput{Provider: reauth, Identity: id, User: u})
			return err
		},
	} {
		account := "olive" + suffix()
		id := assertion(account)
		u := e.existingUser(t, account, id.Profile.Email, "user")
		if _, err := e.pool.Exec(t.Context(), `UPDATE users SET email_ownership_verified = false WHERE id = $1`, u.UUID()); err != nil {
			t.Fatal(err)
		}
		if err := link(id, u); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		owned := func() bool {
			return e.count(t, `SELECT count(*) FROM users WHERE id = $1 AND email_ownership_verified AND email_verified`, u.UUID()) == 1
		}
		audits := func() int {
			return e.count(t, `SELECT count(*) FROM audit_logs WHERE description LIKE '%ownership of the email%'`)
		}
		if !owned() {
			t.Fatalf("%s: the ownership is not confirmed", name)
		}
		before := audits()
		id.Profile.EmailVerified = false
		if err := link(id, u); err != nil {
			t.Fatalf("%s again: %v", name, err)
		}
		id.Profile.EmailVerified = true
		if err := link(id, u); err != nil {
			t.Fatalf("%s once more: %v", name, err)
		}
		if !owned() || before == 0 || audits() != before {
			t.Errorf("%s: owned %v, audits %d -> %d", name, owned(), before, audits())
		}
	}
}

// heldAccount makes a user that has a password, an unverified ownership of its email, and one of
// each thing that lets a holder of the account go on without the password.
func (e env) heldAccount(t *testing.T, name, email string) entity.UserID {
	t.Helper()
	u := e.existingUser(t, name, email, "user")
	provider := e.provider(t, spec{provisioning: "deny"})
	deployment := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	if err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionGlobal(t.Context(), tx, deployment.Runtime())
	}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE users SET password = 'hash', need_password_change = true, email_ownership_verified = false WHERE id = $1`, []any{u.UUID()}},
		{`UPDATE users SET totp_key = 'key', totp_activated = true, totp_activated_at = now(), totp_last_step = 1 WHERE id = $1`, []any{u.UUID()}},
		{`INSERT INTO ssh_keypairs (user_id, public_key, is_default) VALUES ($1, 'ssh-ed25519 key', true)`, []any{u.UUID()}},
		{`INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, sha256($2), now() + interval '1 day')`, []any{u.UUID(), []byte("s-" + name)}},
		{`INSERT INTO user_tokens (user_id, kind, name, token_hash, expires_at) VALUES ($1, 'personal', 'p', sha256($2), now() + interval '1 day')`, []any{u.UUID(), []byte("p-" + name)}},
		{`INSERT INTO user_tokens (user_id, kind, name, token_hash, expires_at) VALUES ($1, 'cli', 'c', sha256($2), now() + interval '1 day')`, []any{u.UUID(), []byte("c-" + name)}},
		{`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $3) RETURNING id)
			INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at, user_id) SELECT id, sha256($2), now() + interval '1 day', $1 FROM i`,
			[]any{u.UUID(), []byte("a-" + name), deployment.UUID()}},
		{`INSERT INTO login_challenges (token_hash, start_cookie_hash, auth_provider_id, user_id, status, expires_at)
			VALUES (sha256($2), sha256($2), $3, $1, 'password_change_required', now() + interval '1 hour')`,
			[]any{u.UUID(), []byte("h-" + name), provider.UUID()}},
	} {
		if _, err := e.pool.Exec(t.Context(), q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	return u
}

// held is what a holder of an account has.
type held struct {
	password, verified                      bool
	sessions, tokens, appTokens, challenges int
	// totp counts the values of the TOTP registration that are set, the activation included.
	totp, sshKeys int
}

func (e env) held(t *testing.T, u entity.UserID) held {
	t.Helper()
	var h held
	err := e.pool.QueryRow(t.Context(), `
		SELECT password IS NOT NULL, email_ownership_verified,
			(SELECT count(*) FROM login_sessions WHERE user_id = u.id AND status = 'active'),
			(SELECT count(*) FROM user_tokens WHERE user_id = u.id AND revoked_at IS NULL),
			(SELECT count(*) FROM ingress_access_tokens WHERE user_id = u.id),
			(SELECT count(*) FROM login_challenges WHERE user_id = u.id),
			num_nonnulls(totp_key, totp_activated_at, totp_last_step) + totp_activated::int,
			(SELECT count(*) FROM ssh_keypairs WHERE user_id = u.id)
		FROM users u WHERE u.id = $1`, u.UUID()).
		Scan(&h.password, &h.verified, &h.sessions, &h.tokens, &h.appTokens, &h.challenges, &h.totp, &h.sshKeys)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// untouched is what heldAccount makes.
func untouched() held {
	return held{password: true, sessions: 1, tokens: 2, appTokens: 1, challenges: 1, totp: 4, sshKeys: 1}
}

func TestATrustedEmailDoesNotLinkAnUnverifiedAccountThatHasAnIdentity(t *testing.T) {
	e := newEnv(t)
	first := e.provider(t, spec{provisioning: "create"})
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	name := "rhea" + suffix()
	unverified := assertion(name)
	unverified.Profile.EmailVerified = false
	created, err := e.resolve(first, unverified)
	if err != nil {
		t.Fatal(err)
	}
	u := created.UserID
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET totp_key = 'key', totp_activated = true, totp_activated_at = now(), totp_last_step = 1 WHERE id = $1`, u.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO ssh_keypairs (user_id, public_key, is_default) VALUES ($1, 'ssh-ed25519 key', true)`, u.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO login_sessions (user_id, token_hash, expires_at) VALUES ($1, sha256($2), now() + interval '1 day')`, u.UUID(), []byte(name)); err != nil {
		t.Fatal(err)
	}
	row := func() string {
		var s string
		if err := e.pool.QueryRow(t.Context(), `SELECT u::text FROM users u WHERE id = $1`, u.UUID()).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before, beforeAudits := row(), e.count(t, `SELECT count(*) FROM audit_logs`)
	other := assertion(name)
	other.Subject = "other-" + name
	_, err = e.resolve(p, other)
	wantErr(t, err, useridentity.ErrOwnershipUnverified)
	wantErr(t, err, useridentity.ErrDenied)
	if after := row(); after != before {
		t.Errorf("the user changed:\n%s\n%s", before, after)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE user_id = $1`, u.UUID()); n != 1 {
		t.Errorf("identities = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM login_sessions WHERE user_id = $1 AND status = 'active'`, u.UUID()); n != 1 {
		t.Errorf("active sessions = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM ssh_keypairs WHERE user_id = $1`, u.UUID()); n != 1 {
		t.Errorf("ssh keys = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_logs`); n != beforeAudits {
		t.Errorf("audit entries = %d, want %d", n, beforeAudits)
	}
}

func TestATrustedEmailTakesOverAnUnverifiedAccountWithNoIdentity(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("sia" + suffix())
	u := e.heldAccount(t, "sia-existing"+suffix(), id.Profile.Email)
	bystander := e.heldAccount(t, "sia-other"+suffix(), "sia-other"+suffix()+"@fake.example")
	res, err := e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindLinked || res.UserID != u {
		t.Fatalf("res = %+v, want linked to %v", res, u)
	}
	if got, want := e.held(t, u), (held{verified: true}); got != want {
		t.Errorf("held = %+v, want %+v", got, want)
	}
	if got := e.held(t, bystander); got != untouched() {
		t.Errorf("another user: held = %+v, want %+v", got, untouched())
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE id = $1 AND NOT need_password_change`, u.UUID()); n != 1 {
		t.Error("the user is still asked for a new password")
	}
	if n := e.count(t, `SELECT count(*) FROM login_history WHERE user_id = $1 AND result = 'revoked_by_admin'`, u.UUID()); n != 1 {
		t.Errorf("history rows = %d, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_logs WHERE acted_as = $1 AND description LIKE '%(took over the account%'`, u.UUID()); n != 1 {
		t.Errorf("audit entries = %d, want 1", n)
	}
}

func TestATrustedEmailLinkKeepsWhatAVerifiedAccountHas(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("tess" + suffix())
	u := e.heldAccount(t, "tess-existing"+suffix(), id.Profile.Email)
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET email_ownership_verified = true WHERE id = $1`, u.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.resolve(p, id); err != nil {
		t.Fatal(err)
	}
	want := untouched()
	want.verified = true
	if got := e.held(t, u); got != want {
		t.Errorf("held = %+v, want %+v", got, want)
	}
}

func TestConcurrentTrustedLinksOfTwoInstancesTakeOverAnAccountOnce(t *testing.T) {
	e := newEnv(t)
	trusted := spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}}
	providers := []entity.AuthProviderID{e.provider(t, trusted), e.provider(t, trusted)}
	id := assertion("ursa" + suffix())
	u := e.heldAccount(t, "ursa-existing"+suffix(), id.Profile.Email)
	errs := make([]error, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.resolve(p, id)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("instance %d: %v", i, err)
		}
	}
	if got, want := e.held(t, u), (held{verified: true}); got != want {
		t.Errorf("held = %+v, want %+v", got, want)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE user_id = $1`, u.UUID()); n != 2 {
		t.Errorf("identities = %d, want 2", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_logs WHERE acted_as = $1 AND description LIKE '%(took over the account%'`, u.UUID()); n != 1 {
		t.Errorf("take overs = %d, want 1", n)
	}
}

func TestATrustedEmailLinkThatWaitsForAnEmailChangeIsDenied(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("vida" + suffix())
	u := e.heldAccount(t, "vida-existing"+suffix(), id.Profile.Email)
	change, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = change.Rollback(context.Background()) }()
	if _, err := change.Exec(t.Context(), `UPDATE users SET email = $2 WHERE id = $1`, u.UUID(), "changed-"+suffix()+"@fake.example"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.resolve(p, id)
		done <- err
	}()
	for e.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 0 {
		select {
		case err := <-done:
			t.Fatalf("the link did not wait for the change: %v", err)
		default:
		}
	}
	if err := change.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantErr(t, <-done, useridentity.ErrDenied)
	if got := e.held(t, u); got != untouched() {
		t.Errorf("held = %+v, want %+v", got, untouched())
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE user_id = $1`, u.UUID()); n != 0 {
		t.Errorf("identities = %d, want 0", n)
	}
}

// takeOverDetail is the detail of the audit entry of the take over of u, without the names of the
// instance.
func (e env) takeOverDetail(t *testing.T, u entity.UserID) string {
	t.Helper()
	var description string
	if err := e.pool.QueryRow(t.Context(), `SELECT description FROM audit_logs WHERE acted_as = $1 AND description LIKE '%(took over the account%'`, u.UUID()).Scan(&description); err != nil {
		t.Fatal(err)
	}
	_, detail, found := strings.Cut(description, ": ")
	if !found {
		t.Fatalf("description = %q, want the list of what was done", description)
	}
	return strings.TrimSuffix(detail, ")")
}

func TestTheAuditOfATakeOverNamesWhatWasRemoved(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("wren" + suffix())
	u := e.heldAccount(t, "wren-existing"+suffix(), id.Profile.Email)
	var token uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM ingress_access_tokens WHERE user_id = $1`, u.UUID()).Scan(&token); err != nil {
		t.Fatal(err)
	}
	if _, err := e.resolve(p, id); err != nil {
		t.Fatal(err)
	}
	want := "verified the ownership of the email, removed the password, removed the TOTP key, deleted SSH keys: 1, " +
		"revoked login sessions: 1, revoked tokens: 2, deleted logins in progress: 1, deleted ingress access token " + token.String()
	if got := e.takeOverDetail(t, u); got != want {
		t.Errorf("detail = %q, want %q", got, want)
	}
}

func TestTheAuditOfATakeOverOfABareAccountNamesNoRemoval(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("xena" + suffix())
	u := e.existingUser(t, "xena-existing"+suffix(), id.Profile.Email, "user")
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET email_ownership_verified = false WHERE id = $1`, u.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.resolve(p, id); err != nil {
		t.Fatal(err)
	}
	if got, want := e.takeOverDetail(t, u), "verified the ownership of the email"; got != want {
		t.Errorf("detail = %q, want %q", got, want)
	}
}

// An account an administrator made reaches the take over of a trusted email link: a
// superadmin that states the ownership unverified leaves the account with no identity, and the
// first login of the owner of the email takes it.
func TestAnAccountAnAdministratorMadeUnverifiedIsTakenOverByTheFirstTrustedLogin(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("nora" + suffix())
	password := "set-by-the-administrator"
	made, err := e.users.Create(e.admin, user.CreateInput{
		DomainID: e.domain, Email: id.Profile.Email, Username: "nora-existing" + suffix(), Password: &password, EmailOwnershipVerified: ptr(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.held(t, made.ID); got.verified || !got.password {
		t.Fatalf("held = %+v, want an unverified account with a password", got)
	}
	res, err := e.resolve(p, id)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != useridentity.KindLinked || res.UserID != made.ID {
		t.Fatalf("res = %+v, want linked to %v", res, made.ID)
	}
	if got, want := e.held(t, made.ID), (held{verified: true}); got != want {
		t.Errorf("held = %+v, want %+v", got, want)
	}
	// A second IdP of the same email no longer meets an unverified account.
	other := assertion("nora-other" + suffix())
	other.Profile.Email = id.Profile.Email
	if _, err := e.resolve(e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}}), other); err != nil {
		t.Fatalf("second link: %v", err)
	}
}

// An account a superadmin made with the default ownership keeps its password when its owner
// logs in by email.
func TestAnAccountASuperadminMadeVerifiedKeepsItsPasswordAtTheFirstTrustedLogin(t *testing.T) {
	e := newEnv(t)
	p := e.provider(t, spec{provisioning: "trusted_email_link", trustEmail: true, emailDomains: []string{"fake.example"}})
	id := assertion("olga" + suffix())
	password := "set-by-the-superadmin"
	made, err := e.users.Create(e.admin, user.CreateInput{DomainID: e.domain, Email: id.Profile.Email, Username: "olga-existing" + suffix(), Password: &password})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.resolve(p, id); err != nil {
		t.Fatal(err)
	}
	if got, want := e.held(t, made.ID), (held{password: true, verified: true}); got != want {
		t.Errorf("held = %+v, want %+v", got, want)
	}
}
