package recipe

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
)

// Reference is an entity the settings name. It is the id of the entity, or a deleted
// reference. A field left out is a nil *Reference, not a deleted one.
type Reference struct{ id uuid.UUID }

// NewReference returns the reference to the entity of id.
func NewReference(id uuid.UUID) Reference { return Reference{id: id} }

// DeletedReference returns the reference to an entity that was deleted.
func DeletedReference() Reference { return Reference{} }

// ID returns the id of the entity; false for a deleted reference.
func (r Reference) ID() (uuid.UUID, bool) { return r.id, r.id != uuid.Nil }

// MarshalJSON writes the id, and null for a deleted reference.
func (r Reference) MarshalJSON() ([]byte, error) {
	if r.id == uuid.Nil {
		return []byte("null"), nil
	}
	return []byte(strconv.Quote(r.id.String())), nil
}

// UnmarshalJSON reads an id. A deleted reference is not written by a request.
func (r *Reference) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return fmt.Errorf("a reference is a UUID: %w", err)
	}
	id, err := uuid.Parse(text)
	if err != nil || id == uuid.Nil {
		return fmt.Errorf("%q is not the UUID of an entity", text)
	}
	r.id = id
	return nil
}

// ReferenceKind is what a reference names.
type ReferenceKind string

// The kinds of a reference.
const (
	ReferenceImage                ReferenceKind = "image"
	ReferenceRuntimeVariant       ReferenceKind = "runtime_variant"
	ReferenceRuntimeVariantPreset ReferenceKind = "runtime_variant_preset"
	ReferenceVFolder              ReferenceKind = "vfolder"
	ReferenceIngressGatewayGroup  ReferenceKind = "ingress_gateway_group"
)

// PlacedReference is a reference and where the settings name it.
type PlacedReference struct {
	Kind      ReferenceKind
	Path      string
	Reference Reference
}

// place is a field of settings that holds a reference.
type place struct {
	kind  ReferenceKind
	path  string
	field **Reference
}

func (s *SessionSettings) places() []place {
	out := []place{{kind: ReferenceImage, path: "imageId", field: &s.ImageID}}
	for i := range s.KernelGroups {
		g := &s.KernelGroups[i]
		out = append(out, place{kind: ReferenceImage, path: "kernelGroups." + g.Role + ".imageId", field: &g.ImageID})
	}
	for i := range s.IngressFrontends {
		out = append(out, place{
			kind: ReferenceIngressGatewayGroup, path: frontendPath(i), field: &s.IngressFrontends[i].IngressGatewayGroupID,
		})
	}
	return out
}

// frontendPath is the path of the group of the item at index of ingressFrontends.
func frontendPath(index int) string {
	return fmt.Sprintf("ingressFrontends.%d.ingressGatewayGroupId", index)
}

func (v *DeploymentValues) frontendPlaces() []place {
	var out []place
	for i := range v.IngressFrontends {
		out = append(out, place{
			kind: ReferenceIngressGatewayGroup, path: frontendPath(i), field: &v.IngressFrontends[i].IngressGatewayGroupID,
		})
	}
	return out
}

func (s *DeploymentSettings) places() []place {
	out := s.frontendPlaces()
	if s.InitialRevision == nil {
		return out
	}
	return append(out, place{kind: ReferenceImage, path: "initialRevision.imageId", field: &s.InitialRevision.ImageID})
}

func (s *ModelDeploymentSettings) places() []place {
	out := s.frontendPlaces()
	r := s.InitialRevision
	if r == nil {
		return out
	}
	out = append(out,
		place{kind: ReferenceImage, path: "initialRevision.imageId", field: &r.ImageID},
		place{kind: ReferenceRuntimeVariant, path: "initialRevision.runtimeVariantId", field: &r.RuntimeVariantID},
	)
	for i := range r.PresetValues {
		out = append(out, place{
			kind:  ReferenceRuntimeVariantPreset,
			path:  fmt.Sprintf("initialRevision.presetValues.%d.runtimeVariantPresetId", i),
			field: &r.PresetValues[i].RuntimeVariantPresetID,
		})
	}
	return out
}

// clone copies what holds a reference field.
func (s *SessionSettings) clone() Settings {
	out := *s
	out.KernelGroups = slices.Clone(s.KernelGroups)
	out.IngressFrontends = slices.Clone(s.IngressFrontends)
	return &out
}

func (s *DeploymentSettings) clone() Settings {
	out := *s
	out.IngressFrontends = slices.Clone(s.IngressFrontends)
	if s.InitialRevision != nil {
		r := *s.InitialRevision
		out.InitialRevision = &r
	}
	return &out
}

func (s *ModelDeploymentSettings) clone() Settings {
	out := *s
	out.IngressFrontends = slices.Clone(s.IngressFrontends)
	if s.InitialRevision != nil {
		r := *s.InitialRevision
		r.PresetValues = slices.Clone(r.PresetValues)
		out.InitialRevision = &r
	}
	return &out
}

// Split returns a copy of s without its references, the form that is stored, and the
// references taken out. s is not changed.
func Split(s Settings) (Settings, []PlacedReference) {
	out := s.clone()
	return out, take(out.places())
}

// Join returns a copy of s with the references put back at their paths. s is not changed.
func Join(s Settings, refs []PlacedReference) (Settings, error) {
	out := s.clone()
	if err := put(out.places(), refs); err != nil {
		return nil, err
	}
	return out, nil
}

// take empties the places and returns what they held.
func take(places []place) []PlacedReference {
	var refs []PlacedReference
	for _, p := range places {
		if *p.field != nil {
			refs = append(refs, PlacedReference{Kind: p.kind, Path: p.path, Reference: **p.field})
			*p.field = nil
		}
	}
	return refs
}

// put writes each reference back to the place of its path.
func put(places []place, refs []PlacedReference) error {
	for _, r := range refs {
		i := slices.IndexFunc(places, func(p place) bool { return p.path == r.Path && p.kind == r.Kind })
		if i < 0 {
			return fmt.Errorf("the recipe has no %s reference at %s", r.Kind, r.Path)
		}
		*places[i].field = &r.Reference
	}
	return nil
}

// References are the ids of the entities of the kind the settings refer to. A deleted
// reference has none.
func References(s Settings, kind ReferenceKind) []uuid.UUID {
	var out []uuid.UUID
	for _, p := range s.places() {
		if p.kind != kind || *p.field == nil {
			continue
		}
		if id, ok := (*p.field).ID(); ok {
			out = append(out, id)
		}
	}
	return out
}
