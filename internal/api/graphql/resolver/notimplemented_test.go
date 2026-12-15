package resolver_test

import "testing"

// A field the schema declares and no Story has implemented answers `not-implemented`
// (501) and the server keeps answering. The input is validated before that.
func TestAnUnimplementedFieldAnswersNotImplemented(t *testing.T) {
	a := newAPI(t)
	const create = `mutation($i: CreateRetentionPolicyInput!) { adminCreateRetentionPolicy(input: $i) { id } }`
	const search = `query { adminRetentionPolicies { totalCount } }`
	const observed = `query { adminTransitionHistories(filter: {category: {in: [STATE, OBSERVED_STATE]}}) { totalCount } }`

	t.Run("a mutation", func(t *testing.T) {
		wantCode(t, a.admin(t, create, map[string]any{"i": map[string]any{"category": "SESSIONS", "retentionPeriodDays": 30}}), "graphql_create_not-implemented")
	})
	t.Run("a query", func(t *testing.T) {
		wantCode(t, a.admin(t, search, nil), "graphql_search_not-implemented")
	})
	t.Run("the input is validated first", func(t *testing.T) {
		wantCode(t, a.admin(t, create, map[string]any{"i": map[string]any{"category": "SESSIONS", "retentionPeriodDays": 0}}), "request_validate_bad-request")
	})
	t.Run("the observed_state records of the history", func(t *testing.T) {
		wantCode(t, a.admin(t, observed, nil), "transition-history_search_not-implemented")
	})
	t.Run("the server keeps answering", func(t *testing.T) {
		wantCode(t, a.admin(t, search, nil), "graphql_search_not-implemented")
		wantOK(t, a.admin(t, `query { adminDomains { totalCount } }`, nil))
	})
}

// The list arguments carry the rule of their `@goTag`: the scopes of an aggregate are 1 to 100, a
// list of order keys at least 1. The list answers `search`, as the page of the same field does.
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
		wantCode(t, a.admin(t, query, scopes(100)), "graphql_search_not-implemented")
	})
	t.Run("101 scopes", func(t *testing.T) {
		wantCode(t, a.admin(t, query, scopes(101)), "request_validate_bad-request")
	})
	t.Run("an empty list of order keys", func(t *testing.T) {
		wantCode(t, a.admin(t, `query { adminRetentionPolicies(orderBy: []) { totalCount } }`, nil), "request_validate_bad-request")
	})
}

// The `JSON` scalar is any JSON value, as the REST `JSON` schema: a list or a number is not a
// variable error, so the request reaches the resolver.
func TestJSONScalarTakesAnyJSONValue(t *testing.T) {
	a := newAPI(t)
	const create = `mutation($i: CreateArtifactStorageInput!) { adminCreateArtifactStorage(input: $i) { id } }`
	for name, settings := range map[string]any{"an object": map[string]any{"a": 1}, "a list": []any{1, "x"}, "a number": 3, "a string": "s"} {
		t.Run(name, func(t *testing.T) {
			in := map[string]any{"name": "n", "type": "t", "settings": settings, "storageProxyName": "p"}
			wantCode(t, a.admin(t, create, map[string]any{"i": in}), "graphql_create_not-implemented")
		})
	}
}
