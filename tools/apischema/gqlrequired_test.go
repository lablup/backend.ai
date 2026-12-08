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
