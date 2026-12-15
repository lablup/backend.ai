package main

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestAdminGQLNames(t *testing.T) {
	const types = "type DomainPage { items: [String!]! }\ntype Domain { id: String }\n"
	cases := []struct {
		name, src, want string
	}{
		{"a search", "extend type Query { adminDomains(limit: Int): DomainPage! }", ""},
		{"a connection search", "extend type Query { adminDomains: DomainConnection! }", ""},
		{"an aggregate", "extend type Query { adminDomainAggregate: DomainAggregate! }", ""},
		{"a scoped name", "type Mutation { purgeDomain(id: String!): Domain! }", ""},
		{"a name that only starts with admin", "type Query { administrators: Domain }", ""},
		{"a create", "type Mutation { adminCreateDomain(input: String!): Domain! }", ""},
		{"a mutation by id", "type Mutation { adminPurgeDomain(id: String!): Domain! }", "Mutation.adminPurgeDomain"},
		{"a bulk mutation in an extension", "extend type Mutation { adminPartialBulkPurgeDomain(input: String!): Domain! }", "Mutation.adminPartialBulkPurgeDomain"},
		{"a create as a query", "type Query { adminCreateDomain: Domain }", "Query.adminCreateDomain"},
		{"a query that is not a search", "type Query { adminDomain(id: String!): Domain }", "Query.adminDomain"},
		{"a query with a scoped sibling", "extend type Query { adminDomainResult(id: String!): Domain scopedDomainResult(id: String!): Domain }", ""},
		{"a query with a plain sibling", "extend type Query { domainLimits: Domain adminDomainLimits: Domain }", ""},
		{"a preview", "type Query { adminDomainPreview(input: String!): Domain }", ""},
		{"an enable by name", "type Mutation { adminEnableDomainType(name: String!): Domain! }", ""},
		{"a disable by name", "type Mutation { adminDisableDomainType(name: String!): Domain! }", ""},
		{"an enable as a query", "type Query { adminEnableDomainType(name: String!): Domain! }", "Query.adminEnableDomainType"},
		{"a get with a plain sibling", "extend type Query { domain(id: String!): Domain adminDomain(id: String!): Domain }", "Query.adminDomain"},
		{"a purge with a plain sibling", "extend type Mutation { purgeDomain(id: String!): Domain! adminPurgeDomain(id: String!): Domain! }", "Mutation.adminPurgeDomain"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, err := parseGQL("test.graphqls", []byte(types+c.src))
			if err != nil {
				t.Fatal(err)
			}
			wantProblem(t, adminGQLProblems(doc), c.want)
		})
	}
}

func TestAdminRESTNames(t *testing.T) {
	cases := []struct {
		name, id, want string
	}{
		{"a search", "adminSearchDomains", ""},
		{"an aggregate", "adminAggregateDomains", ""},
		{"a create", "adminCreateDomain", ""},
		{"a scoped name", "purgeDomain", ""},
		{"a name that only starts with admin", "administrators", ""},
		{"a purge by id", "adminPurgeDomain", "operationId adminPurgeDomain"},
		{"a read", "adminGetDomain", "operationId adminGetDomain"},
		{"a preview", "adminPreviewDomain", ""},
		{"an enable by name", "adminEnableDomainType", ""},
		{"a disable by name", "adminDisableDomainType", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var paths object
			src := "/v2/domains:\n  post:\n    operationId: " + c.id + "\n"
			if err := yaml.Unmarshal([]byte(src), &paths); err != nil {
				t.Fatal(err)
			}
			wantProblem(t, adminRESTProblems(paths), c.want)
		})
	}
}

func TestAdminRESTSiblings(t *testing.T) {
	cases := []struct {
		name, src, want string
	}{
		{"a scoped sibling", "/a:\n  post:\n    operationId: adminExecuteDomain\n/b:\n  post:\n    operationId: scopedExecuteDomain\n", ""},
		{"a plain sibling", "/a:\n  post:\n    operationId: adminEffectiveLimits\n/b:\n  post:\n    operationId: effectiveLimits\n", ""},
		{"no sibling", "/a:\n  post:\n    operationId: adminExecuteDomain\n", "operationId adminExecuteDomain"},
		{"a purge with a plain sibling", "/a:\n  post:\n    operationId: adminPurgeDomain\n/b:\n  post:\n    operationId: purgeDomain\n", "operationId adminPurgeDomain"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var paths object
			if err := yaml.Unmarshal([]byte(c.src), &paths); err != nil {
				t.Fatal(err)
			}
			wantProblem(t, adminRESTProblems(paths), c.want)
		})
	}
}

func TestAdminFormNeedsNoIDInThePath(t *testing.T) {
	cases := []struct {
		name, src, want string
	}{
		{"a plain sibling without an id", "/a:\n  post:\n    operationId: adminEffectiveLimits\n/b:\n  post:\n    operationId: effectiveLimits\n", ""},
		{"a plain sibling of an operation on an id", "/a/{id}/x:\n  post:\n    operationId: adminRunDomain\n/b/{id}/x:\n  post:\n    operationId: runDomain\n", "operationId adminRunDomain"},
		{"a scoped sibling of an operation on an id", "/a/{id}/x:\n  post:\n    operationId: adminRunDomain\n/b/{id}/x:\n  post:\n    operationId: scopedRunDomain\n", ""},
		{"an enable on an id", "/a/{id}/enable:\n  post:\n    operationId: adminEnableDomain\n", "operationId adminEnableDomain"},
		{"an enable by name", "/a/{name}/enable:\n  post:\n    operationId: adminEnableDomainType\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var paths object
			if err := yaml.Unmarshal([]byte(c.src), &paths); err != nil {
				t.Fatal(err)
			}
			wantProblem(t, adminRESTProblems(paths), c.want)
		})
	}
}

func TestAdminGQLEnableNeedsNoID(t *testing.T) {
	for src, want := range map[string]string{
		"type Mutation { adminEnableDomainType(name: String!): Domain! }":        "",
		"type Mutation { adminEnableDomainType(id: String!): Domain! }":          "Mutation.adminEnableDomainType",
		"type Query { adminDomainPreview(input: String!): Domain }":              "",
		"type Query { adminDomainPreview(id: String!, input: String!): Domain }": "Query.adminDomainPreview",
	} {
		doc, err := parseGQL("test.graphqls", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		wantProblem(t, adminGQLProblems(doc), want)
	}
}
