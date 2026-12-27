package main

import (
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestOwnPathProblems(t *testing.T) {
	const gql = `
type Device { id: ID! }
type Kernel { name: String! devices: [Device!] deviceSupports: [Device!] }
`
	const schemas = `
Device: {type: object, properties: {}}
DeviceList: {type: object, properties: {devices: {type: array, nullable: true, items: {$ref: '#/components/schemas/Device'}}}}
OtherList: {type: object, properties: {devices: {type: array, items: {type: string}}}}
SupportList: {type: object, properties: {device_supports: {type: array, items: {$ref: '#/components/schemas/Device'}}}}
CamelList: {type: object, properties: {deviceSupports: {type: array, items: {$ref: '#/components/schemas/Device'}}}}
OtherSupportList: {type: object, properties: {device_supports: {type: array, items: {type: string}}}}
`
	path := func(answer string) string {
		return `{/devices: {get: {responses: {"200": {content: {application/json: {schema: {$ref: '#/components/schemas/` + answer + `'}}}}}}}}`
	}
	entry := ownPathField{Type: "Kernel", Field: "devices", Path: "/devices"}
	twoWords := ownPathField{Type: "Kernel", Field: "deviceSupports", Path: "/devices"}
	for name, tc := range map[string]struct {
		entry ownPathField
		paths string
		want  string
	}{
		"listed field":  {entry, path("DeviceList"), ""},
		"no path":       {entry, `{}`, "no such path"},
		"other element": {entry, path("OtherList"), "has no property devices of [Device]"},
		"no field":      {ownPathField{Type: "Kernel", Field: "gone", Path: "/devices"}, path("DeviceList"), "no such list field"},

		"two words":                    {twoWords, path("SupportList"), ""},
		"two words, no property":       {twoWords, path("DeviceList"), "has no property device_supports of [Device]"},
		"two words, a camel case name": {twoWords, path("CamelList"), "has no property device_supports of [Device]"},
		"two words, other element":     {twoWords, path("OtherSupportList"), "has no property device_supports of [Device]"},
	} {
		t.Run(name, func(t *testing.T) {
			var paths object
			if err := yaml.Unmarshal([]byte(tc.paths), &paths); err != nil {
				t.Fatal(err)
			}
			shapes := gqlShapesOf(t, gql)
			got := ownPathProblems(shapes, restShapesOf(t, schemas), paths, []ownPathField{tc.entry})
			wantProblem(t, got, tc.want)
			if tc.want == "" && len(shapes["Kernel"].Fields) != 2 {
				t.Errorf("fields left = %v, want the listed one taken out", shapes["Kernel"].Fields)
			}
		})
	}
}

// The check skips an entry whose parent no source declares, so the parents of the repository are
// asserted here.
func TestOwnPathParentsAreDeclared(t *testing.T) {
	own, err := mergeOptional(filepath.Join("..", "..", gqlNewDir))
	if err != nil {
		t.Fatal(err)
	}
	gql := gqlShapes(own.Doc)
	for _, f := range ownPathFields() {
		if gql[f.Type] == nil {
			t.Errorf("%s.%s: GraphQL has no type %s", f.Type, f.Field, f.Type)
		}
	}
}
