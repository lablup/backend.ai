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
		{"a scoped name", "type Mutation { purgeDomain(id: String!): Domain! }", ""},
		{"a name that only starts with admin", "type Query { administrators: Domain }", ""},
		{"a mutation", "type Mutation { adminPurgeDomain(id: String!): Domain! }", "Mutation.adminPurgeDomain"},
		{"a mutation in an extension", "extend type Mutation { adminCreateDomain: Domain! }", "Mutation.adminCreateDomain"},
		{"a query that is not a search", "type Query { adminDomain(id: String!): Domain }", "Query.adminDomain"},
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
		{"a scoped name", "purgeDomain", ""},
		{"a name that only starts with admin", "administrators", ""},
		{"a write", "adminPurgeDomain", "operationId adminPurgeDomain"},
		{"a read", "adminGetDomain", "operationId adminGetDomain"},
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
