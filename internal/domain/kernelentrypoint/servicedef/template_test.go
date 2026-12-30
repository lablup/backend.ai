package servicedef

import (
	"slices"
	"testing"
)

// The expected values of the two tests below are what ServiceArgumentInterpolator(variables,
// LEGACY_DELIMITERS).apply and shlex.split of main (eaf5ea2b89) return, extracted as described at
// TestJupyterAsMain.
func TestApplyAsMain(t *testing.T) {
	vars := variables{"host": {Text: "h"}, "ports": {List: []string{"11001", "11002"}}}
	for in, want := range map[string]string{
		"host = {host}, port = {ports[1]}":         "host = h, port = 11002",
		"host = ${{ host }}, port = ${{ports[0]}}": "host = h, port = 11001",
		"$HOME ${HOME/a/${b}}":                     "$HOME ${HOME/a/${b}}",
		"{ host\n} é{host}é":                       "h éhé",
		"{ho\nst}":                                 "{ho\nst}",
		"{{host}":                                  "",
		"{host} {}":                                "",
		"{ports[2]}":                               "",
		`{"a": 1}`:                                 "",
	} {
		got, err := vars.apply(in)
		if (want == "") != (err != nil) || got != want {
			t.Errorf("apply(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}

func TestSplitAsMain(t *testing.T) {
	for in, want := range map[string][]string{
		"python service.py --flag 'a b'": {"python", "service.py", "--flag", "a b"},
		`a "b \" \\ \n" c\ d ""`:         {"a", `b " \ \n`, "c d", ""},
		"a#b\t\n 'c\\'d":                 {"a#b", `c\d`},
		`a'b'"c"`:                        {"abc"},
		"'a":                             nil,
		`a\`:                             nil,
	} {
		got, err := split(in)
		if (want == nil) != (err != nil) || !slices.Equal(got, want) {
			t.Errorf("split(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}
