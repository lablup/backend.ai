package resolver_test

import "testing"

// A field whose Ops the app did not wire answers `not-implemented` (501) and the server keeps
// answering: `newAPI` wires no session Ops. The input is validated before that.
func TestAFieldOfAnUnwiredOpsAnswersNotImplemented(t *testing.T) {
	a := newAPI(t)
	const create = `mutation($i: CreateRetentionPolicyInput!) { adminCreateRetentionPolicy(input: $i) { id } }`
	const stop = `mutation($id: UUID!) { stopSession(id: $id) { id } }`
	const search = `query($s: [SessionAggregateScope!]!) { scopedSessionAggregates(scope: $s) { error } }`
	scope := map[string]any{"s": []any{map[string]any{"domainId": newID()}}}

	t.Run("a mutation", func(t *testing.T) {
		wantCode(t, a.admin(t, stop, map[string]any{"id": newID()}), "session_read_not-implemented")
	})
	t.Run("a query", func(t *testing.T) {
		wantCode(t, a.admin(t, search, scope), "session_read_not-implemented")
	})
	t.Run("the input is validated first", func(t *testing.T) {
		wantCode(t, a.admin(t, create, map[string]any{"i": map[string]any{"category": "SESSIONS", "retentionPeriodDays": 0}}), "request_validate_bad-request")
	})
	t.Run("the server keeps answering", func(t *testing.T) {
		wantCode(t, a.admin(t, search, scope), "session_read_not-implemented")
		wantOK(t, a.admin(t, `query { adminDomains { totalCount } }`, nil))
	})
}

// The list arguments carry the rule of their `@goTag`: the scopes of an aggregate are 1 to 100, a
// list of order keys at least 1. 100 scopes pass the check and reach the resolver, which answers
// not implemented because `newAPI` wires no session Ops.
func TestListArgumentsKeepTheirBounds(t *testing.T) {
	a := newAPI(t)
	const query = `query($s: [SessionAggregateScope!]!) { scopedSessionAggregates(scope: $s) { error } }`
	scopes := func(n int) map[string]any {
		list := make([]any, n)
		for i := range list {
			list[i] = map[string]any{"domainId": newID()}
		}
		return map[string]any{"s": list}
	}
	t.Run("an empty list", func(t *testing.T) {
		wantCode(t, a.admin(t, query, scopes(0)), "request_validate_bad-request")
	})
	t.Run("100 scopes", func(t *testing.T) {
		wantCode(t, a.admin(t, query, scopes(100)), "session_read_not-implemented")
	})
	t.Run("101 scopes", func(t *testing.T) {
		wantCode(t, a.admin(t, query, scopes(101)), "request_validate_bad-request")
	})
	t.Run("an empty list of order keys", func(t *testing.T) {
		wantCode(t, a.admin(t, `query { adminRetentionPolicies(orderBy: []) { totalCount } }`, nil), "request_validate_bad-request")
	})
}

// The `JSON` scalar is any JSON value, as the REST `JSON` schema: a list or a number is not a
// variable error, so the request reaches the store, which refuses the unknown storage type.
func TestJSONScalarTakesAnyJSONValue(t *testing.T) {
	a := newAPI(t)
	const create = `mutation($i: CreateArtifactStorageInput!) { adminCreateArtifactStorage(input: $i) { id } }`
	for name, settings := range map[string]any{"an object": map[string]any{"a": 1}, "a list": []any{1, "x"}, "a number": 3, "a string": "s"} {
		t.Run(name, func(t *testing.T) {
			in := map[string]any{"name": "n", "type": "t", "settings": settings, "storageProxyName": "p"}
			wantCode(t, a.admin(t, create, map[string]any{"i": in}), "entityext_create_bad-request")
		})
	}
}
