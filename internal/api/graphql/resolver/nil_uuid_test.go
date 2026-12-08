package resolver_test

import "testing"

// A nil UUID in a required input field is a bad request over GraphQL as it is over REST.
func TestANilUUIDInAnInputIsABadRequest(t *testing.T) {
	a := newAPI(t)
	d := a.env.Create(t, "alpha")
	reg := a.env.Registry(t, "reg").UUID().String()
	const nilID = "00000000-0000-0000-0000-000000000000"
	for name, in := range map[string]map[string]any{
		"nil domain":   {"domainId": nilID, "containerRegistryId": reg},
		"nil registry": {"domainId": idOf(d), "containerRegistryId": nilID},
	} {
		for field, mutation := range map[string]string{"link": linkMutation, "unlink": unlinkMutation} {
			t.Run(name+" "+field, func(t *testing.T) {
				wantCode(t, a.admin(t, mutation, map[string]any{"input": in}), "request_validate_bad-request")
			})
		}
	}
	t.Run("nil id of a bulk update item", func(t *testing.T) {
		r := a.admin(t, `mutation($i: [PartialBulkUpdateDomainItemInput!]!) { partialBulkUpdateDomain(input: {items: $i}) { successes { id } } }`,
			map[string]any{"i": []map[string]any{{"id": nilID, "input": map[string]any{"description": "x"}}}})
		wantCode(t, r, "request_validate_bad-request")
	})
}
