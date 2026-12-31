package main

import (
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// wrapperFixture is a wrapper whose methods call store methods with one check each.
const wrapperFixture = `package modeldefinitionservice

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	modelcardstore "github.com/lablup/backend.ai/internal/store/api/modelcard"
)

type cardFixtureOps interface {
	Read(ctx context.Context, id entity.ModelCardID)
	Remove(ctx context.Context, id entity.ModelCardID)
	ReadAndRemove(ctx context.Context, id entity.ModelCardID)
}

type cardFixture struct{ *modelcardstore.Store }

func (c cardFixture) Read(ctx context.Context, id entity.ModelCardID) {
	_, _ = c.Store.Get(ctx, id)
}

func (c cardFixture) Remove(ctx context.Context, id entity.ModelCardID) {
	_, _ = c.Store.Purge(ctx, id)
}

func (c cardFixture) ReadAndRemove(ctx context.Context, id entity.ModelCardID) {
	_, _ = c.Store.Get(ctx, id)
	_, _ = c.Store.Purge(ctx, id)
}
`

func TestStoreChecksOfAWrapper(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const dir = "internal/service/modeldefinition"
	cfg := &packages.Config{
		Dir:     root,
		Env:     os.Environ(),
		Overlay: map[string][]byte{filepath.Join(root, dir, "card_fixture.go"): []byte(wrapperFixture)},
	}
	l, err := newLinker(cfg, []string{"./internal/domain/...", "./internal/store/api/...", "./" + dir})
	if err != nil {
		t.Fatal(err)
	}
	var ops types.Type
	for _, pkg := range l.funcs {
		if o := pkg.pkg.Types.Scope().Lookup("cardFixtureOps"); o != nil {
			ops = o.Type()
		}
	}
	if ops == nil {
		t.Fatal("the fixture is not loaded")
	}
	for name, want := range map[string]check{
		"Read":          {reqs: on(onTarget, "model_card:read")},
		"Remove":        {reqs: on(onTarget, "model_card:hard_delete")},
		"ReadAndRemove": unknownCheck(reasonSeveral),
	} {
		obj, _, _ := types.LookupFieldOrMethod(ops, true, namedOf(ops).Obj().Pkg(), name)
		fn, ok := obj.(*types.Func)
		if !ok {
			t.Fatalf("no method %s", name)
		}
		if got, _ := l.storeCheck(ops, fn); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want %+v", name, got, want)
		}
	}
}

// authorizeFixture is a store whose methods call Authorize with one Authorizer each.
const authorizeFixture = `package metricquerystore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

type authorizeStore struct{ env pipeline.Env }

func (s *authorizeStore) Whole(ctx context.Context) {
	_, _ = pipeline.Authorize(ctx, s.env, wholeFixture{})
}

func (s *authorizeStore) Narrowed(ctx context.Context) {
	_, _ = pipeline.Authorize(ctx, s.env, narrowedFixture{})
}

func (s *authorizeStore) Referring(ctx context.Context) {
	_, _ = pipeline.Authorize(ctx, s.env, referringFixture{})
}

func (s *authorizeStore) Monitored(ctx context.Context) {
	_, _ = pipeline.Authorize(ctx, s.env, monitorFixture{})
}

type wholeFixture struct{}

func (wholeFixture) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: rbac.ScopeOp{Operation: rbac.Operation{EntityType: "session", Permission: rbac.PermissionRead}}}
}

func (wholeFixture) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (wholeFixture) Read(context.Context, pgx.Tx, pipeline.Readable) (int, error) { return 0, nil }

type narrowedFixture struct{ wholeFixture }

func (narrowedFixture) Candidates() pipeline.Candidates { return pipeline.Candidates{} }

type referringFixture struct{ wholeFixture }

func (referringFixture) References() []rbac.Requirement {
	return []rbac.Requirement{rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: rbac.Operation{EntityType: "image", Permission: rbac.PermissionRead}}}}
}

func (referringFixture) AlwaysReferenced() []rbac.SingleOp {
	return []rbac.SingleOp{{Operation: rbac.Operation{EntityType: "vfolder", Permission: rbac.PermissionRead}}}
}

type monitorFixture struct{ wholeFixture }

func (monitorFixture) Requirement() rbac.Requirement {
	return rbac.MonitorReadRequirement{Op: rbac.MonitorReadOp{Operation: rbac.Operation{EntityType: "agent", Permission: rbac.PermissionRead}}}
}
`

