package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/99designs/gqlgen/codegen/templates"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
)

// An exactly-one input is a GraphQL input with `@oneOf`, or a request schema with
// `minProperties: 1` and `maxProperties: 1` in OpenAPI. gqlparser does not check `@oneOf`
// for a value sent in a variable, so the server checks it with the validate tag of each
// field: `required_without_all=<the other fields>` rejects an input with no field and
// `excluded_with=<the other fields>` rejects one with two. A single field takes `required`.
// A field added later without its tag, or an old field whose tag misses the new one, fails
// the check.

// oneOfField is a field of an exactly-one input: its name in the schema and the value of
// its validate tag.
type oneOfField struct {
	name string
	tag  string
}

// goName returns the name of the Go field the generator makes of a schema name: gqlgen
// (`templates.ToGo`) for GraphQL and oapi-codegen (`codegen.SchemaNameToTypeName`) for
// OpenAPI. The validator finds a field by this exact name, so a tag lists it as it is.
func goName(lang, name string) string {
	if lang == "graphql" {
		return templates.ToGo(name)
	}
	return codegen.SchemaNameToTypeName(name)
}

// tagRuleParams returns the space separated parameters of a rule of a validate tag.
func tagRuleParams(tag, rule string) ([]string, bool) {
	for _, tok := range strings.Split(tag, ",") {
		name, val, _ := strings.Cut(tok, "=")
		if name == rule {
			return strings.Fields(val), true
		}
	}
	return nil, false
}

// oneOfProblems reports the fields of an exactly-one input whose validate tag does not
// require it when the others are absent or exclude it when another is present. where
// names the input and the schema language for the messages.
func oneOfProblems(lang, where string, fields []oneOfField) []string {
	return othersRuleProblems(lang, where, fields, ruleSet{"an exactly-one input", []string{"required_without_all", "excluded_with"}})
}

// scopeProblems reports a scope input whose fields are all optional but that has no rule against
// an empty value: with one field the field is required, with several each field needs
// `required_without_all=<the other fields>`, and a scope of single ids needs `excluded_with` too.
func scopeProblems(lang, where string, fields []oneOfField, singleIDs bool) []string {
	if len(fields) == 1 {
		return []string{fmt.Sprintf("%s: %s.%s: the only field of a scope input is optional, so `{}` is accepted: make the field required", lang, where, fields[0].name)}
	}
	rules := []string{"required_without_all"}
	if singleIDs {
		rules = append(rules, "excluded_with")
	}
	return othersRuleProblems(lang, where, fields, ruleSet{"a scope input whose fields are all optional", rules})
}

// ruleSet is the rules each field of an input needs, and what names the input for the messages.
type ruleSet struct {
	what  string
	rules []string
}

// othersRuleProblems checks that each field has each rule of the set with the Go names of the
// other fields as its parameters.
func othersRuleProblems(lang, where string, fields []oneOfField, set ruleSet) []string {
	what, rules := set.what, set.rules
	var out []string
	for _, f := range fields {
		var names, others []string
		for _, o := range fields {
			if o.name != f.name {
				names = append(names, o.name)
			}
		}
		slices.Sort(names)
		for _, n := range names {
			others = append(others, goName(lang, n))
		}
		slices.Sort(others)
		label := fmt.Sprintf("%s: %s.%s", lang, where, f.name)
		if len(others) == 0 {
			if !hasRule(f.tag, "required") {
				out = append(out, fmt.Sprintf("%s: the only field of %s needs `required` in the %s tag", label, what, tagKey))
			}
			continue
		}
		for _, rule := range rules {
			params, ok := tagRuleParams(f.tag, rule)
			if !ok {
				out = append(out, fmt.Sprintf("%s: a field of %s needs `%s=<the other fields>` in the %s tag", label, what, rule, tagKey))
				continue
			}
			got := slices.Sorted(slices.Values(params))
			if !slices.Equal(got, others) {
				out = append(out, fmt.Sprintf("%s: `%s` lists [%s] but the Go names of the other fields are [%s]", label, rule, strings.Join(params, " "), strings.Join(others, " ")))
			}
		}
	}
	return out
}

// hasRule reports whether a validate tag has the rule, with or without a parameter.
func hasRule(tag, rule string) bool {
	for _, tok := range strings.Split(tag, ",") {
		name, _, _ := strings.Cut(tok, "=")
		if name == rule {
			return true
		}
	}
	return false
}

// topLevelListProblems reports the request bodies of the paths that are a list: the
// validator checks the request object but not a list at the top, so the list goes inside
// an object.
func topLevelListProblems(paths, schemas object) []string {
	var out []string
	for _, path := range sortedKeys(paths) {
		item, _ := paths[path].(object)
		for _, m := range sortedKeys(item) {
			if !isMethod(m) {
				continue
			}
			operation, _ := item[m].(object)
			body, _ := operation["requestBody"].(object)
			content, _ := body["content"].(object)
			for _, ct := range sortedKeys(content) {
				media, _ := content[ct].(object)
				schema, _ := media["schema"].(object)
				if ref, ok := schema["$ref"].(string); ok {
					schema, _ = schemas[strings.TrimPrefix(ref, schemaRefPfx)].(object)
				}
				if schema["type"] == "array" {
					out = append(out, fmt.Sprintf("openapi: %s %s: the request body (%s) is a top-level list, which the validator does not check; put the list in a property of an object", strings.ToUpper(m), path, ct))
				}
			}
		}
	}
	return out
}

// isScopeInput reports whether the name is that of a scope input: `<Entity>Scope` or `<Entity>ScopeInput`.
func isScopeInput(name string) bool {
	return strings.HasSuffix(name, "Scope") || strings.HasSuffix(name, "ScopeInput")
}
