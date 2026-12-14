package entityext_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type dockerSettings struct {
	URL      string   `json:"url" description:"Registry URL"`
	Insecure bool     `json:"insecure,omitempty"`
	Project  string   `json:"project,omitempty"`
	Retries  int      `json:"retries,omitempty" default:"3"`
	Mode     string   `json:"mode,omitempty" enum:"basic,token" default:"basic"`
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

// spec is the spec type of the test entity kind.
type spec struct{ Label string }

func dockerShape(t *testing.T) entityext.Shape {
	t.Helper()
	s, err := entityext.NewShape(func(v dockerSettings) entityext.FieldErrors {
		if v.Retries < 0 {
			return entityext.FieldErrors{{Path: "retries", Rule: "invalid", Msg: "must not be negative"}}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func secretShape(t *testing.T) entityext.Shape {
	t.Helper()
	s, err := entityext.NewShape[dockerSecret](nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func docker(t *testing.T) entityext.Extension[spec] {
	t.Helper()
	return entityext.Extension[spec]{
		Name:     "docker",
		Settings: dockerShape(t),
		Secret:   secretShape(t),
		QueryKeys: []entityext.QueryKey{
			{Name: "project", Type: entityext.KeyString},
			{Name: "insecure", Type: entityext.KeyBoolean},
			{Name: "retries", Type: entityext.KeyInteger},
		},
		Spec: spec{Label: "docker"},
	}
}

// newRegistry has docker (takes a secret), harbor and local, which cannot be disabled.
func newRegistry(t *testing.T) *entityext.Registry[spec] {
	t.Helper()
	r := entityext.NewRegistry[spec]("container_registry")
	harbor := entityext.Extension[spec]{
		Name:      "harbor",
		Settings:  dockerShape(t),
		QueryKeys: []entityext.QueryKey{{Name: "project", Type: entityext.KeyString}},
		Spec:      spec{Label: "harbor"},
	}
	local := entityext.Extension[spec]{
		Name:        "local",
		Settings:    dockerShape(t),
		Spec:        spec{Label: "local"},
		Disableable: entityext.CannotDisable,
	}
	for _, e := range []entityext.Extension[spec]{docker(t), harbor, local} {
		if err := r.Register(e); err != nil {
			t.Fatal(err)
		}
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

func fieldErrors(t *testing.T, err error) entityext.FieldErrors {
	t.Helper()
	var fe entityext.FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("no field errors in %v", err)
	}
	return fe
}

func names(list []entityext.Description) []entityext.Name {
	out := make([]entityext.Name, len(list))
	for i, d := range list {
		out[i] = d.Name
	}
	return out
}

func TestRegistryRegistersBuiltIns(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	if got := r.Names(); !slices.Equal(got, []entityext.Name{"docker", "harbor", "local"}) {
		t.Fatalf("names %v", got)
	}
	d, ok := r.Get("docker")
	if !ok || d.Source != entityext.SourceBuiltin || d.Spec.Label != "docker" {
		t.Fatalf("docker: %+v %v", d, ok)
	}
	if _, ok := r.Get("gitlab"); ok {
		t.Fatal("an unregistered name is found")
	}
}

func TestRegistryRejectsABadExtension(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	if err := r.Register(docker(t)); err == nil {
		t.Error("a duplicate name is accepted")
	}
	bad := docker(t)
	bad.Name = "Bad Name"
	if err := r.Register(bad); err == nil {
		t.Error("an invalid name is accepted")
	}
	noShape := docker(t)
	noShape.Name, noShape.Settings = "x", nil
	if err := r.Register(noShape); err == nil {
		t.Error("a missing settings shape is accepted")
	}
	for name, keys := range map[string][]entityext.QueryKey{
		"key that is no field":       {{Name: "nope", Type: entityext.KeyString}},
		"key of another type":        {{Name: "project", Type: entityext.KeyInteger}},
		"type that is no key type":   {{Name: "tags", Type: "array"}},
		"key twice":                  {{Name: "project", Type: entityext.KeyString}, {Name: "project", Type: entityext.KeyString}},
		"key without a name":         {{Type: entityext.KeyString}},
		"more keys than the maximum": nineKeys(),
	} {
		e := docker(t)
		e.Name, e.QueryKeys = "y", keys
		if name == "more keys than the maximum" {
			e.Settings = nineFieldShape(t)
		}
		if err := r.Register(e); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

type nineFields struct {
	A string `json:"a"`
	B string `json:"b"`
	C string `json:"c"`
	D string `json:"d"`
	E string `json:"e"`
	F string `json:"f"`
	G string `json:"g"`
	H string `json:"h"`
	I string `json:"i"`
}

func nineFieldShape(t *testing.T) entityext.Shape {
	t.Helper()
	s, err := entityext.NewShape[nineFields](nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func nineKeys() []entityext.QueryKey {
	var keys []entityext.QueryKey
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		keys = append(keys, entityext.QueryKey{Name: n, Type: entityext.KeyString})
	}
	return keys
}

func TestRegistryAcceptsEightQueryKeys(t *testing.T) {
	t.Parallel()
	r := entityext.NewRegistry[spec]("x")
	e := entityext.Extension[spec]{Name: "p", Settings: nineFieldShape(t), QueryKeys: nineKeys()[:entityext.MaxQueryKeys]}
	if err := r.Register(e); err != nil {
		t.Fatalf("8 keys: %v", err)
	}
}

// No state row means enabled.
func TestNoStateMeansEnabled(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	for _, n := range r.Names() {
		if !r.Enabled(n) {
			t.Errorf("%s is not enabled without a state", n)
		}
	}
	if r.Enabled("gitlab") {
		t.Error("an unregistered name is enabled")
	}
	if got := names(r.List(false)); !slices.Equal(got, []entityext.Name{"docker", "harbor", "local"}) {
		t.Fatalf("list %v", got)
	}
}

// A disabled entity extension is left out of the list; enabling it brings it back.
func TestDisableLeavesItOutAndEnableBringsItBack(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	r.Set("harbor", false)
	if r.Enabled("harbor") {
		t.Fatal("harbor is enabled after the disable")
	}
	if got := names(r.List(false)); !slices.Equal(got, []entityext.Name{"docker", "local"}) {
		t.Fatalf("list after the disable %v", got)
	}
	r.Set("harbor", true)
	if got := names(r.List(false)); !slices.Equal(got, []entityext.Name{"docker", "harbor", "local"}) {
		t.Fatalf("list after the enable %v", got)
	}
	// Apply replaces the states of the kind: a name no longer disabled is enabled again.
	r.Apply([]entityext.State{{Name: "docker", Enabled: false}})
	if r.Enabled("docker") || !r.Enabled("harbor") {
		t.Fatalf("after Apply: docker %v, harbor %v", r.Enabled("docker"), r.Enabled("harbor"))
	}
	r.Apply(nil)
	if !r.Enabled("docker") {
		t.Fatal("Apply with no state leaves docker disabled")
	}
}

// A superadmin list shows every entity extension with its state.
func TestListAllShowsEveryExtensionWithItsState(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	r.Set("harbor", false)
	all := r.List(true)
	if got := names(all); !slices.Equal(got, []entityext.Name{"docker", "harbor", "local"}) {
		t.Fatalf("list %v", got)
	}
	state := map[entityext.Name]entityext.Description{}
	for _, d := range all {
		state[d.Name] = d
	}
	if !state["docker"].Enabled || state["harbor"].Enabled || !state["local"].Enabled {
		t.Fatalf("states %+v", all)
	}
	if !state["docker"].Disableable || state["local"].Disableable {
		t.Fatalf("disableable %+v", all)
	}
	if state["docker"].Source != entityext.SourceBuiltin {
		t.Fatalf("source %q", state["docker"].Source)
	}
	if !slices.Equal(state["docker"].SecretFields, []string{"password", "username"}) && !slices.Equal(state["docker"].SecretFields, []string{"username", "password"}) {
		t.Fatalf("secret fields %v", state["docker"].SecretFields)
	}
	if state["harbor"].SecretFields == nil || state["harbor"].QueryKeys == nil || state["local"].QueryKeys == nil {
		t.Fatalf("a list is nil: %+v", state)
	}
	var schema struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(state["docker"].SettingsSchema, &schema); err != nil || !slices.Equal(schema.Required, []string{"url"}) {
		t.Fatalf("settings schema %s, %v", state["docker"].SettingsSchema, err)
	}
}

// A state row whose name is not registered is ignored, and so is a disable of an entity
// extension that cannot be disabled.
func TestAStateOfAnUnregisteredNameIsIgnored(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	r.Apply([]entityext.State{
		{Name: "gitlab", Enabled: false},
		{Name: "local", Enabled: false},
		{Name: "harbor", Enabled: false},
	})
	r.Set("ghost", false)
	if got := names(r.List(false)); !slices.Equal(got, []entityext.Name{"docker", "local"}) {
		t.Fatalf("list %v", got)
	}
	if r.Enabled("gitlab") || r.Enabled("ghost") {
		t.Fatal("an unregistered name is enabled")
	}
	if got := names(r.List(true)); !slices.Equal(got, []entityext.Name{"docker", "harbor", "local"}) {
		t.Fatalf("list all %v", got)
	}
}

func TestDisablingANonDisableableExtensionIsInvalidInput(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	if err := r.CheckSwitch("local", false); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("disable local: %v", err)
	}
	if err := r.CheckSwitch("local", true); err != nil {
		t.Fatalf("enable local: %v", err)
	}
	if err := r.CheckSwitch("docker", false); err != nil {
		t.Fatalf("disable docker: %v", err)
	}
}

func TestAnUnknownNameIsNotFound(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	for _, enabled := range []bool{true, false} {
		if err := r.CheckSwitch("gitlab", enabled); kindOf(t, err) != errcode.NotFound {
			t.Fatalf("enabled=%v: %v", enabled, err)
		}
	}
}

func TestWritingWithADisabledExtensionIsInvalidInput(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	r.Set("harbor", false)
	docker, harbor := entityext.Name("docker"), entityext.Name("harbor")
	// A create with a disabled entity extension and a change to one.
	if err := r.CheckChange(nil, "harbor", false); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("create: %v", err)
	}
	if err := r.CheckChange(&docker, "harbor", false); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("change to: %v", err)
	}
	// An update that keeps the entity extension of the row goes through: the row stays.
	if err := r.CheckChange(&harbor, "harbor", false); err != nil {
		t.Fatalf("update of a row of a disabled entity extension: %v", err)
	}
	// An enabled one is accepted.
	if err := r.CheckChange(nil, "docker", false); err != nil {
		t.Fatalf("create with docker: %v", err)
	}
}

func TestCheckChange(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	from := func(n entityext.Name) *entityext.Name { return &n }
	cases := []struct {
		name        string
		from        *entityext.Name
		to          entityext.Name
		secretGiven bool
		ok          bool
	}{
		{"same name, no secret", from("docker"), "docker", false, true},
		{"change to one with a secret, none sent", from("harbor"), "docker", false, false},
		{"change to one with a secret, sent", from("harbor"), "docker", true, true},
		{"change to one without a secret", from("docker"), "harbor", false, true},
		{"unknown target", from("docker"), "nope", false, false},
		{"create with no secret", nil, "docker", false, true},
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

// An unknown settings field, a wrong type and an over-size settings document are invalid input
// with the field path.
func TestValidateSettings(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	ok := `{"url":"https://r.example","retries":3,"mode":"token","proxy":{"host":"p","port":8080}}`
	s, err := r.Validate(errcode.Update, "docker", json.RawMessage(ok), nil)
	if err != nil {
		t.Fatal(err)
	}
	v, err := entityext.DecodeSettings[dockerSettings](s)
	if err != nil || v.URL != "https://r.example" || v.Proxy == nil || v.Proxy.Port != 8080 {
		t.Fatalf("decoded %+v, %v", v, err)
	}

	over := `{"url":"` + strings.Repeat("x", entityext.MaxSettingsSize) + `"}`
	cases := []struct {
		name, json, path string
	}{
		{"unknown field", `{"url":"u","extra":1}`, "settings.extra"},
		{"unknown nested field", `{"url":"u","proxy":{"host":"h","port":1,"x":1}}`, "settings.proxy.x"},
		{"missing required field", `{"insecure":true}`, "settings.url"},
		{"missing nested required field", `{"url":"u","proxy":{"host":"h"}}`, "settings.proxy.port"},
		{"wrong type", `{"url":5}`, "settings.url"},
		{"wrong nested type", `{"url":"u","proxy":{"host":"h","port":"x"}}`, "settings.proxy.port"},
		{"wrong array item", `{"url":"u","tags":["a",2]}`, "settings.tags[1]"},
		{"null for a plain field", `{"url":null}`, "settings.url"},
		{"value outside the enum", `{"url":"u","mode":"other"}`, "settings.mode"},
		{"rule of the entity extension", `{"url":"u","retries":-1}`, "settings.retries"},
		{"fractional integer", `{"url":"u","retries":1.5}`, "settings.retries"},
		{"not an object", `[]`, "settings"},
		{"over the size limit", over, "settings"},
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
			if !slices.ContainsFunc(fe, func(f entityext.FieldError) bool { return f.Path == c.path }) {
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
	if fe := fieldErrors(t, err); len(fe) == 0 || fe[0].Path != "secret.password" {
		t.Fatalf("a missing secret field: %v", err)
	}
	if _, err := r.Validate(errcode.Update, "docker", good, json.RawMessage(`{"username":"a","password":"b","token":"t"}`)); err == nil {
		t.Fatal("an unknown secret field is accepted")
	}
	if _, err := r.Validate(errcode.Update, "harbor", good, json.RawMessage(`{"a":"b"}`)); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("a secret for an entity extension without one: %v", err)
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

// An error holds the field path and the rule, never the value of the input.
func TestValidateErrorsCarryNoValue(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	const leak = "my-real-password"
	for _, raw := range []string{
		`{"username":5,"password":"` + leak + `"}`,
		`{"username":"a","password":"` + leak + `","unknown-my-":"` + leak + `"}`,
		`{"username":["` + leak + `"],"password":{"` + leak + `":1}}`,
	} {
		_, err := r.Validate(errcode.Create, "docker", json.RawMessage(`{"url":"u"}`), json.RawMessage(raw))
		if err == nil {
			t.Fatalf("%s is accepted", raw)
		}
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the error holds the value: %v", err)
		}
		for _, f := range fieldErrors(t, err) {
			if strings.Contains(f.Msg, leak) {
				t.Errorf("the field error holds the value: %+v", f)
			}
		}
	}
	// A key that is not a known field is reported by name: the path holds the key, which is a
	// field name the client chose, not a secret value of a known field.
	_, err := r.Validate(errcode.Create, "docker", json.RawMessage(`{"url":"`+leak+`","retries":"`+leak+`"}`), nil)
	if err == nil || strings.Contains(err.Error(), leak) {
		t.Fatalf("settings: %v", err)
	}
	if fe := fieldErrors(t, err); fe[0].Path != "settings.retries" || fe[0].Rule != "type" {
		t.Fatalf("field error %+v", fe)
	}
}

func TestPointerSliceAndMapFieldsAcceptNull(t *testing.T) {
	t.Parallel()
	type withNil struct {
		Name  string            `json:"name"`
		Proxy *proxy            `json:"proxy"`
		Tags  []string          `json:"tags"`
		Extra map[string]string `json:"extra"`
	}
	shape, err := entityext.NewShape[withNil](nil)
	if err != nil {
		t.Fatal(err)
	}
	r := entityext.NewRegistry[spec]("x")
	if err := r.Register(entityext.Extension[spec]{Name: "p", Settings: shape}); err != nil {
		t.Fatal(err)
	}
	s, err := entityext.EncodeSettings(withNil{Name: "n"})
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
	if _, err := r.Validate(errcode.Update, "p", json.RawMessage(`{"name":"n","extra":{"a":1}}`), nil); err == nil {
		t.Fatal("a wrong map value is accepted")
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
		if _, err := entityext.NewSettings([]byte(raw)); kindOf(t, err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if s, err := entityext.NewSettings([]byte(` { "a" : 1 } `)); err != nil || string(s.JSON()) != `{"a":1}` {
		t.Fatalf("an object: %s, %v", s.JSON(), err)
	}
	var zero entityext.Settings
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
	fit := entityext.MaxSettingsSize - 9
	make1 := func(n int) []byte { return []byte(`{"k":"` + strings.Repeat("x", n) + `"}`) }
	if _, err := entityext.NewSettings(make1(fit)); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	if _, err := entityext.NewSettings(make1(fit + 1)); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("over the limit: %v", err)
	}
	var s entityext.Settings
	if err := json.Unmarshal(make1(fit+1), &s); err == nil {
		t.Fatal("Unmarshal accepts a value over the limit")
	}
}

func TestSettingsSizeMatchesTheDatabaseText(t *testing.T) {
	t.Parallel()
	// An exponent is expanded by jsonb, so the number is over the limit.
	for _, raw := range []string{`{"n":1e9000}`, `{"n":1E+9000}`, `{"n":1e-9000}`, `{"n":1e99999999999}`} {
		if _, err := entityext.NewSettings([]byte(raw)); err == nil {
			t.Errorf("%s is accepted", raw)
		}
	}
	for _, raw := range []string{`{"n":1e3}`, `{"n":1.5e2}`, `{"n":-2e-3}`} {
		if _, err := entityext.NewSettings([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	// '&', '<' and '>' are not escaped on encode: 1500 of them are 1500 bytes in jsonb.
	type html struct {
		V string `json:"v"`
	}
	if _, err := entityext.EncodeSettings(html{V: strings.Repeat("&<>", 500)}); err != nil {
		t.Fatalf("html characters: %v", err)
	}
}

func TestDecodeSettingsRejectsAnUnknownField(t *testing.T) {
	t.Parallel()
	s, err := entityext.NewSettings([]byte(`{"url":"u","zzz":1}`))
	if err != nil {
		t.Fatal(err)
	}
	// A stored row that does not decode is a server data problem.
	if _, err := entityext.DecodeSettings[dockerSettings](s); kindOf(t, err) != errcode.Internal {
		t.Fatalf("err = %v", err)
	}
	enc, err := entityext.EncodeSettings(dockerSettings{URL: "u", Project: "p"})
	if err != nil {
		t.Fatal(err)
	}
	back, err := entityext.DecodeSettings[dockerSettings](enc)
	if err != nil || back.Project != "p" {
		t.Fatalf("round trip: %+v %v", back, err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestCheckQuery(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	docker, harbor := entityext.Name("docker"), entityext.Name("harbor")
	str, boolean, integer := entityext.StringValue("p"), entityext.BooleanValue(true), entityext.IntegerValue(3)
	cases := []struct {
		name  string
		ext   *entityext.Name
		conds []entityext.KeyValue
		ok    bool
	}{
		{"declared key", &docker, []entityext.KeyValue{{Key: "project", Value: str}}, true},
		{"several keys", &docker, []entityext.KeyValue{{Key: "project", Value: str}, {Key: "insecure", Value: boolean}, {Key: "retries", Value: integer}}, true},
		{"no name, declared by one", nil, []entityext.KeyValue{{Key: "retries", Value: integer}}, true},
		{"no name, declared by both", nil, []entityext.KeyValue{{Key: "project", Value: str}}, true},
		{"undeclared key", &docker, []entityext.KeyValue{{Key: "url", Value: str}}, false},
		{"undeclared key without a name", nil, []entityext.KeyValue{{Key: "url", Value: str}}, false},
		{"key of another entity extension", &harbor, []entityext.KeyValue{{Key: "retries", Value: integer}}, false},
		{"value of another type", &docker, []entityext.KeyValue{{Key: "project", Value: integer}}, false},
		{"key given twice", &docker, []entityext.KeyValue{{Key: "project", Value: str}, {Key: "project", Value: str}}, false},
		{"unknown entity extension", ptr(entityext.Name("gitlab")), []entityext.KeyValue{{Key: "project", Value: str}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := r.CheckQuery(c.ext, c.conds)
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

func TestDeclaringLimitsANameLessSearch(t *testing.T) {
	t.Parallel()
	r := newRegistry(t)
	one := []entityext.KeyValue{{Key: "project", Value: entityext.StringValue("p")}}
	if got := r.Declaring(one); !slices.Equal(got, []entityext.Name{"docker", "harbor"}) {
		t.Fatalf("project: %v", got)
	}
	two := []entityext.KeyValue{one[0], {Key: "retries", Value: entityext.IntegerValue(1)}}
	if got := r.Declaring(two); !slices.Equal(got, []entityext.Name{"docker"}) {
		t.Fatalf("project and retries: %v", got)
	}
	// Keys no single entity extension declares together match nothing, so the search is invalid.
	both := []entityext.KeyValue{one[0], {Key: "insecure", Value: entityext.BooleanValue(true)}}
	if err := newRegistry(t).CheckQuery(nil, both); err != nil {
		t.Fatalf("docker declares both: %v", err)
	}
	split := []entityext.KeyValue{{Key: "insecure", Value: entityext.BooleanValue(true)}, {Key: "tags", Value: entityext.StringValue("x")}}
	if err := r.CheckQuery(nil, split); kindOf(t, err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestParseName(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"docker", "blue_green", "a", "oidc-2"} {
		if _, err := entityext.ParseName(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "Docker", "1abc", "a b", "a.b", strings.Repeat("a", 65)} {
		if _, err := entityext.ParseName(s); err == nil {
			t.Errorf("%q is accepted", s)
		}
	}
}
