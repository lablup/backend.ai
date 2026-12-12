package implementation_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/implshape"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/implementation"
)

type dockerSettings struct {
	URL      string   `json:"url" desc:"Registry URL"`
	Insecure bool     `json:"insecure,omitempty"`
	Project  string   `json:"project,omitempty"`
	Retries  int      `json:"retries,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Proxy    *proxy   `json:"proxy,omitempty"`
}

type proxy struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type dockerSecret struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// behavior is the behavior type of the test entity kind.
type behavior interface{ Ping() string }

type pinger string

func (p pinger) Ping() string { return string(p) }

func dockerShape(t *testing.T) implementation.Shape {
	t.Helper()
	s, err := implshape.NewStruct(func(v dockerSettings) implementation.FieldErrors {
		if v.Retries < 0 {
			return implementation.FieldErrors{{Path: "retries", Msg: "must not be negative"}}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func secretShape(t *testing.T) implementation.Shape {
	t.Helper()
	s, err := implshape.NewStruct[dockerSecret](nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func docker(t *testing.T) implementation.Definition[behavior] {
	t.Helper()
	return implementation.Definition[behavior]{
		Name:     "docker",
		BuiltIn:  true,
		Settings: dockerShape(t),
		Secret:   secretShape(t),
		QueryKeys: []implementation.QueryKey{
			{Name: "project", Type: implementation.KeyString},
			{Name: "insecure", Type: implementation.KeyBoolean},
			{Name: "retries", Type: implementation.KeyInteger},
		},
		Behavior: pinger("docker"),
	}
}

func newRegistry(t *testing.T) *implementation.Registry[behavior] {
	t.Helper()
	r := implementation.NewRegistry[behavior]("container_registry")
	if err := r.Register(docker(t)); err != nil {
		t.Fatal(err)
	}
	harbor := implementation.Definition[behavior]{
		Name:     "harbor",
		BuiltIn:  true,
		Settings: dockerShape(t),
		QueryKeys: []implementation.QueryKey{
			{Name: "project", Type: implementation.KeyString},
		},
		Behavior: pinger("harbor"),
	}
	if err := r.Register(harbor); err != nil {
		t.Fatal(err)
	}
	return r
}

func kindOf(t *testing.T, err error) errcode.Kind {
	t.Helper()
	k, ok := errcode.KindOf(err)
	if !ok {
		t.Fatalf("not an errcode error: %v", err)
	}
	return k
}

func fieldErrors(t *testing.T, err error) implementation.FieldErrors {
	t.Helper()
	var fe implementation.FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("no field errors in %v", err)
	}
	return fe
}

func TestRegistryRegistersBuiltIns(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	if got := r.Names(); !slices.Equal(got, []implementation.Name{"docker", "harbor"}) {
		t.Fatalf("names %v", got)
	}
	d, ok := r.Get("docker")
	if !ok || !d.BuiltIn || d.Behavior.Ping() != "docker" {
		t.Fatalf("docker: %+v %v", d, ok)
	}
	if _, ok := r.Get("gitlab"); ok {
		t.Fatal("an unregistered name is found")
	}
}

func TestRegistryRejectsADuplicateName(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	plugin := docker(t)
	plugin.BuiltIn = false
	if err := r.Register(plugin); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("err = %v", err)
	}
}

func TestRegistryRejectsABadDefinition(t *testing.T) {
	t.Parallel()
	mod := func(f func(*implementation.Definition[behavior])) implementation.Definition[behavior] {
		d := docker(t)
		f(&d)
		return d
	}
	nine := make([]implementation.QueryKey, 9)
	for i := range nine {
		nine[i] = implementation.QueryKey{Name: "project", Type: implementation.KeyString}
	}
	cases := map[string]implementation.Definition[behavior]{
		"empty name":      mod(func(d *implementation.Definition[behavior]) { d.Name = "" }),
		"upper case name": mod(func(d *implementation.Definition[behavior]) { d.Name = "Docker" }),
		"no settings":     mod(func(d *implementation.Definition[behavior]) { d.Settings = nil }),
		"more than 8 keys": mod(func(d *implementation.Definition[behavior]) {
			d.QueryKeys = nine
		}),
		"type other than the three": mod(func(d *implementation.Definition[behavior]) {
			d.QueryKeys = []implementation.QueryKey{{Name: "tags", Type: "array"}}
		}),
		"key type differs from the field": mod(func(d *implementation.Definition[behavior]) {
			d.QueryKeys = []implementation.QueryKey{{Name: "project", Type: implementation.KeyInteger}}
		}),
		"key is not a field": mod(func(d *implementation.Definition[behavior]) {
			d.QueryKeys = []implementation.QueryKey{{Name: "nope", Type: implementation.KeyString}}
		}),
		"key declared twice": mod(func(d *implementation.Definition[behavior]) {
			d.QueryKeys = []implementation.QueryKey{
				{Name: "project", Type: implementation.KeyString},
				{Name: "project", Type: implementation.KeyString},
			}
		}),
		"key without a name": mod(func(d *implementation.Definition[behavior]) {
			d.QueryKeys = []implementation.QueryKey{{Type: implementation.KeyString}}
		}),
	}
	for name, d := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := implementation.NewRegistry[behavior]("container_registry")
			if err := r.Register(d); err == nil {
				t.Fatal("expected an error")
			}
			if len(r.Names()) != 0 {
				t.Fatal("a rejected definition is registered")
			}
		})
	}
}

func TestRegistryAcceptsEightQueryKeys(t *testing.T) {
	t.Parallel()
	schema := `{"type":"object","additionalProperties":false,"properties":{`
	var keys []implementation.QueryKey
	for i := range implementation.MaxQueryKeys {
		name := "k" + string(rune('a'+i))
		if i > 0 {
			schema += ","
		}
		schema += `"` + name + `":{"type":"string"}`
		keys = append(keys, implementation.QueryKey{Name: name, Type: implementation.KeyString})
	}
	schema += `}}`
	shape, err := implshape.NewSchema(json.RawMessage(schema))
	if err != nil {
		t.Fatal(err)
	}
	r := implementation.NewRegistry[behavior]("x")
	if err := r.Register(implementation.Definition[behavior]{Name: "p", Settings: shape, QueryKeys: keys}); err != nil {
		t.Fatalf("8 keys: %v", err)
	}
}

func TestValidateSettings(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	ok := `{"url":"https://r.example","retries":3,"proxy":{"host":"p","port":8080}}`
	s, err := r.Validate(errcode.Update, "docker", json.RawMessage(ok), nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := implementation.DecodeSettings[dockerSettings](s)
	if err != nil || v.URL != "https://r.example" || v.Proxy == nil || v.Proxy.Port != 8080 {
		t.Fatalf("decoded %+v, %v", v, err)
	}

	cases := []struct {
		name, json, path string
	}{
		{"unknown field", `{"url":"u","extra":1}`, "settings.extra"},
		{"unknown nested field", `{"url":"u","proxy":{"host":"h","port":1,"x":1}}`, "settings.proxy"},
		{"missing required field", `{"insecure":true}`, "settings.url"},
		{"wrong type", `{"url":5}`, "settings.url"},
		{"wrong nested type", `{"url":"u","proxy":{"host":"h","port":"x"}}`, "settings.proxy.port"},
		{"wrong array item", `{"url":"u","tags":["a",2]}`, "settings.tags[1]"},
		{"rule of the implementation", `{"url":"u","retries":-1}`, "settings.retries"},
		{"fractional integer", `{"url":"u","retries":1.5}`, "settings.retries"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, err := r.Validate(errcode.Update, "docker", json.RawMessage(c.json), nil)
			if err == nil {
				t.Fatal("expected an error")
			}
			if kindOf(t, err) != errcode.InvalidInput {
				t.Fatalf("err = %v", err)
			}
			fe := fieldErrors(t, err)
			if !slices.ContainsFunc(fe, func(f implementation.FieldError) bool { return strings.HasPrefix(f.Path, c.path) }) {
				t.Fatalf("no error at %q: %v", c.path, fe)
			}
		})
	}
}

func TestValidateNameAndSecret(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	good := json.RawMessage(`{"url":"u"}`)
	if _, err := r.Validate(errcode.Update, "gitlab", good, nil); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("unknown name: %v", err)
	}
	if _, err := r.Validate(errcode.Update, "docker", good, json.RawMessage(`{"username":"a","password":"b"}`)); err != nil {
		t.Fatalf("a valid secret: %v", err)
	}
	_, err := r.Validate(errcode.Update, "docker", good, json.RawMessage(`{"username":"a"}`))
	if fe := fieldErrors(t, err); len(fe) == 0 || !strings.HasPrefix(fe[0].Path, "secret") {
		t.Fatalf("a missing secret field: %v", err)
	}
	if _, err := r.Validate(errcode.Update, "docker", good, json.RawMessage(`{"username":"a","password":"b","token":"t"}`)); err == nil {
		t.Fatal("an unknown secret field is accepted")
	}
	if _, err := r.Validate(errcode.Update, "harbor", good, json.RawMessage(`{"a":"b"}`)); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("a secret for an implementation without one: %v", err)
	}
}

func TestSettingsRules(t *testing.T) {
	t.Parallel()
	for name, raw := range map[string]string{
		"array":   `[]`,
		"null":    `null`,
		"string":  `"x"`,
		"number":  `1`,
		"invalid": `{`,
		"empty":   ``,
	} {
		if _, err := implementation.NewSettings([]byte(raw)); kindOf(t, err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if s, err := implementation.NewSettings([]byte(` { "a" : 1 } `)); err != nil || string(s.JSON()) != `{"a":1}` {
		t.Fatalf("an object: %s, %v", s.JSON(), err)
	}
	var zero implementation.Settings
	if string(zero.JSON()) != `{}` {
		t.Fatalf("zero value: %s", zero.JSON())
	}
	out, err := json.Marshal(zero)
	if err != nil || string(out) != `{}` {
		t.Fatalf("marshal zero: %s, %v", out, err)
	}
}

func TestSettingsSizeLimit(t *testing.T) {
	t.Parallel()
	// The limit counts the PostgreSQL text form: a space after each ':' and ','.
	// {"k":"<n x>"} is 8 + n bytes compact and 9 + n in the jsonb text form.
	fit := implementation.MaxSettingsSize - 9
	make1 := func(n int) []byte { return []byte(`{"k":"` + strings.Repeat("x", n) + `"}`) }
	if _, err := implementation.NewSettings(make1(fit)); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if _, err := implementation.NewSettings(make1(fit + 1)); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("over the limit: %v", err)
	}
	var s implementation.Settings
	if err := json.Unmarshal(make1(fit+1), &s); err == nil {
		t.Fatal("Unmarshal accepts a value over the limit")
	}
}

func TestDecodeSettingsRejectsAnUnknownField(t *testing.T) {
	t.Parallel()
	s, err := implementation.NewSettings([]byte(`{"url":"u","zzz":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := implementation.DecodeSettings[dockerSettings](s); kindOf(t, err) != errcode.Internal {
		t.Fatalf("err = %v", err)
	}
	enc, err := implementation.EncodeSettings(dockerSettings{URL: "u", Project: "p"})
	if err != nil {
		t.Fatal(err)
	}
	back, err := implementation.DecodeSettings[dockerSettings](enc)
	if err != nil || back.Project != "p" {
		t.Fatalf("round trip: %+v %v", back, err)
	}
}

func TestAPluginRegistersInTheSameRegistry(t *testing.T) {
	t.Parallel()
	shape, err := implshape.NewSchema(json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"timeout":{"type":"integer"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := newRegistry(t)
	if err := r.Register(implementation.Definition[behavior]{
		Name: "my-plugin", Settings: shape, QueryKeys: []implementation.QueryKey{{Name: "timeout", Type: implementation.KeyInteger}},
	}); err != nil {
		t.Fatal(err)
	}
	if d, ok := r.Get("my-plugin"); !ok || d.BuiltIn {
		t.Fatalf("plugin: %+v %v", d, ok)
	}
}

func TestDescribe(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	ds := r.Describe()
	if len(ds) != 2 || ds[0].Name != "docker" || ds[1].Name != "harbor" {
		t.Fatalf("describe: %+v", ds)
	}
	d := ds[0]
	if !d.BuiltIn || !slices.Equal(d.SecretFields, []string{"password", "username"}) || len(d.QueryKeys) != 3 {
		t.Fatalf("docker: %+v", d)
	}
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(d.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(schema.Required, []string{"url"}) || len(schema.Properties) != 6 {
		t.Fatalf("schema: %s", d.SettingsSchema)
	}
	if !strings.Contains(string(d.SettingsSchema), `"description":"Registry URL"`) {
		t.Fatalf("no description: %s", d.SettingsSchema)
	}
	h := ds[1]
	if len(h.SecretFields) != 0 || h.SecretSchema != nil {
		t.Fatalf("harbor takes no secret: %+v", h)
	}
	out, err := json.Marshal(h)
	if err != nil || strings.Contains(string(out), "secret_schema") || !strings.Contains(string(out), `"secret_fields":[]`) {
		t.Fatalf("harbor JSON: %s, %v", out, err)
	}
}

func TestCheckQuery(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	docker, harbor := implementation.Name("docker"), implementation.Name("harbor")
	str, boolean, integer := implementation.StringValue("p"), implementation.BooleanValue(true), implementation.IntegerValue(3)
	cases := []struct {
		name  string
		impl  *implementation.Name
		conds []implementation.KeyValue
		ok    bool
	}{
		{"declared key", &docker, []implementation.KeyValue{{Key: "project", Value: str}}, true},
		{"several keys", &docker, []implementation.KeyValue{{Key: "project", Value: str}, {Key: "insecure", Value: boolean}, {Key: "retries", Value: integer}}, true},
		{"no name, declared by one", nil, []implementation.KeyValue{{Key: "retries", Value: integer}}, true},
		{"no name, declared by both", nil, []implementation.KeyValue{{Key: "project", Value: str}}, true},
		{"undeclared key", &docker, []implementation.KeyValue{{Key: "url", Value: str}}, false},
		{"undeclared key without a name", nil, []implementation.KeyValue{{Key: "url", Value: str}}, false},
		{"key of another implementation", &harbor, []implementation.KeyValue{{Key: "retries", Value: integer}}, false},
		{"value of another type", &docker, []implementation.KeyValue{{Key: "project", Value: integer}}, false},
		{"key given twice", &docker, []implementation.KeyValue{{Key: "project", Value: str}, {Key: "project", Value: str}}, false},
		{"unknown implementation", ptr(implementation.Name("gitlab")), []implementation.KeyValue{{Key: "project", Value: str}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := r.CheckQuery(c.impl, c.conds)
			if c.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if kindOf(t, err) != errcode.InvalidInput {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestParseName(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"docker", "blue_green", "a", "oidc-2"} {
		if _, err := implementation.ParseName(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "Docker", "1abc", "a b", "a.b", strings.Repeat("a", 65)} {
		if _, err := implementation.ParseName(s); err == nil {
			t.Errorf("%q is accepted", s)
		}
	}
}

func TestValidateErrorsCarryNoValue(t *testing.T) {
	t.Parallel()
	shape, err := implshape.NewSchema(json.RawMessage(`{"type":"object","additionalProperties":false,
		"properties":{"token":{"type":"string","pattern":"^tok_"},"level":{"type":"integer","minimum":5},"mail":{"type":"string","format":"email","minLength":40}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := implementation.NewRegistry[behavior]("x")
	if err := r.Register(implementation.Definition[behavior]{Name: "p", Settings: shape, Secret: shape}); err != nil {
		t.Fatal(err)
	}
	const leak = "my-real-password"
	for _, raw := range []string{
		`{"token":"` + leak + `"}`,
		`{"level":3, "token":"tok_x", "mail":"` + leak + `"}`,
		`{"unknown-` + leak[:3] + `":"` + leak + `"}`,
	} {
		_, err := r.Validate(errcode.Create, "p", json.RawMessage(`{}`), json.RawMessage(raw))
		if err == nil {
			t.Fatalf("%s is accepted", raw)
		}
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the error holds the value: %v", err)
		}
		for _, f := range fieldErrors(t, err) {
			if strings.Contains(f.Msg, leak) || strings.Contains(f.Path, leak) {
				t.Errorf("the field error holds the value: %+v", f)
			}
		}
	}
	_, err = r.Validate(errcode.Create, "p", json.RawMessage(`{"token":"`+leak+`"}`), nil)
	if err == nil || strings.Contains(err.Error(), leak) {
		t.Fatalf("settings: %v", err)
	}
	if fe := fieldErrors(t, err); fe[0].Path != "settings.token" || fe[0].Rule != "pattern" {
		t.Fatalf("field error %+v", fe)
	}
}

func TestValidateUsesTheOperationOfTheWrite(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	for _, op := range []errcode.Operation{errcode.Create, errcode.Update} {
		for _, in := range []string{`[]`, `{"url":5}`, `{"url":"u","x":1}`} {
			_, err := r.Validate(op, "docker", json.RawMessage(in), nil)
			var e *errcode.Error
			if !errors.As(err, &e) || e.Operation != op {
				t.Errorf("%s %s: %v", op, in, err)
			}
		}
		_, err := r.Validate(op, "nope", json.RawMessage(`{}`), nil)
		var e *errcode.Error
		if !errors.As(err, &e) || e.Operation != op {
			t.Errorf("%s unknown name: %v", op, err)
		}
	}
}

func TestPointerAndSliceFieldsRoundTripAsNull(t *testing.T) {
	t.Parallel()
	type withNil struct {
		Name  string            `json:"name"`
		Proxy *proxy            `json:"proxy"`
		Tags  []string          `json:"tags"`
		Extra map[string]string `json:"extra"`
	}
	shape, err := implshape.NewStruct[withNil](nil)
	if err != nil {
		t.Fatal(err)
	}
	r := implementation.NewRegistry[behavior]("x")
	if err := r.Register(implementation.Definition[behavior]{Name: "p", Settings: shape}); err != nil {
		t.Fatal(err)
	}
	s, err := implementation.EncodeSettings(withNil{Name: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(s.JSON()), `"proxy":null`) {
		t.Fatalf("encoded %s", s.JSON())
	}
	// The stored value comes back through an update.
	if _, err := r.Validate(errcode.Update, "p", s.JSON(), nil); err != nil {
		t.Fatalf("the stored value is rejected: %v", err)
	}
	if _, err := r.Validate(errcode.Update, "p", json.RawMessage(`{"name":null,"proxy":null,"tags":null,"extra":null}`), nil); err == nil {
		t.Fatal("null for a plain string is accepted")
	}
}

func TestSettingsSizeMatchesTheDatabaseText(t *testing.T) {
	t.Parallel()
	// An exponent is expanded by jsonb, so the number is over the limit.
	for _, raw := range []string{`{"n":1e9000}`, `{"n":1E+9000}`, `{"n":1e-9000}`, `{"n":1e99999999999}`} {
		if _, err := implementation.NewSettings([]byte(raw)); err == nil {
			t.Errorf("%s is accepted", raw)
		}
	}
	for _, raw := range []string{`{"n":1e3}`, `{"n":1.5e2}`, `{"n":-2e-3}`} {
		if _, err := implementation.NewSettings([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	// '&', '<' and '>' are not escaped on encode: 1500 of them are 1500 bytes in jsonb.
	type html struct {
		V string `json:"v"`
	}
	if _, err := implementation.EncodeSettings(html{V: strings.Repeat("&<>", 500)}); err != nil {
		t.Fatalf("html characters: %v", err)
	}
}

func TestDecodeOfAStoredRowIsAServerError(t *testing.T) {
	t.Parallel()
	s, err := implementation.NewSettings([]byte(`{"url":"u","removed":1}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = implementation.DecodeSettings[dockerSettings](s)
	if kindOf(t, err) != errcode.Internal {
		t.Fatalf("err = %v", err)
	}
}

func TestSchemaWithoutAdditionalPropertiesFalseIsRejected(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{
		"missing": `{"type":"object","properties":{"a":{"type":"string"}}}`,
		"true":    `{"type":"object","additionalProperties":true}`,
		"schema":  `{"type":"object","additionalProperties":{"type":"string"}}`,
	} {
		if _, err := implshape.NewSchema(json.RawMessage(schema)); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
	shape, err := implshape.NewSchema(json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"a":{"type":"string"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := implementation.NewRegistry[behavior]("x")
	if err := r.Register(implementation.Definition[behavior]{Name: "plugin", Settings: shape}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Validate(errcode.Create, "plugin", json.RawMessage(`{"a":"x","bogus":1}`), nil); err == nil {
		t.Fatal("an unknown field of a plugin is accepted")
	}
}

func TestDeclaringLimitsANameLessSearch(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	one := []implementation.KeyValue{{Key: "project", Value: implementation.StringValue("p")}}
	if got := r.Declaring(one); !slices.Equal(got, []implementation.Name{"docker", "harbor"}) {
		t.Fatalf("project: %v", got)
	}
	two := []implementation.KeyValue{one[0], {Key: "retries", Value: implementation.IntegerValue(1)}}
	if got := r.Declaring(two); !slices.Equal(got, []implementation.Name{"docker"}) {
		t.Fatalf("project and retries: %v", got)
	}
	// Keys no single implementation declares together match nothing, so the search is invalid.
	harborOnly := implementation.NewRegistry[behavior]("x")
	for name, key := range map[implementation.Name]string{"a": "project", "b": "insecure"} {
		shape, err := implshape.NewSchema(json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"` + key + `":{"type":"string"}}}`))
		if err != nil {
			t.Fatal(err)
		}
		typ := implementation.KeyString
		if err := harborOnly.Register(implementation.Definition[behavior]{Name: name, Settings: shape, QueryKeys: []implementation.QueryKey{{Name: key, Type: typ}}}); err != nil {
			t.Fatal(err)
		}
	}
	both := []implementation.KeyValue{{Key: "project", Value: implementation.StringValue("p")}, {Key: "insecure", Value: implementation.StringValue("x")}}
	if err := harborOnly.CheckQuery(nil, both); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckChange(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	cases := []struct {
		name        string
		from, to    implementation.Name
		secretGiven bool
		ok          bool
	}{
		{"same implementation, no secret", "docker", "docker", false, true},
		{"change to one with a secret, none sent", "harbor", "docker", false, false},
		{"change to one with a secret, sent", "harbor", "docker", true, true},
		{"change to one without a secret", "docker", "harbor", false, true},
		{"unknown target", "docker", "nope", false, false},
	}
	for _, c := range cases {
		err := r.CheckChange(c.from, c.to, c.secretGiven)
		if c.ok && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok && kindOf(t, err) != errcode.InvalidInput {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
