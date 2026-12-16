package credential

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The credential kinds.
const (
	KindBasic   = "basic"
	KindToken   = "token"
	KindAWSKey  = "aws_key"
	KindKeypair = "keypair"
)

// Kind is a credential kind: the shape of its settings and of its secret.
type Kind struct {
	Name     string
	Settings entityext.Shape
	Secret   entityext.Shape
	// Clearable lists the secret fields a client may clear with null.
	Clearable []string
}

// SecretFields returns the names of the secret fields in declaration order.
func (k Kind) SecretFields() []string {
	props := k.Secret.Properties()
	out := make([]string, len(props))
	for i, p := range props {
		out[i] = p.Name
	}
	return out
}

type basicSettings struct {
	Username string `json:"username" description:"User name of the login"`
}

type basicSecret struct {
	Password string `json:"password" description:"Password of the login"`
}

type tokenSettings struct {
	Username string `json:"username,omitempty" description:"User name that goes with the token, where the registry asks for one"`
}

type tokenSecret struct {
	Token string `json:"token" description:"Access token"`
}

type awsKeySettings struct {
	AccessKeyID string `json:"access_key_id" description:"AWS access key id"`
}

type awsKeySecret struct {
	SecretAccessKey string `json:"secret_access_key" description:"AWS secret access key"`
	SessionToken    string `json:"session_token,omitempty" description:"AWS session token of a temporary key"`
}

type keypairSettings struct {
	AccessKey string `json:"access_key" description:"Access key of the key pair"`
}

type keypairSecret struct {
	SecretKey string `json:"secret_key" description:"Secret key of the key pair"`
}

func nonEmpty(path, v string) entityext.FieldErrors {
	if v == "" {
		return entityext.FieldErrors{{Path: path, Rule: "required", Msg: "must not be empty"}}
	}
	return nil
}

// Kinds returns the credential kinds in the order of their names.
func Kinds() ([]Kind, error) {
	build := func(name string, settings, secret entityext.Shape, clearable ...string) Kind {
		return Kind{Name: name, Settings: settings, Secret: secret, Clearable: clearable}
	}
	bs, err := entityext.NewShape[basicSettings](func(s basicSettings) entityext.FieldErrors { return nonEmpty("username", s.Username) })
	if err != nil {
		return nil, err
	}
	bk, err := entityext.NewShape[basicSecret](func(s basicSecret) entityext.FieldErrors { return nonEmpty("password", s.Password) })
	if err != nil {
		return nil, err
	}
	ts, err := entityext.NewShape[tokenSettings](nil)
	if err != nil {
		return nil, err
	}
	tk, err := entityext.NewShape[tokenSecret](func(s tokenSecret) entityext.FieldErrors { return nonEmpty("token", s.Token) })
	if err != nil {
		return nil, err
	}
	as, err := entityext.NewShape[awsKeySettings](func(s awsKeySettings) entityext.FieldErrors { return nonEmpty("access_key_id", s.AccessKeyID) })
	if err != nil {
		return nil, err
	}
	ak, err := entityext.NewShape[awsKeySecret](func(s awsKeySecret) entityext.FieldErrors { return nonEmpty("secret_access_key", s.SecretAccessKey) })
	if err != nil {
		return nil, err
	}
	ps, err := entityext.NewShape[keypairSettings](func(s keypairSettings) entityext.FieldErrors { return nonEmpty("access_key", s.AccessKey) })
	if err != nil {
		return nil, err
	}
	pk, err := entityext.NewShape[keypairSecret](func(s keypairSecret) entityext.FieldErrors { return nonEmpty("secret_key", s.SecretKey) })
	if err != nil {
		return nil, err
	}
	return []Kind{
		build(KindAWSKey, as, ak, "session_token"),
		build(KindBasic, bs, bk),
		build(KindKeypair, ps, pk),
		build(KindToken, ts, tk),
	}, nil
}

// KindOf returns the kind named name, and false for a name that is no kind.
func KindOf(name string) (Kind, bool, error) {
	kinds, err := Kinds()
	if err != nil {
		return Kind{}, false, err
	}
	i := slices.IndexFunc(kinds, func(k Kind) bool { return k.Name == name })
	if i < 0 {
		return Kind{}, false, nil
	}
	return kinds[i], true, nil
}

// MergeSecret returns the secret that results from applying patch to current, both JSON
// objects: a field of patch replaces the value, a field sent as null is cleared where the kind
// allows it, and a field left out keeps its value. The result is checked against the shape.
func (k Kind) MergeSecret(current, patch json.RawMessage) (json.RawMessage, error) {
	var cur, upd map[string]json.RawMessage
	if err := json.Unmarshal(current, &cur); err != nil {
		return nil, fmt.Errorf("the stored secret is not a JSON object: %w", err)
	}
	if err := json.Unmarshal(patch, &upd); err != nil || upd == nil {
		return nil, invalid(opUpdate, "secret must be a JSON object")
	}
	for name, v := range upd {
		if string(v) != "null" {
			cur[name] = v
			continue
		}
		if !slices.Contains(k.Clearable, name) {
			return nil, invalid(opUpdate, fmt.Sprintf("the secret field %q cannot be cleared", name))
		}
		delete(cur, name)
	}
	merged, err := json.Marshal(cur)
	if err != nil {
		return nil, err
	}
	if err := k.Secret.Validate(merged); err != nil {
		return nil, fieldError(opUpdate, "secret", err)
	}
	return merged, nil
}

// StoredFields returns the names of the fields a secret holds, in the declaration order of the
// kind. A name the kind does not declare is left out.
func (k Kind) StoredFields(secret json.RawMessage) ([]string, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(secret, &m); err != nil {
		return nil, fmt.Errorf("the stored secret is not a JSON object: %w", err)
	}
	out := []string{}
	for _, name := range k.SecretFields() {
		if _, ok := m[name]; ok {
			out = append(out, name)
		}
	}
	return out, nil
}

// TypeInfo describes a kind for the API: the schema of its values and the names of its secret
// fields.
type TypeInfo struct {
	Name           string
	SettingsSchema json.RawMessage
	SecretSchema   json.RawMessage
	SecretFields   []string
}

// TypeInfos describes every kind in the order of Kinds.
func TypeInfos() ([]TypeInfo, error) {
	kinds, err := Kinds()
	if err != nil {
		return nil, err
	}
	out := make([]TypeInfo, len(kinds))
	for i, k := range kinds {
		out[i] = TypeInfo{Name: k.Name, SettingsSchema: k.Settings.Schema(), SecretSchema: k.Secret.Schema(), SecretFields: k.SecretFields()}
	}
	return out, nil
}
