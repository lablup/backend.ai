// Package patch holds the input type of an update, which tells an omitted field,
// a value and null apart.
package patch

import (
	"bytes"
	"encoding/json"
)

type state uint8

const (
	omitted state = iota
	set
	null
)

// Value is one field of an update input. The zero value is omitted.
//
// With encoding/json, a key absent from the body leaves the field omitted, a
// null value makes it null and any other value sets it. Tag the field
// `json:",omitzero"` to leave an omitted field out when encoding.
type Value[T any] struct {
	state state
	value T
}

// Omit returns the omitted state.
func Omit[T any]() Value[T] { return Value[T]{} }

// Set returns the state holding v.
func Set[T any](v T) Value[T] { return Value[T]{state: set, value: v} }

// Null returns the null state.
func Null[T any]() Value[T] { return Value[T]{state: null} }

// IsOmitted reports whether the field was left out.
func (v Value[T]) IsOmitted() bool { return v.state == omitted }

// IsSet reports whether the field holds a value.
func (v Value[T]) IsSet() bool { return v.state == set }

// IsNull reports whether the field is null.
func (v Value[T]) IsNull() bool { return v.state == null }

// IsZero reports whether the field is omitted. encoding/json uses it for omitzero.
func (v Value[T]) IsZero() bool { return v.state == omitted }

// Get returns the value. The bool is true only in the set state.
func (v Value[T]) Get() (T, bool) {
	if v.state != set {
		var zero T
		return zero, false
	}
	return v.value, true
}

// MarshalJSON encodes a value as itself and null and omitted as null.
func (v Value[T]) MarshalJSON() ([]byte, error) {
	if v.state != set {
		return []byte("null"), nil
	}
	return json.Marshal(v.value)
}

// UnmarshalJSON runs only for a key present in the body.
func (v *Value[T]) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		*v = Null[T]()
		return nil
	}
	var x T
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	*v = Set(x)
	return nil
}
