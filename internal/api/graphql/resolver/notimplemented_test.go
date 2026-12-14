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
