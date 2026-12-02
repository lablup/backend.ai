package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBundleKeepsReachedSharedSchemas(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "api", "openapi", "components")
	writeFile(t, filepath.Join(shared, "Problem.yaml"), "Problem:\n  type: object\n")
	writeFile(t, filepath.Join(shared, "Unused.yaml"), "Unused:\n  type: object\n")
	writeFile(t, filepath.Join(root, "api", "openapi", "frame.yaml"), `paths:
  /v2/frames:
    get:
      responses:
        "404":
          content:
            application/problem+json:
              schema:
                $ref: '#/components/schemas/Problem'
components:
  schemas:
    Frame:
      type: object
`)
	out := filepath.Join(root, "out", "frame.yaml")
	if err := restBundle(root, filepath.Join(root, "api", "openapi"), "frame", out); err != nil {
		t.Fatal(err)
	}
	doc, err := readYAML(out)
	if err != nil {
		t.Fatal(err)
	}
	schemas := doc["components"].(object)["schemas"].(object)
	if _, ok := schemas["Problem"]; !ok {
		t.Error("the reached shared schema Problem is not copied in")
	}
	if _, ok := schemas["Frame"]; !ok {
		t.Error("the schema of the tag file is missing")
	}
	if _, ok := schemas["Unused"]; ok {
		t.Error("a shared schema no operation reaches is copied in")
	}
	if doc["openapi"] != bundleOpenAPI {
		t.Errorf("openapi = %v", doc["openapi"])
	}
}

func TestBundleErrors(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "api", "openapi")
	writeFile(t, filepath.Join(src, "empty.yaml"), "paths: {}\n")
	writeFile(t, filepath.Join(src, "dangling.yaml"), `paths:
  /v2/x:
    get:
      responses:
        "200":
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Missing'
`)
	cases := map[string]string{"no file": "none", "no paths": "empty", "undefined reference": "dangling"}
	for name, tag := range cases {
		t.Run(name, func(t *testing.T) {
			if err := restBundle(root, src, tag, filepath.Join(root, "out.yaml")); err == nil {
				t.Fatal("restBundle() error = nil, want an error")
			}
		})
	}
}
