package main

import (
	"reflect"
	"testing"
)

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
		// The write goes through a service that calls two store methods with the same check.
		{apiGraphQL, "createModelDeployment", is("model_deployment:create")},
		// The service calls store methods that ask different checks.
		{apiGraphQL, "createDeployment", unknown(reasonSeveral)},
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
