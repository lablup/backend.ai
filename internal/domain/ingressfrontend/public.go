package ingressfrontend

// The rule that picks what a deployment with several ingress frontends shows (BEP-1092).

import (
	"bytes"
	"cmp"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// Publication is an ingress frontend of a deployment and its backend, as the rule of the public
// address reads them.
type Publication struct {
	ID ingressfrontend.FrontendID
	// Port is the port of the backend. Nil is the first port of each revision.
	Port *int32
	// Position is the place of Port in the ports of the served revision, or of the target one
	// when none is served. Nil is a port the revision does not have.
	Position *int32
	// Public reports a frontend in an ingress gateway group of the public purpose.
	Public bool
	// PreviousPublic reports a previous address in a group of the public purpose that is still
	// open: the frontend has a URL and the worker has not closed that address. It does not
	// order the frontends.
	PreviousPublic bool
	// Default reports a frontend in the default group of its purpose.
	Default   bool
	Releasing bool
	// URL is the address the worker wrote, and nil when it wrote none.
	URL *string
}

// PublicAddress is what a deployment shows of its ingress frontends.
type PublicAddress struct {
	// OpenToPublic reports a frontend in a public group or with an open previous address of
	// one, a releasing one included.
	OpenToPublic bool
	// Port is the port of the backend URL is of.
	Port *int32
	URL  *string
}

// PublicAddressOf picks the public address of a deployment from its frontends: the port and the
// URL are those of PublicFrontendOf.
func PublicAddressOf(frontends []Publication) PublicAddress {
	open := func(f Publication) bool { return f.Public || f.PreviousPublic }
	out := PublicAddress{OpenToPublic: slices.ContainsFunc(frontends, open)}
	if first, ok := PublicFrontendOf(frontends); ok {
		out.Port, out.URL = first.Port, first.URL
	}
	return out
}

// InPublicGroup reports a frontend that is in a group of the public purpose now, a releasing one
// included: the public setting the writes of a deployment start from. An open previous address
// does not count.
func InPublicGroup(frontends []Publication) bool {
	return slices.ContainsFunc(frontends, func(f Publication) bool { return f.Public })
}

// PublicFrontendOf picks the frontend the public address of a deployment is of, leaving out the
// releasing ones; false when none is left. The backend is the one with no port, then the one of
// the earliest port of the revision. Of its frontends the one with an address comes first, then
// an authenticated one, a default group and the lowest id.
func PublicFrontendOf(frontends []Publication) (Publication, bool) {
	live := slices.DeleteFunc(slices.Clone(frontends), func(f Publication) bool { return f.Releasing })
	if len(live) == 0 {
		return Publication{}, false
	}
	return slices.MinFunc(live, comparePublications), true
}

func comparePublications(a, b Publication) int {
	x, y := a.ID.UUID(), b.ID.UUID()
	return cmp.Or(
		cmp.Compare(portRank(a), portRank(b)),
		cmp.Compare(value(a.Position), value(b.Position)),
		cmp.Compare(value(a.Port), value(b.Port)),
		compareFirst(a.URL != nil, b.URL != nil),
		compareFirst(!a.Public, !b.Public),
		compareFirst(a.Default, b.Default),
		bytes.Compare(x[:], y[:]),
	)
}

// portRank orders a backend with no port, then a port of the revision, then another port.
func portRank(p Publication) int {
	switch {
	case p.Port == nil:
		return 0
	case p.Position != nil:
		return 1
	}
	return 2
}

// compareFirst orders a value that holds before one that does not.
func compareFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

func value(p *int32) int32 {
	if p == nil {
		return 0
	}
	return *p
}
