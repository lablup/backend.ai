package main

import "testing"

func TestConfigHash(t *testing.T) {
	const base = `
linters:
  enable: [revive]
  settings:
    revive: {rules: [{name: argument-limit, arguments: [4]}]}
  exclusions:
    generated: strict
    rules: [{path: ^tools/, linters: [revive]}]
formatters:
  exclusions: {paths: [a]}
`
	tests := []struct {
		name   string
		config string
		same   bool
	}{
		{
			name: "other linters.exclusions, comments and key order",
			config: `
# a comment
formatters:
  exclusions: {paths: [a]}
linters:
  settings:
    revive: {rules: [{name: argument-limit, arguments: [4]}]}
  enable: [revive]
`,
			same: true,
		},
		{
			name: "another linter setting",
			config: `
linters:
  enable: [revive]
  settings:
    revive: {rules: [{name: argument-limit, arguments: [5]}]}
formatters:
  exclusions: {paths: [a]}
`,
		},
		{
			name: "another formatters.exclusions",
			config: `
linters:
  enable: [revive]
  settings:
    revive: {rules: [{name: argument-limit, arguments: [4]}]}
formatters:
  exclusions: {paths: [b]}
`,
		},
	}
	want, err := configHash([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := configHash([]byte(tt.config))
			if err != nil {
				t.Fatal(err)
			}
			if (got == want) != tt.same {
				t.Errorf("same hash = %t, want %t", got == want, tt.same)
			}
		})
	}
}

func TestConfigHashError(t *testing.T) {
	tests := map[string]string{
		"empty":         "",
		"empty mapping": "{}",
		"not a mapping": "- a\n",
		"broken":        "linters: [\n",
		"two documents": "a: 1\n---\nb: 2\n",
	}
	for name, config := range tests {
		t.Run(name, func(t *testing.T) {
			if hash, err := configHash([]byte(config)); err == nil {
				t.Errorf("configHash = %q, want an error", hash)
			}
		})
	}
}
