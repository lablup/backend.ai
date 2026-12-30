package entity

import (
	"fmt"

	"github.com/google/uuid"
)

// FieldKind is a marker for one kind of field row that belongs to an entity.
type FieldKind interface{ FieldType() Type }

// DanglingFieldKind is a field kind whose table holds the fields of several entity types: a row
// records its one parent entity, and the permission of that entity decides. Whether
// a row stays after the parent entity is purged is not part of the kind: a record stays, and a
// label is deleted.
type DanglingFieldKind interface {
	FieldKind
	Dangling()
}

// FieldID is the identifier of a field row of kind F.
type FieldID[F FieldKind] struct{ v uuid.UUID }

// NewFieldID wraps v as a FieldID of kind F.
func NewFieldID[F FieldKind](v uuid.UUID) FieldID[F] { return FieldID[F]{v: v} }

// ParseFieldID parses the text form of a UUID as a FieldID of kind F.
func ParseFieldID[F FieldKind](s string) (FieldID[F], error) {
	v, err := uuid.Parse(s)
	if err != nil {
		return FieldID[F]{}, fmt.Errorf("parse %s field id: %w", fieldType[F](), err)
	}
	return FieldID[F]{v: v}, nil
}

func fieldType[F FieldKind]() Type {
	var f F
	return f.FieldType()
}

// UUID returns the underlying UUID.
func (id FieldID[F]) UUID() uuid.UUID { return id.v }

// FieldType returns the field type of F.
func (id FieldID[F]) FieldType() Type { return fieldType[F]() }

// String returns the text form of the UUID.
func (id FieldID[F]) String() string { return id.v.String() }

// MarshalText implements encoding.TextMarshaler.
func (id FieldID[F]) MarshalText() ([]byte, error) { return []byte(id.v.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (id *FieldID[F]) UnmarshalText(b []byte) error {
	v, err := uuid.ParseBytes(b)
	if err != nil {
		return fmt.Errorf("parse %s field id: %w", fieldType[F](), err)
	}
	id.v = v
	return nil
}

// Scan implements sql.Scanner for a uuid column. NULL is an error; read a nullable
// column into a *FieldID.
func (id *FieldID[F]) Scan(src any) error {
	if src == nil {
		return fmt.Errorf("scan %s field id: %w", fieldType[F](), ErrNullID)
	}
	var v uuid.UUID
	if err := v.Scan(src); err != nil {
		return fmt.Errorf("scan %s field id: %w", fieldType[F](), err)
	}
	id.v = v
	return nil
}
