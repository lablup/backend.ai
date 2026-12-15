package appconfig_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

func TestFragmentCreateInputValidate(t *testing.T) {
	id := entity.NewID[entity.AppConfigDefinitionKind]([16]byte{1})
	name := "ui"
	long := strings.Repeat("a", appconfig.MaxNameLength+1)
	cases := map[string]struct {
		in      appconfig.FragmentCreateInput
		wantErr bool
	}{
		"by id":             {appconfig.FragmentCreateInput{DefinitionID: &id, Settings: []byte(`{}`)}, false},
		"by name":           {appconfig.FragmentCreateInput{Name: &name, Settings: []byte(`{"a":1}`)}, false},
		"neither":           {appconfig.FragmentCreateInput{Settings: []byte(`{}`)}, true},
		"both":              {appconfig.FragmentCreateInput{DefinitionID: &id, Name: &name, Settings: []byte(`{}`)}, true},
		"name too long":     {appconfig.FragmentCreateInput{Name: &long, Settings: []byte(`{}`)}, true},
		"settings array":    {appconfig.FragmentCreateInput{Name: &name, Settings: []byte(`[]`)}, true},
		"settings null":     {appconfig.FragmentCreateInput{Name: &name, Settings: []byte(`null`)}, true},
		"public scope type": {appconfig.FragmentCreateInput{Name: &name, Scope: &appconfig.FragmentScope{Type: appconfig.ScopePublic}, Settings: []byte(`{}`)}, true},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			if err := c.in.Validate(); (err != nil) != c.wantErr {
				t.Fatalf("Validate = %v, want error %v", err, c.wantErr)
			}
		})
	}
}

func TestFragmentUpdateInputValidate(t *testing.T) {
	cases := map[string]struct {
		in      appconfig.FragmentUpdateInput
		wantErr bool
	}{
		"settings":          {appconfig.FragmentUpdateInput{Settings: []byte(`{"a":1}`)}, false},
		"set and unset":     {appconfig.FragmentUpdateInput{Set: []byte(`{"a":1}`), Unset: []string{"b"}}, false},
		"unset only":        {appconfig.FragmentUpdateInput{Unset: []string{"b"}}, false},
		"empty":             {appconfig.FragmentUpdateInput{}, true},
		"settings with set": {appconfig.FragmentUpdateInput{Settings: []byte(`{}`), Set: []byte(`{}`)}, true},
		"null in set":       {appconfig.FragmentUpdateInput{Set: []byte(`{"a":null}`)}, true},
		"key in both":       {appconfig.FragmentUpdateInput{Set: []byte(`{"a":1}`), Unset: []string{"a"}}, true},
		"settings array":    {appconfig.FragmentUpdateInput{Settings: []byte(`[1]`)}, true},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			if err := c.in.Validate(); (err != nil) != c.wantErr {
				t.Fatalf("Validate = %v, want error %v", err, c.wantErr)
			}
		})
	}
}

func TestMergeSettings(t *testing.T) {
	cases := map[string]struct {
		layers []string
		want   string
	}{
		"none":             {nil, `{}`},
		"objects merge":    {[]string{`{"a":{"x":1,"y":2}}`, `{"a":{"y":3,"z":4}}`}, `{"a":{"x":1,"y":3,"z":4}}`},
		"array replaced":   {[]string{`{"a":[1,2]}`, `{"a":[3]}`}, `{"a":[3]}`},
		"scalar replaced":  {[]string{`{"a":1}`, `{"a":"s"}`}, `{"a":"s"}`},
		"null overrides":   {[]string{`{"a":{"x":1}}`, `{"a":null}`}, `{"a":null}`},
		"object over null": {[]string{`{"a":null}`, `{"a":{"x":1}}`}, `{"a":{"x":1}}`},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			layers := make([][]byte, len(c.layers))
			for i, l := range c.layers {
				layers[i] = []byte(l)
			}
			got, err := appconfig.MergeSettings(layers)
			if err != nil || string(got) != c.want {
				t.Fatalf("MergeSettings = %s, %v, want %s", got, err, c.want)
			}
		})
	}
}

func TestValidateMergedNames(t *testing.T) {
	many := make([]string, appconfig.MaxMergedNames+1)
	for i := range many {
		many[i] = strings.Repeat("n", i+1)
	}
	for n, c := range map[string]struct {
		names   []string
		wantErr bool
	}{
		"one":       {[]string{"a"}, false},
		"empty":     {nil, true},
		"duplicate": {[]string{"a", "b", "a"}, true},
		"too many":  {many, true},
	} {
		t.Run(n, func(t *testing.T) {
			if err := appconfig.ValidateMergedNames(c.names); (err != nil) != c.wantErr {
				t.Fatalf("ValidateMergedNames = %v, want error %v", err, c.wantErr)
			}
		})
	}
}
