package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tagSource is a tag file with one request schema; prop is the property under test.
func tagSource(prop string) string {
	return `paths:
  /v2/things:
    post:
      operationId: createThing
      requestBody:
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/CreateThing'
      responses:
        "201":
          description: ok
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Response'
components:
  schemas:
    CreateThing:
      type: object
      properties:
        name:
` + prop + `
    Item:
      type: object
      properties:
        label:
          type: string
    Response:
      type: object
      properties:
        label:
          type: string
          maxLength: 5
`
}

func TestCheckRESTInputTags(t *testing.T) {
	tests := []struct {
		name string
		prop string
		want string
	}{
		{"same bounds", "          type: string\n          minLength: 1\n          maxLength: 64\n          x-oapi-codegen-extra-tags:\n            validate: min=1,max=64\n", ""},
		{"omitnil is not a bound", "          type: string\n          maxLength: 64\n          x-oapi-codegen-extra-tags:\n            validate: omitnil,max=64\n", ""},
		{"len states both", "          type: string\n          minLength: 3\n          maxLength: 3\n          x-oapi-codegen-extra-tags:\n            validate: len=3\n", ""},
		{"range", "          type: integer\n          minimum: 1\n          maximum: 100\n          x-oapi-codegen-extra-tags:\n            validate: min=1,max=100\n", ""},
		{"max differs", "          type: string\n          maxLength: 64\n          x-oapi-codegen-extra-tags:\n            validate: max=65\n", "CreateThing.name: maxLength 64 differs from max=65"},
		{"maxLength without a tag", "          type: string\n          maxLength: 64\n", "CreateThing.name: maxLength 64 has no max in the validate tag"},
		{"tag without maxLength", "          type: string\n          x-oapi-codegen-extra-tags:\n            validate: max=64\n", "the validate tag has max=64 but the schema has no maxLength"},
		{"minimum differs", "          type: integer\n          minimum: 0\n          x-oapi-codegen-extra-tags:\n            validate: min=1\n", "minimum 0 differs from min=1"},
		{"list of objects without dive", "          type: array\n          items:\n            $ref: '#/components/schemas/Item'\n          x-oapi-codegen-extra-tags:\n            validate: omitnil,max=3\n          maxItems: 3\n", "a list of objects needs `dive`"},
		{"unknown rule name", "          type: string\n          x-oapi-codegen-extra-tags:\n            validate: mn=1\n", "is not usable"},
		{"parameter that is not a number", "          type: string\n          x-oapi-codegen-extra-tags:\n            validate: min=1,max=abc\n", "is not usable"},
		{"unique names an element field", "          type: array\n          items:\n            $ref: '#/components/schemas/Item'\n          x-oapi-codegen-extra-tags:\n            validate: omitnil,unique=Label,dive\n", ""},
		{"unique names a field the element lacks", "          type: array\n          items:\n            $ref: '#/components/schemas/Item'\n          x-oapi-codegen-extra-tags:\n            validate: omitnil,unique=Missing,dive\n", "is not usable"},
		{"unique after dive", "          type: array\n          items:\n            $ref: '#/components/schemas/Item'\n          x-oapi-codegen-extra-tags:\n            validate: omitnil,dive,unique=Label\n", "is not usable"},
		{"list of objects with dive", "          type: array\n          maxItems: 3\n          items:\n            $ref: '#/components/schemas/Item'\n          x-oapi-codegen-extra-tags:\n            validate: omitnil,max=3,dive\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			writeNewREST(t, root, tagSource(tt.prop))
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

func TestCheckRESTRequiredTag(t *testing.T) {
	tests := []struct {
		name string
		prop string
		want string
	}{
		{"required uuid without the tag", "          type: string\n          format: uuid\n", "needs the validate tag required"},
		{"required uuid with the tag", "          type: string\n          format: uuid\n          x-oapi-codegen-extra-tags:\n            validate: required\n", ""},
		{"required object without the tag", "          $ref: '#/components/schemas/Item'\n", "needs the validate tag required"},
		{"required object with the tag", "          $ref: '#/components/schemas/Item'\n          x-oapi-codegen-extra-tags:\n            validate: required\n", ""},
		{"required object with omitnil before required", "          $ref: '#/components/schemas/Item'\n          x-oapi-codegen-extra-tags:\n            validate: omitnil,required\n", "skips `required`"},
		{"required uuid with omitempty before required", "          type: string\n          format: uuid\n          x-oapi-codegen-extra-tags:\n            validate: omitempty,required\n", "skips `required`"},
		{"required string is left to its length rule", "          type: string\n", ""},
		{"required inline object without the tag", "          type: object\n          properties:\n            a:\n              type: string\n", "needs the validate tag required"},
		{"required inline object with the tag", "          type: object\n          properties:\n            a:\n              type: string\n          x-oapi-codegen-extra-tags:\n            validate: required\n", ""},
		{"required ref to an enum is left to its own rule", "          $ref: '#/components/schemas/Kind'\n", ""},
		{"required ref to a uuid schema without the tag", "          $ref: '#/components/schemas/Ident'\n", "needs the validate tag required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			src := strings.Replace(tagSource(tt.prop), "      type: object\n      properties:\n        name:", "      type: object\n      required:\n      - name\n      properties:\n        name:", 1)
			src = strings.Replace(src, "    Item:\n", "    Kind:\n      type: string\n      enum: [a, b]\n    Ident:\n      type: string\n      format: uuid\n    Item:\n", 1)
			writeNewREST(t, root, src)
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

// A required list inside an allOf member counts as the schema's own.
func TestCheckRESTRequiredTagInAllOf(t *testing.T) {
	src := strings.Replace(tagSource("          type: string\n          format: uuid\n"), "      type: object\n      properties:\n        name:\n          type: string\n          format: uuid\n",
		"      allOf:\n      - type: object\n        required:\n        - name\n        properties:\n          name:\n            type: string\n            format: uuid\n", 1)
	root := setup(t)
	writeNewREST(t, root, src)
	err := run([]string{"check", "--root", root})
	if err == nil || !strings.Contains(err.Error(), "needs the validate tag required") {
		t.Fatalf("check = %v, want a problem with the required tag", err)
	}
}

func TestCheckRESTInputTagsSkipResponses(t *testing.T) {
	root := setup(t)
	// Response.label states maxLength without a tag; no request body reaches it.
	writeNewREST(t, root, tagSource("          type: string\n"))
	if err := run([]string{"check", "--root", root}); err != nil {
		t.Fatalf("a response schema is not checked: %v", err)
	}
}

func TestCheckGQLInputListDives(t *testing.T) {
	list := "input Thing {\n  label: String!\n}\n\ninput CreateThing {\n  things: [Thing!] %s\n}\n"
	tests := []struct {
		name string
		tag  string
		ok   bool
	}{
		{"without a tag", "", false},
		{"tag without dive", `@goTag(key: "validate", value: "omitnil,max=3")`, false},
		{"tag of another key", `@goTag(key: "json", value: "dive")`, false},
		{"with dive", `@goTag(key: "validate", value: "omitnil,max=3,dive")`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			writeNewGQL(t, root, "thing.graphqls", `directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION`+"\n\n"+strings.Replace(list, "%s", tt.tag, 1))
			err := run([]string{"check", "--root", root})
			switch {
			case tt.ok && err != nil:
				t.Fatalf("check failed: %v", err)
			case !tt.ok && (err == nil || !strings.Contains(err.Error(), "CreateThing.things: a list of input objects needs `dive`")):
				t.Fatalf("check = %v, want the dive problem", err)
			}
		})
	}
}

func TestCheckGQLTagSyntax(t *testing.T) {
	tests := []struct {
		name string
		tag  string
		ok   bool
	}{
		{"valid", "min=1,max=64", true},
		{"unknown rule", "mn=1", false},
		{"bad parameter", "min=1,max=abc", false},
		{"valid format", "email,max=254", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			writeNewGQL(t, root, "thing.graphqls", "directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION\n\ninput CreateThing {\n  name: String! @goTag(key: \"validate\", value: \""+tt.tag+"\")\n}\n")
			err := run([]string{"check", "--root", root})
			switch {
			case tt.ok && err != nil:
				t.Fatalf("check failed: %v", err)
			case !tt.ok && (err == nil || !strings.Contains(err.Error(), "is not usable")):
				t.Fatalf("check = %v, want a tag problem", err)
			}
		})
	}
}

func TestCheckGQLUniqueNamesElementField(t *testing.T) {
	tests := []struct {
		name string
		tag  string
		ok   bool
	}{
		{"unique by a field", "min=1,unique=ID,dive", true},
		{"field the element lacks", "min=1,unique=Missing,dive", false},
		{"unique after dive", "min=1,dive,unique=ID", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := setup(t)
			writeNewGQL(t, root, "thing.graphqls", "directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION\n\ninput Thing {\n  id: String!\n}\n\ninput CreateThing {\n  things: [Thing!]! @goTag(key: \"validate\", value: \""+tt.tag+"\")\n}\n")
			err := run([]string{"check", "--root", root})
			switch {
			case tt.ok && err != nil:
				t.Fatalf("check failed: %v", err)
			case !tt.ok && (err == nil || !strings.Contains(err.Error(), "is not usable")):
				t.Fatalf("check = %v, want a tag problem", err)
			}
		})
	}
}

func TestRelaySchemaLeavesOutGoTag(t *testing.T) {
	root := setup(t)
	graphene := "type Query {\n  legacy: String\n}\n\ntype AgentNode implements Node {\n  id: ID!\n}\n\ninterface Node {\n  id: ID!\n}\n"
	if err := os.WriteFile(filepath.Join(root, gqlGrapheneSchema), []byte(graphene), 0o644); err != nil {
		t.Fatal(err)
	}
	writeNewGQL(t, root, "thing.graphqls", "directive @goTag(key: String!, value: String) on INPUT_FIELD_DEFINITION | FIELD_DEFINITION\n\ninput CreateThing {\n  name: String! @goTag(key: \"validate\", value: \"min=1\")\n}\n")
	out := filepath.Join(t.TempDir(), "relay.graphql")
	if err := run([]string{"relay-schema", "--root", root, "--out", out}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "input CreateThing") || strings.Contains(text, "goTag") {
		t.Fatalf("relay schema must keep the input and drop goTag:\n%s", text)
	}
}

// The schema sources of the frame test entity pass the same checks.
func TestFrameTestSchemasPassTheInputTagChecks(t *testing.T) {
	root := filepath.Join("..", "..")
	own, err := restMerge(filepath.Join(root, "internal/api/frametest/rest/schema"), filepath.Join(root, restNewDir, restComponents))
	if err != nil {
		t.Fatal(err)
	}
	if problems := inputTagProblems(own.Doc); len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
}

func TestTagSyntaxKeepsAMisspelledCrossFieldRule(t *testing.T) {
	for _, tag := range []string{"required_withot=A", "excluded_wiht_all=A B", "required_=A"} {
		if tagSyntaxProblem(tag, "a") == "" {
			t.Errorf("%q passed the syntax check", tag)
		}
	}
	for _, tag := range []string{"required_without_all=A B", "excluded_with=A", "omitnil,required_if=A x,min=1"} {
		if p := tagSyntaxProblem(tag, "a"); p != "" {
			t.Errorf("%q: %s", tag, p)
		}
	}
}

func TestRESTDecimalFieldNeedsTheDecimalRule(t *testing.T) {
	ref := object{"$ref": schemaRefPfx + "Decimal"}
	list := object{"type": "array", "items": ref}
	tagged := func(p object, tag string) object {
		out := object{"x-oapi-codegen-extra-tags": object{tagKey: tag}}
		for k, v := range p {
			out[k] = v
		}
		return out
	}
	if len(decimalTagProblems("S.f", ref, false)) == 0 {
		t.Error("an untagged Decimal passed")
	}
	if len(decimalTagProblems("S.f", tagged(ref, "omitnil,decimal"), false)) != 0 {
		t.Error("a tagged Decimal failed")
	}
	if len(decimalTagProblems("S.f", tagged(list, "omitnil,dive"), false)) == 0 {
		t.Error("a list of Decimal without the rule passed")
	}
	if len(decimalTagProblems("S.f", tagged(list, "omitnil,dive,decimal"), false)) != 0 {
		t.Error("a list of Decimal with the rule failed")
	}
}
