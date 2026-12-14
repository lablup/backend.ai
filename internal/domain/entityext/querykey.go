package entityext

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxQueryKeys is the number of query keys an entity extension declares at most.
const MaxQueryKeys = 8

// KeyType is the type of a query key.
type KeyType string

// The types of a query key.
const (
	KeyString  KeyType = "string"
	KeyInteger KeyType = "integer"
	KeyBoolean KeyType = "boolean"
)

func (t KeyType) valid() bool {
	switch t {
	case KeyString, KeyInteger, KeyBoolean:
		return true
	}
	return false
}

// QueryKey is a top-level `settings` key that accepts an equality condition.
type QueryKey struct {
	Name string  `json:"name"`
	Type KeyType `json:"type"`
}

// QueryValue is the value of an equality condition on a query key.
type QueryValue struct {
	typ KeyType
	s   string
	i   int64
	b   bool
}

// StringValue is a string value.
func StringValue(s string) QueryValue { return QueryValue{typ: KeyString, s: s} }

// IntegerValue is an integer value.
func IntegerValue(i int64) QueryValue { return QueryValue{typ: KeyInteger, i: i} }

// BooleanValue is a boolean value.
func BooleanValue(b bool) QueryValue { return QueryValue{typ: KeyBoolean, b: b} }

// Type returns the type of the value.
func (v QueryValue) Type() KeyType { return v.typ }

// JSON returns the value as JSON.
func (v QueryValue) JSON() (json.RawMessage, error) {
	switch v.typ {
	case KeyString:
		return json.Marshal(v.s)
	case KeyInteger:
		return json.RawMessage(strconv.FormatInt(v.i, 10)), nil
	case KeyBoolean:
		return json.RawMessage(strconv.FormatBool(v.b)), nil
	}
	return nil, fmt.Errorf("a query value of the type %q", v.typ)
}

// KeyValue is an equality condition on a query key.
type KeyValue struct {
	Key   string
	Value QueryValue
}

// QueryChecker decides whether conditions on `settings` keys are allowed. name is the
// entity extension name condition of the request, nil without one. Registry implements it.
type QueryChecker interface {
	CheckQuery(name *Name, conds []KeyValue) error
	// Declaring lists the entity extensions that declare every condition.
	Declaring(conds []KeyValue) []Name
}

// checkQueryKeys checks the declaration of an entity extension against its settings shape: the
// key count, the types and the names, and that each key is a top-level field of that type.
func checkQueryKeys(keys []QueryKey, settings Shape) error {
	if len(keys) > MaxQueryKeys {
		return fmt.Errorf("%d query keys, at most %d", len(keys), MaxQueryKeys)
	}
	props := map[string]string{}
	for _, p := range settings.Properties() {
		props[p.Name] = p.Type
	}
	seen := map[string]bool{}
	for _, k := range keys {
		switch {
		case k.Name == "":
			return fmt.Errorf("a query key has no name")
		case seen[k.Name]:
			return fmt.Errorf("the query key %q is declared twice", k.Name)
		case !k.Type.valid():
			return fmt.Errorf("the query key %q has the type %q; it is string, integer or boolean", k.Name, k.Type)
		}
		seen[k.Name] = true
		got, ok := props[k.Name]
		if !ok {
			return fmt.Errorf("the query key %q is not a field of the settings", k.Name)
		}
		if got != string(k.Type) {
			return fmt.Errorf("the query key %q is %s but the settings field is %q", k.Name, k.Type, got)
		}
	}
	return nil
}

func badQuery(msg string) error { return invalid(errcode.Search, msg) }
