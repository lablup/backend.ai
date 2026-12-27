package main

import (
	"go/types"
	"os"
	"path/filepath"
	"reflect"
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
		"Read":          {perms: []string{"model_card:read"}},
		"Remove":        {perms: []string{"model_card:hard_delete"}},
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

// checkPermissions compares operations of the repository with the checks of their store
// methods.
func checkPermissions(t *testing.T, s structure) {
	t.Helper()
	got := make(map[[2]string]check, len(s.Operations))
	for _, o := range s.Operations {
		if (o.Status == statusCandidate) != (o.Reason == "") {
			t.Errorf("%s %s: status %s with reason %q", o.API, o.Name, o.Status, o.Reason)
		}
		got[[2]string{o.API, o.Name}] = check{perms: o.Permissions, reason: o.Reason}
	}
	is := func(perms ...string) check { return check{perms: perms} }
	unknown := func(reason string) check { return check{perms: []string{}, reason: reason} }
	for _, c := range []struct {
		api, name string
		want      check
	}{
		{apiGraphQL, "updateSessionTemplate", is("session_template:update")},
		{apiREST, "updateSessionTemplate", is("session_template:update")},
		{apiGraphQL, "createSessionTemplate", is("session_template:create")},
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
		if have := got[[2]string{c.api, c.name}]; !reflect.DeepEqual(have, c.want) {
			t.Errorf("%s %s = %+v, want %+v", c.api, c.name, have, c.want)
		}
	}
}

func TestCombine(t *testing.T) {
	read := check{perms: []string{"session:read"}}
	both := check{perms: []string{"domain:read", "session:read"}}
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
	} {
		if got := combine(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
