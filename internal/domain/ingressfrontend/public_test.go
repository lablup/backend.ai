package ingressfrontend_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
)

func publication(n byte, url string) ingressfrontend.Publication {
	p := ingressfrontend.Publication{ID: entity.NewFieldID[ingressentity.Kind](uuid.UUID{15: n})}
	if url != "" {
		p.URL = &url
	}
	return p
}

func portOf(p ingressfrontend.Publication, port, position int32) ingressfrontend.Publication {
	p.Port = &port
	if position >= 0 {
		p.Position = &position
	}
	return p
}

func TestPublicAddressOf(t *testing.T) {
	public := func(p ingressfrontend.Publication) ingressfrontend.Publication { p.Public = true; return p }
	releasing := func(p ingressfrontend.Publication) ingressfrontend.Publication { p.Releasing = true; return p }
	standard := func(p ingressfrontend.Publication) ingressfrontend.Publication { p.Default = true; return p }
	was := func(p ingressfrontend.Publication) ingressfrontend.Publication { p.PreviousPublic = true; return p }
	for _, c := range []struct {
		name string
		in   []ingressfrontend.Publication
		open bool
		port int32
		url  string
	}{
		{name: "no frontend"},
		{name: "no address yet", in: []ingressfrontend.Publication{public(portOf(publication(1, ""), 8000, 0))}, open: true, port: 8000},
		{name: "releasing only", in: []ingressfrontend.Publication{releasing(public(portOf(publication(1, "a"), 8000, 0)))}, open: true},
		{name: "the backend of no port", in: []ingressfrontend.Publication{portOf(publication(1, "a"), 8000, 0), publication(2, "b")}, url: "b"},
		{name: "the earliest port of the revision",
			in:   []ingressfrontend.Publication{portOf(publication(1, "a"), 8001, 1), portOf(publication(2, ""), 8000, 0)},
			port: 8000},
		{name: "a port of the revision before another", in: []ingressfrontend.Publication{
			portOf(publication(1, "a"), 7000, -1), portOf(publication(2, "b"), 8001, 1)}, port: 8001, url: "b"},
		{name: "authenticated before public", in: []ingressfrontend.Publication{public(publication(1, "a")), publication(2, "b")}, open: true, url: "b"},
		{name: "an address before an authenticated one without", in: []ingressfrontend.Publication{
			publication(1, ""), public(publication(2, "b"))}, open: true, url: "b"},
		{name: "the default group", in: []ingressfrontend.Publication{publication(1, "a"), standard(publication(2, "b"))}, url: "b"},
		{name: "the lowest id", in: []ingressfrontend.Publication{publication(2, "b"), publication(1, "a")}, url: "a"},
		{name: "a releasing one is left out", in: []ingressfrontend.Publication{releasing(publication(1, "a")), public(publication(2, "b"))},
			open: true, url: "b"},
		{name: "an open previous public address", in: []ingressfrontend.Publication{was(publication(1, "a"))}, open: true, url: "a"},
		{name: "a previous public address does not order", in: []ingressfrontend.Publication{
			was(publication(1, "a")), public(standard(publication(2, "b")))}, open: true, url: "a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ingressfrontend.PublicAddressOf(c.in)
			var port int32
			if got.Port != nil {
				port = *got.Port
			}
			var url string
			if got.URL != nil {
				url = *got.URL
			}
			if got.OpenToPublic != c.open || port != c.port || url != c.url {
				t.Errorf("open %v port %d url %q, want %v %d %q", got.OpenToPublic, port, url, c.open, c.port, c.url)
			}
		})
	}
}

// The writes of a deployment start from the current groups, and an open previous address changes
// neither them nor the frontend an address and a token are of.
func TestAPreviousPublicAddress(t *testing.T) {
	moved := publication(1, "a")
	moved.PreviousPublic = true
	other := publication(2, "b")
	other.Public, other.Default = true, true
	if ingressfrontend.InPublicGroup([]ingressfrontend.Publication{moved}) {
		t.Error("InPublicGroup of a previous public address alone = true")
	}
	if !ingressfrontend.InPublicGroup([]ingressfrontend.Publication{moved, other}) {
		t.Error("InPublicGroup with a frontend in a public group = false")
	}
	got, ok := ingressfrontend.PublicFrontendOf([]ingressfrontend.Publication{other, moved})
	if !ok || got.ID != moved.ID {
		t.Errorf("PublicFrontendOf = %v, %v; want the authenticated frontend", got.ID, ok)
	}
}
