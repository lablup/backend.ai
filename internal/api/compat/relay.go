package compat

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// ErrRelayID is returned for a Relay id that is not base64 of "<type name>:<uuid>"
// or that names another type than the one expected.
var ErrRelayID = errors.New("invalid relay id")

// EncodeRelayID returns the Relay global id of a node: base64 of "<typeName>:<uuid>",
// where typeName is the GraphQL type name.
func EncodeRelayID(typeName string, id uuid.UUID) string {
	return base64.StdEncoding.EncodeToString([]byte(typeName + ":" + id.String()))
}

// RelayID is the content of a Relay global id.
type RelayID struct {
	// TypeName is the GraphQL type name.
	TypeName string
	ID       uuid.UUID
}

// DecodeRelayID returns the GraphQL type name and the uuid in a Relay id.
func DecodeRelayID(s string) (RelayID, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return RelayID{}, fmt.Errorf("%w: %w", ErrRelayID, err)
	}
	typeName, rest, ok := strings.Cut(string(raw), ":")
	if !ok || typeName == "" {
		return RelayID{}, ErrRelayID
	}
	id, err := uuid.Parse(rest)
	if err != nil {
		return RelayID{}, fmt.Errorf("%w: %w", ErrRelayID, err)
	}
	return RelayID{TypeName: typeName, ID: id}, nil
}

// EncodeID returns the Relay id of a typed entity id.
func EncodeID[K entity.Kind](typeName string, id entity.ID[K]) string {
	return EncodeRelayID(typeName, id.UUID())
}

// DecodeID returns the typed entity id in a Relay id. It fails with ErrRelayID when
// the id names another type than typeName.
func DecodeID[K entity.Kind](typeName, s string) (entity.ID[K], error) {
	got, err := DecodeRelayID(s)
	if err != nil {
		return entity.ID[K]{}, err
	}
	if got.TypeName != typeName {
		return entity.ID[K]{}, fmt.Errorf("%w: want type %q, got %q", ErrRelayID, typeName, got.TypeName)
	}
	return entity.NewID[K](got.ID), nil
}

// EncodePairID returns the Relay global id of a relation that has no row id of its own: base64
// of "<typeName>:<first end uuid>:<second end uuid>". The two ends identify the relation.
func EncodePairID(typeName string, first, second uuid.UUID) string {
	return base64.StdEncoding.EncodeToString([]byte(typeName + ":" + first.String() + ":" + second.String()))
}

// NodeID is the content of a Relay global id of either form: the id of a row has one uuid and
// the id of a relation made by EncodePairID has two, the first end and the second end.
type NodeID struct {
	// TypeName is the GraphQL type name.
	TypeName string
	UUIDs    []uuid.UUID
}

// DecodeNode returns the GraphQL type name and the uuids of a Relay id of either form. It
// fails with ErrRelayID for an id that is not base64 of "<type name>:<uuid>" or
// "<type name>:<uuid>:<uuid>".
func DecodeNode(s string) (NodeID, error) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return NodeID{}, fmt.Errorf("%w: %w", ErrRelayID, err)
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
		return NodeID{}, ErrRelayID
	}
	out := NodeID{TypeName: parts[0], UUIDs: make([]uuid.UUID, len(parts)-1)}
	for i, p := range parts[1:] {
		if out.UUIDs[i], err = uuid.Parse(p); err != nil {
			return NodeID{}, fmt.Errorf("%w: %w", ErrRelayID, err)
		}
	}
	return out, nil
}

// DecodePairID returns the two end uuids in a Relay id made by EncodePairID, the first end
// first. It fails with ErrRelayID when the id names another type than typeName or has not two
// uuids.
func DecodePairID(typeName, s string) ([2]uuid.UUID, error) {
	got, err := DecodeNode(s)
	if err != nil {
		return [2]uuid.UUID{}, err
	}
	if got.TypeName != typeName || len(got.UUIDs) != 2 {
		return [2]uuid.UUID{}, fmt.Errorf("%w: want a pair of type %q", ErrRelayID, typeName)
	}
	return [2]uuid.UUID{got.UUIDs[0], got.UUIDs[1]}, nil
}