func TestStoreChecksOfAuthorize(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const dir = "internal/store/api/metricquery"
	cfg := &packages.Config{
		Dir:     root,
		Env:     os.Environ(),
		Overlay: map[string][]byte{filepath.Join(root, dir, "authorize_fixture.go"): []byte(authorizeFixture)},
	}
	l, err := newLinker(cfg, []string{"./internal/domain/...", "./" + dir})
	if err != nil {
		t.Fatal(err)
	}
	var store types.Type
	for _, pkg := range l.funcs {
		if o := pkg.pkg.Types.Scope().Lookup("authorizeStore"); o != nil {
			store = types.NewPointer(o.Type())
		}
	}
	if store == nil {
		t.Fatal("the fixture is not loaded")
	}
	narrowed := unknownCheck(reasonRows)
	narrowed.filter = true
	for name, want := range map[string]check{
		"Whole":     {reqs: on(onScope, "session:read")},
		"Narrowed":  narrowed,
		"Referring": {reqs: on(onScope, "session:read")},
		"Monitored": unknownCheck(reasonMonitor),
	} {
		obj, _, _ := types.LookupFieldOrMethod(store, true, namedOf(store).Obj().Pkg(), name)
		fn, ok := obj.(*types.Func)
		if !ok {
			t.Fatalf("no method %s", name)
		}
		if got, _ := l.storeCheck(store, fn); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want %+v", name, got, want)
		}
	}
}

// on is the requirements of the permissions on one thing, without a scope type.
func on(what string, perms ...string) []requirement {
	out := make([]requirement, len(perms))
	for i, p := range perms {
		out[i] = requirement{Permission: p, On: what}
	}
	return out
}

func TestRequiredOnFollowsTheRequirement(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const file = "internal/store/api/user/ops.go"
	source, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	const scoped = "return rbac.ScopeRequirement{Op: user.CreateOperation(), Scopes: []entity.RuntimeID{w.in.DomainID.Runtime()}}"
	const global = "return rbac.GlobalRequirement{Op: rbac.GlobalOp{Operation: user.CreateOperation().Operation}}"
	if !strings.Contains(string(source), scoped) {
		t.Fatalf("%s has no %s", file, scoped)
	}
	for name, c := range map[string]struct {
		source string
		want   requirement
	}{
		"scope":  {string(source), requirement{Permission: "user:create", On: onScope, ScopeType: "domain"}},
		"global": {strings.Replace(string(source), scoped, global, 1), requirement{Permission: "user:create", On: onGlobal}},
	} {
		cfg := &packages.Config{
			Dir:     root,
			Env:     os.Environ(),
			Overlay: map[string][]byte{filepath.Join(root, file): []byte(c.source)},
		}
		l, err := newLinker(cfg, []string{"./internal/domain/...", "./internal/store/api/user"})
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(l.stores, func(s types.Type) bool {
			return namedOf(s).Obj().Pkg().Path() == storeDir+"user" && namedOf(s).Obj().Name() == "Store"
		})
		if i < 0 {
			t.Fatal("the user store is not loaded")
		}
		recv := types.NewPointer(l.stores[i])
		obj, _, _ := types.LookupFieldOrMethod(recv, true, namedOf(recv).Obj().Pkg(), "Create")
		fn, ok := obj.(*types.Func)
		if !ok {
			t.Fatal("no method Create")
		}
		got, _ := l.storeCheck(recv, fn)
		if !slices.Contains(got.reqs, c.want) {
			t.Errorf("%s: %+v, want %+v among them", name, got, c.want)
		}
	}
}

