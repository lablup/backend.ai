package main

import (
	"reflect"
	"strings"
	"testing"
)

func operationEntities() map[string][]string {
	return map[string][]string{
		"session":       {"Session"},
		"kernel":        {"Kernel"},
		"vfolder":       {"VFolder"},
		"access":        {"DomainResourceGroup", "Shared"},
		"session_group": {"SessionGroup", "Shared"},
	}
}

func TestClassifyByName(t *testing.T) {
	n := newNouns(operationEntities())
	query := func(name string) apiOperation { return apiOperation{api: apiGraphQL, name: name, kind: "Query"} }
	mutation := func(name string) apiOperation { return apiOperation{api: apiGraphQL, name: name, kind: "Mutation"} }
	rest := func(name, method, path string) apiOperation {
		return apiOperation{api: apiREST, name: name, method: method, path: path}
	}
	for _, c := range []struct {
		op   apiOperation
		want target
	}{
		{query("vfolder"), target{"vfolder", actionGet}},
		{query("adminVFolders"), target{"vfolder", actionSearch}},
		{query("scopedSessionsConnection"), target{"session", actionSearch}},
		{query("sessions"), target{}},
		{query("adminSession"), target{}},
		{query("adminSessionAggregate"), target{"session", actionSearch}},
		{query("scopedSessionAggregates"), target{"session", actionSearch}},
		{query("sessionAggregate"), target{}},
		{mutation("enableDomainResourceGroup"), target{"access", actionUpdate}},
		{mutation("partialBulkDisableDomainResourceGroup"), target{"access", actionUpdate}},
		{mutation("enableSessionType"), target{}},
		{mutation("aggregateSessions"), target{}},
		{rest("adminAggregateSessions", "POST", "/v2/sessions/aggregate"), target{"session", actionSearch}},
		{rest("adminAggregateSessions", "POST", "/v2/sessions/search"), target{}},
		{rest("disableSession", "POST", "/v2/sessions/{session_id}/disable"), target{"session", actionUpdate}},
		{mutation("createSession"), target{"session", actionCreate}},
		{mutation("partialBulkPurgeVFolder"), target{"vfolder", actionPurge}},
		{mutation("createMyVFolder"), target{"vfolder", actionCreate}},
		{mutation("linkDomainResourceGroup"), target{"access", actionLink}},
		{mutation("unlinkDomainResourceGroup"), target{}},
		{mutation("createSessions"), target{}},
		{mutation("updateSessionResourceGroup"), target{}},
		{mutation("updateShared"), target{}},
		{mutation("searchSessions"), target{}},
		{rest("getSession", "GET", "/v2/sessions/{session_id}"), target{"session", actionGet}},
		{rest("getSession", "POST", "/v2/sessions/{session_id}"), target{}},
		{rest("mySearchSessions", "POST", "/v2/sessions/my/search"), target{"session", actionSearch}},
		{rest("adminSearchSessionsCursor", "POST", "/v2/sessions/search/cursor"), target{"session", actionSearch}},
		{rest("searchKernelsOfSession", "POST", "/v2/sessions/{session_id}/kernels/search"), target{"kernel", actionSearch}},
		{rest("searchKernelsOfNode", "POST", "/v2/nodes/{node_id}/kernels/search"), target{}},
		{rest("searchSessions", "POST", "/v2/sessions/names"), target{}},
		{rest("deleteSession", "DELETE", "/v2/sessions/{session_id}"), target{"session", actionDelete}},
		{rest("restoreSession", "PATCH", "/v2/sessions/{session_id}"), target{}},
	} {
		got, reason := n.classify(c.op)
		if got != c.want || (got == target{}) != (reason != "") {
			t.Errorf("classify(%s %s) = %v, %q, want %v", c.op.method, c.op.name, got, reason, c.want)
		}
	}
}

func TestClassifyOperationsByTheDataFile(t *testing.T) {
	ops := []apiOperation{
		{api: apiGraphQL, name: "unlinkDomainResourceGroup", kind: "Mutation"},
		{api: apiGraphQL, name: "startSession", kind: "Mutation"},
		{api: apiGraphQL, name: "createSession", kind: "Mutation"},
	}
	defs := definitions{apiGraphQL: {"access": {actionLink: {"unlinkDomainResourceGroup"}}}}
	out, err := classifyOperations(operationEntities(), ops, defs)
	if err != nil {
		t.Fatal(err)
	}
	entry := func(name, entity, action string) operation {
		return operation{
			API: apiGraphQL, Name: name, Entity: entity, Action: action,
			Permissions: []string{}, Status: statusUnknown, Reason: noPermissions, Requirements: []requirement{},
		}
	}
	want := []operation{entry("createSession", "session", actionCreate), entry("unlinkDomainResourceGroup", "access", actionLink)}
	if !reflect.DeepEqual(out.operations, want) {
		t.Errorf("operations = %+v, want %+v", out.operations, want)
	}
	if rest := out.rest; len(rest) != 1 || rest[0].Source != apiGraphQL || rest[0].Name != "startSession" || rest[0].Reason == "" {
		t.Errorf("unclassified = %+v", out.rest)
	}
}

func TestClassifyOperationsFailsOnAWrongDefinition(t *testing.T) {
	ops := []apiOperation{{api: apiGraphQL, name: "createSession", kind: "Mutation"}}
	for want, byEntity := range map[string]map[string]map[string][]string{
		"the schema has no operation stopSession": {"session": {actionUpdate: {"stopSession"}}},
		"createSession is not needed":             {"session": {actionCreate: {"createSession"}}},
		"no entity node":                          {"node": {actionUpdate: {"createSession"}}},
		"no action stop":                          {"session": {"stop": {"createSession"}}},
		"createSession is listed twice":           {"session": {actionUpdate: {"createSession", "createSession"}}},
	} {
		_, err := classifyOperations(operationEntities(), ops, definitions{apiGraphQL: byEntity})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
