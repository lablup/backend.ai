// Package entity holds the entity kinds and the identifier type told apart by kind.
package entity

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// Type is the name of an entity kind.
type Type string

// Kind is a marker for one entity kind. Declare one struct per kind.
type Kind interface{ Type() Type }

// ID is the identifier of an entity of kind K. IDs of different kinds are
// different types, so assigning one to the other does not compile:
//
//	var d DomainID = UserID{} // compile error
type ID[K Kind] struct{ v uuid.UUID }

// NewID wraps v as an ID of kind K.
func NewID[K Kind](v uuid.UUID) ID[K] { return ID[K]{v: v} }

// ParseID parses the text form of a UUID as an ID of kind K.
func ParseID[K Kind](s string) (ID[K], error) {
	v, err := uuid.Parse(s)
	if err != nil {
		return ID[K]{}, fmt.Errorf("parse %s id: %w", kindType[K](), err)
	}
	return ID[K]{v: v}, nil
}

func kindType[K Kind]() Type {
	var k K
	return k.Type()
}

// UUID returns the underlying UUID.
func (id ID[K]) UUID() uuid.UUID { return id.v }

// Type returns the entity type of K.
func (id ID[K]) Type() Type { return kindType[K]() }

// Runtime returns the ID with its kind as a value.
func (id ID[K]) Runtime() RuntimeID { return RuntimeID{Type: id.Type(), UUID: id.v} }

// String returns the text form of the UUID.
func (id ID[K]) String() string { return id.v.String() }

// IsZero reports whether the ID is the nil UUID.
func (id ID[K]) IsZero() bool { return id.v == uuid.Nil }

// MarshalText implements encoding.TextMarshaler. encoding/json uses it as well.
func (id ID[K]) MarshalText() ([]byte, error) { return []byte(id.v.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler. encoding/json uses it as well.
func (id *ID[K]) UnmarshalText(b []byte) error {
	v, err := uuid.ParseBytes(b)
	if err != nil {
		return fmt.Errorf("parse %s id: %w", kindType[K](), err)
	}
	id.v = v
	return nil
}

// Scan implements sql.Scanner for a uuid column. NULL is an error; read a nullable
// column into a *ID.
func (id *ID[K]) Scan(src any) error {
	v, err := scanUUID(src)
	if err != nil {
		return fmt.Errorf("scan %s id: %w", kindType[K](), err)
	}
	id.v = v
	return nil
}

// ErrNullID is the error of a NULL read into an ID or a FieldID.
var ErrNullID = errors.New("NULL is not an id; read a nullable column into a pointer")

func scanUUID(src any) (uuid.UUID, error) {
	if src == nil {
		return uuid.Nil, ErrNullID
	}
	var v uuid.UUID
	if err := v.Scan(src); err != nil {
		return uuid.Nil, err
	}
	return v, nil
}

// RuntimeID is an identifier whose kind is known only at runtime.
type RuntimeID struct {
	Type Type
	UUID uuid.UUID
}

// KindMismatchError is returned by As when the kind of the RuntimeID is not the requested one.
type KindMismatchError struct {
	Want Type
	Got  Type
}

func (e *KindMismatchError) Error() string {
	return fmt.Sprintf("entity kind mismatch: want %q, got %q", e.Want, e.Got)
}

// As converts r to an ID of kind K. It fails when the kinds differ.
func As[K Kind](r RuntimeID) (ID[K], error) {
	if want := kindType[K](); r.Type != want {
		return ID[K]{}, &KindMismatchError{Want: want, Got: r.Type}
	}
	return ID[K]{v: r.UUID}, nil
}