// checkPermissions compares operations of the repository with the checks of their store
// methods.
func checkPermissions(t *testing.T, s structure) {
	t.Helper()
	got := make(map[[2]string]operation, len(s.Operations))
	for _, o := range s.Operations {
		if (o.Status == statusCandidate) != (o.Reason == "") {
			t.Errorf("%s %s: status %s with reason %q", o.API, o.Name, o.Status, o.Reason)
		}
		got[[2]string{o.API, o.Name}] = o
		if !slices.Equal(permissionNames(o.Requirements), o.Permissions) {
			t.Errorf("%s %s: requirements %+v for the permissions %v", o.API, o.Name, o.Requirements, o.Permissions)
		}
	}
	type result struct {
		perms  []string
		reason string
	}
	is := func(perms ...string) result { return result{perms: perms} }
	unknown := func(reason string) result { return result{perms: []string{}, reason: reason} }
	for _, c := range []struct {
		api, name string
		want      result
	}{
		{apiGraphQL, "updateSessionTemplate", is("session_template:update")},
		{apiREST, "updateSessionTemplate", is("session_template:update")},
		{apiGraphQL, "createSessionTemplate", is("session_template:create")},
		// The read of the image is that of AlwaysReferenced.
		{apiGraphQL, "createSession", is("image:read", "session:create")},
		{apiREST, "createSession", is("image:read", "session:create")},
		{apiGraphQL, "partialBulkCreateSession", is("image:read", "session:create")},
		{apiREST, "partialBulkCreateSession", is("image:read", "session:create")},
		{apiGraphQL, "deleteSessionTemplate", is("session_template:soft_delete")},
		{apiREST, "purgeSessionTemplate", is("session_template:hard_delete")},
		{apiGraphQL, "partialBulkRestoreSessionTemplate", is("session_template:update")},
		{apiREST, "updateResourceGroup", is("resource_group:update")},
		{apiREST, "searchUsableResourceGroupsOfProject", is("project:read")},
		{apiGraphQL, "linkDomainResourceGroup", is("domain:create", "resource_group:create")},
		{apiGraphQL, "adminDomainFairShares", unknown(reasonStatic)},
		{apiGraphQL, "kernel", unknown(reasonRows)},
		{apiGraphQL, "publicMetricPresets", unknown(reasonNoCheck)},
		// The store is wrapped by a type that embeds it.
		{apiGraphQL, "updateModelCard", is("model_card:update")},
		{apiREST, "createModelCard", is("model_card:create", "vfolder:read")},
		// The write goes through a service, and its References() cannot be read.
		{apiGraphQL, "createModelDeployment", unknown(reasonStatic)},
		{apiREST, "addModelRevision", unknown(reasonStatic)},
	} {
		o := got[[2]string{c.api, c.name}]
		if have := (result{perms: o.Permissions, reason: o.Reason}); !reflect.DeepEqual(have, c.want) {
			t.Errorf("%s %s = %+v, want %+v", c.api, c.name, have, c.want)
		}
	}
	scoped := func(perm, scopeType string) requirement {
		return requirement{Permission: perm, On: onScope, ScopeType: scopeType}
	}
	for _, c := range []struct {
		api, name string
		want      []requirement
	}{
		{apiGraphQL, "adminUsers", on(onGlobal, "user:read")},
		{apiGraphQL, "scopedUsers", on(onScope, "user:read")},
		{apiGraphQL, "createUser", []requirement{scoped("user:create", "domain")}},
		{apiGraphQL, "createSession", []requirement{on(onTarget, "image:read")[0], scoped("session:create", "")}},
		{apiREST, "createModelCard", []requirement{scoped("model_card:create", "project"), on(onTarget, "vfolder:read")[0]}},
		{apiGraphQL, "linkDomainResourceGroup", on(onTarget, "domain:create", "resource_group:create")},
	} {
		if have := got[[2]string{c.api, c.name}].Requirements; !reflect.DeepEqual(have, c.want) {
			t.Errorf("%s %s requires %+v, want %+v", c.api, c.name, have, c.want)
		}
	}
}

func TestWithoutPreparation(t *testing.T) {
	read := check{reqs: on(onTarget, "session:read")}
	prepare := check{reason: reasonNoCheck, public: true}
	for name, c := range map[string]struct {
		in   []check
		want []check
	}{
		"before a gated call":         {[]check{prepare, read}, []check{read}},
		"before a call not read":      {[]check{prepare, unknownCheck(reasonStatic)}, []check{unknownCheck(reasonStatic)}},
		"alone":                       {[]check{prepare}, []check{prepare}},
		"with a call with no gate":    {[]check{prepare, unknownCheck(reasonNoCheck)}, []check{prepare, unknownCheck(reasonNoCheck)}},
		"a call with no gate is kept": {[]check{unknownCheck(reasonNoCheck), read}, []check{unknownCheck(reasonNoCheck), read}},
	} {
		if got := withoutPreparation(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestCombine(t *testing.T) {
	read := check{reqs: on(onGlobal, "session:read")}
	both := check{reqs: on(onGlobal, "domain:read", "session:read")}
	inScope := func(scopeType string) check {
		return check{reqs: []requirement{{Permission: "session:read", On: onScope, ScopeType: scopeType}}}
	}
	for name, c := range map[string]struct {
		in   []check
		want check
	}{
		"no call":          {nil, unknownCheck(reasonStatic)},
		"the same checks":  {[]check{read, read}, read},
		"different checks": {[]check{read, both}, unknownCheck(reasonSeveral)},
		"an unknown check": {[]check{read, unknownCheck(reasonSelf)}, unknownCheck(reasonSelf)},
		"the first reason": {[]check{unknownCheck(reasonStatic), unknownCheck(reasonSuperadmin)}, unknownCheck(reasonSuperadmin)},
		"all of one check": {[]check{both}, both},
		"different on":     {[]check{read, inScope("project")}, check{reqs: on("", "session:read")}},
		"three different":  {[]check{read, inScope(""), read}, check{reqs: on("", "session:read")}},
		"different scopes": {[]check{inScope("user"), inScope("project")}, inScope("")},
	} {
		if got := combine(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
