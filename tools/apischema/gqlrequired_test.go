package main

import "testing"

func TestGQLUUIDInputFieldNeedsTheRequiredTag(t *testing.T) {
	cases := []struct {
		name, field, want string
	}{
		{"no tag", `id: UUID!`, "Pair.id"},
		{"required", `id: UUID! @goTag(key: "validate", value: "required")`, ""},
		{"required among rules", `id: UUID! @goTag(key: "validate", value: "required,uuid")`, ""},
		{"omitnil skips required", `id: UUID! @goTag(key: "validate", value: "omitnil,required")`, "skips `required`"},
		{"omitempty skips required", `id: UUID! @goTag(key: "validate", value: "omitempty,required")`, "skips `required`"},
		{"a tag with no required", `id: UUID! @goTag(key: "validate", value: "omitnil")`, "Pair.id"},
		{"a tag of another key", `id: UUID! @goTag(key: "json", value: "required")`, "Pair.id"},
		{"a nullable field", `id: UUID`, ""},
		{"a field with a default", `id: UUID! = "00000000-0000-0000-0000-000000000001"`, ""},
		{"a list of UUIDs", `ids: [UUID!]!`, ""},
		{"another scalar", `name: String!`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := "directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION\nscalar UUID\ninput Pair { " + c.field + " }\n"
			doc, err := parseGQL("test.graphqls", []byte(src))
			if err != nil {
				t.Fatal(err)
			}
			wantProblem(t, gqlInputTagProblems(doc), c.want)
		})
	}
}

func TestOmitnilSkipsRequiredWithout(t *testing.T) {
	cases := []struct {
		name, tag, want string
	}{
		{"required_without alone", "required_without=Name,excluded_with=Name", ""},
		{"omitnil with a length", "omitnil,min=1,max=128,excluded_with=Name", ""},
		{"omitnil with required_without", "omitnil,required_without=Name,excluded_with=Name", "skips `required_without`"},
		{"omitempty with required_without_all", "omitempty,required_without_all=Name", "skips `required_without`"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := "directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION\nscalar UUID\ninput Pair { id: UUID = null @goTag(key: \"validate\", value: \"" + c.tag + "\") name: String = null }\n"
			doc, err := parseGQL("test.graphqls", []byte(src))
			if err != nil {
				t.Fatal(err)
			}
			wantProblem(t, gqlInputTagProblems(doc), c.want)
		})
	}
}

func TestCrossFieldRuleNamesTheGoFieldOfASibling(t *testing.T) {
	names := []string{"domainIds", "userIds", "agentId"}
	cases := []struct {
		name, lang, tag string
		bad             int
	}{
		{"gqlgen keeps Ids", "graphql", "required_without_all=UserIds,omitnil,min=1", 0},
		{"gqlgen writes ID for Id", "graphql", "required_without_all=AgentID", 0},
		{"IDs is not a gqlgen name", "graphql", "required_without_all=UserIDs DomainIDs", 2},
		{"an unknown field", "graphql", "excluded_with=Project", 1},
		{"a rule with no field", "graphql", "omitnil,min=1,max=100,unique", 0},
		{"oapi-codegen name", "openapi", "required_without_all=UserIds", 0},
	}
	for _, tc := range cases {
		if got := crossFieldNameProblems(tc.lang, "In.f", tc.tag, names); len(got) != tc.bad {
			t.Errorf("%s: %d problems, want %d: %v", tc.name, len(got), tc.bad, got)
		}
	}
}
