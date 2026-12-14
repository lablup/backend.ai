package main

import (
	"strings"
	"testing"
)

const goTagDirective = "directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION\n\n"

func TestCheckGQLOneOfTags(t *testing.T) {
	tests := []struct {
		name   string
		fields string
		want   string
	}{
		{
			"every field names the others",
			"  a: String @goTag(key: \"validate\", value: \"required_without_all=B C,excluded_with=B C,omitnil,min=1\")\n" +
				"  b: String @goTag(key: \"validate\", value: \"required_without_all=A C,excluded_with=A C,omitnil,min=1\")\n" +
				"  c: String @goTag(key: \"validate\", value: \"required_without_all=A B,excluded_with=A B,omitnil,min=1\")\n",
			"",
		},
		{
			"the order of the names does not matter and a camel case name matches",
			"  createdAt: String @goTag(key: \"validate\", value: \"required_without_all=Name,excluded_with=Name\")\n" +
				"  name: String @goTag(key: \"validate\", value: \"required_without_all=CreatedAt,excluded_with=CreatedAt\")\n",
			"",
		},
		{
			"a tag that spells the schema name instead of the Go name",
			"  createdAt: String @goTag(key: \"validate\", value: \"required_without_all=name,excluded_with=name\")\n" +
				"  name: String @goTag(key: \"validate\", value: \"required_without_all=createdAt,excluded_with=createdAt\")\n",
			"Thing.createdAt: `required_without_all` lists [name] but the Go names of the other fields are [Name]",
		},
		{
			"a field without a tag",
			"  a: String @goTag(key: \"validate\", value: \"required_without_all=B,excluded_with=B\")\n  b: String\n",
			"Thing.b: a field of an exactly-one input needs `required_without_all=<the other fields>`",
		},
		{
			"a field added after the tags were written",
			"  a: String @goTag(key: \"validate\", value: \"required_without_all=B,excluded_with=B\")\n" +
				"  b: String @goTag(key: \"validate\", value: \"required_without_all=A,excluded_with=A\")\n" +
				"  c: String @goTag(key: \"validate\", value: \"required_without_all=A B,excluded_with=A B\")\n",
			"Thing.a: `required_without_all` lists [B] but the Go names of the other fields are [B C]",
		},
		{
			"excluded_with missing",
			"  a: String @goTag(key: \"validate\", value: \"required_without_all=B\")\n" +
				"  b: String @goTag(key: \"validate\", value: \"required_without_all=A,excluded_with=A\")\n",
			"Thing.a: a field of an exactly-one input needs `excluded_with=<the other fields>`",
		},
		{
			"a single field takes required",
			"  a: String @goTag(key: \"validate\", value: \"required,min=1\")\n",
			"",
		},
		{
			"a single field without required",
			"  a: String @goTag(key: \"validate\", value: \"omitnil,min=1\")\n",
			"Thing.a: the only field of an exactly-one input needs `required`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			writeNewGQL(t, root, "thing.graphqls", goTagDirective+"input Thing @oneOf {\n"+tt.fields+"}\n")
			err := run([]string{"check", "--root", root})
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("check failed: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("check = %v, want a problem with %q", err, tt.want)
			}
		})
	}
}

// restOneOfSource is a request schema Order with the given properties and bounds.
func restOneOfSource(bounds, props string) string {
	return `paths:
  /v2/things:
    post:
      operationId: orderThings
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/Order'
      responses:
        "200":
          description: ok
components:
  schemas:
    Order:
      type: object
` + bounds + `      properties:
` + props
}

func TestCheckRESTOneOfTags(t *testing.T) {
	both := "      minProperties: 1\n      maxProperties: 1\n"
	prop := func(name, others string) string {
		return "        " + name + ":\n          type: string\n          x-oapi-codegen-extra-tags:\n            validate: required_without_all=" + others + ",excluded_with=" + others + "\n"
	}
	tests := []struct {
		name   string
		bounds string
		props  string
		want   string
	}{
		{"every property names the others", both, prop("created_at", "Name") + prop("name", "CreatedAt"), ""},
		{"a tag that spells the schema name instead of the Go name", both, prop("created_at", "name") + prop("name", "created_at"), "Order.created_at: `required_without_all` lists [name] but the Go names of the other fields are [Name]"},
		{"a property without a tag", both, prop("created_at", "Name") + "        name:\n          type: string\n", "Order.name: a field of an exactly-one input needs `required_without_all=<the other fields>`"},
		{"a property added after the tags were written", both, prop("created_at", "Name") + prop("name", "CreatedAt") + prop("size", "CreatedAt Name"), "Order.created_at: `required_without_all` lists [Name] but the Go names of the other fields are [Name Size]"},
		{"maxProperties without minProperties", "      maxProperties: 1\n", prop("created_at", "Name") + prop("name", "CreatedAt"), "needs minProperties: 1"},
		{"an object that is not exactly-one is not checked", "", "        name:\n          type: string\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			writeNewREST(t, root, restOneOfSource(tt.bounds, tt.props))
			err := run([]string{"check", "--root", root})
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("check failed: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("check = %v, want a problem with %q", err, tt.want)
			}
		})
	}
}

func TestCheckRESTTopLevelListBody(t *testing.T) {
	const wrap = `paths:
  /v2/things:
    post:
      operationId: createThings
      requestBody:
        content:
          application/json:
            schema:
%s
      responses:
        "200":
          description: ok
components:
  schemas:
    Names:
      type: array
      items:
        type: string
    Wrapped:
      type: object
      properties:
        names:
          type: array
          items:
            type: string
`
	tests := []struct {
		name   string
		schema string
		want   string
	}{
		{"an inline list", "              type: array\n              items:\n                type: string", "POST /v2/things: the request body (application/json) is a top-level list"},
		{"a list behind a reference", "              $ref: '#/components/schemas/Names'", "POST /v2/things: the request body (application/json) is a top-level list"},
		{"a list inside an object", "              $ref: '#/components/schemas/Wrapped'", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			writeNewREST(t, root, strings.Replace(wrap, "%s", tt.schema, 1))
			err := run([]string{"check", "--root", root})
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("check failed: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("check = %v, want a problem with %q", err, tt.want)
			}
		})
	}
}

func TestScopeInputWithOptionalFieldsRejectsAnEmptyValue(t *testing.T) {
	list := []oneOfField{
		{name: "domainIds", tag: "required_without_all=ProjectIds,omitnil,min=1"},
		{name: "projectIds", tag: "required_without_all=DomainIds,omitnil,min=1"},
	}
	if p := scopeProblems("graphql", "S", list, false); len(p) != 0 {
		t.Errorf("a complete scope was rejected: %v", p)
	}
	list[1].tag = "omitnil,min=1"
	if p := scopeProblems("graphql", "S", list, false); len(p) != 1 {
		t.Errorf("a field without required_without_all: %v", p)
	}
	single := []oneOfField{
		{name: "a", tag: "required_without_all=B"},
		{name: "b", tag: "required_without_all=A,excluded_with=A"},
	}
	if p := scopeProblems("graphql", "S", single, true); len(p) != 1 {
		t.Errorf("a single-id scope without excluded_with: %v", p)
	}
	if p := scopeProblems("openapi", "S", []oneOfField{{name: "ids"}}, false); len(p) != 1 {
		t.Errorf("an optional only field: %v", p)
	}
}
