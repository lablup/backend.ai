package session

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"

	ingressfrontendentity "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxAppFrontends is the most addresses a create names.
const MaxAppFrontends = 100

// PortEnforcement is what a create does when another frontend holds the port asked for. The
// zero value is PortStrict.
type PortEnforcement string

// The enforcements.
const (
	// PortStrict refuses the create.
	PortStrict PortEnforcement = "strict"
	// PortPreferred takes a free port of the pool.
	PortPreferred PortEnforcement = "preferred"
)

// AppFrontendInput is an ingress gateway group a create names for an app of the session
// (BEP-1092), with the address asked for in it. One with no Subdomain and no Port names the
// group alone.
type AppFrontendInput struct {
	AppName string
	GroupID ingressgatewaygroupentity.IngressGatewayGroupID
	// Subdomain is the name. Nil assigns the id of the frontend without `-`.
	Subdomain *string
	// Port is the port of the address. Nil is 443.
	Port        *int
	Enforcement PortEnforcement
}

func (f AppFrontendInput) namesAddress() bool { return f.Subdomain != nil || f.Port != nil }

// AppFrontend is an item of the list of a create and what the create does with it.
type AppFrontend struct {
	AppFrontendInput
	// Index is the place of the item in the list.
	Index int
	// Open makes the ingress frontend with the session. Without it the group is kept on the
	// app for when the app is started.
	Open bool
}

// FrontendPath is the field path of the item at index of the ingress frontends of a create, in
// the snake case of the fields the stores answer.
func FrontendPath(index int) string {
	return fmt.Sprintf("ingress_frontends[%d]", index)
}

// IngressOnAppStart reports whether the start of an app of the session makes its ingress: false
// for a create that gives an empty list. A list left out (nil) is true.
func (in CreateInput) IngressOnAppStart() bool {
	return in.IngressFrontends == nil || len(in.IngressFrontends) > 0
}

// OpensIngress reports whether the create makes an ingress: an item names a name or a port.
func (in CreateInput) OpensIngress() bool {
	return slices.ContainsFunc(in.IngressFrontends, AppFrontendInput.namesAddress)
}

// openedApps are the apps of which an item names a name or a port. Every item of such an app is
// opened with the session.
func openedApps(items []AppFrontendInput) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, f := range items {
		out[f.AppName] = out[f.AppName] || f.namesAddress()
	}
	return out
}

// validateFrontends checks what the list alone shows: its length, an app that names its group
// alone twice and a group named twice for an app.
func validateFrontends(items []AppFrontendInput) error {
	if len(items) > MaxAppFrontends {
		return refuseFrontend("ingress_frontends", fmt.Sprintf("name at most %d ingress frontends", MaxAppFrontends))
	}
	type named struct {
		app   string
		group ingressgatewaygroupentity.IngressGatewayGroupID
	}
	opened := openedApps(items)
	apps := make(map[string]bool, len(items))
	groups := make(map[named]bool, len(items))
	for i, f := range items {
		if !opened[f.AppName] && apps[f.AppName] {
			return refuseFrontend(FrontendPath(i)+".app_name", "an app with no name and no port is named once")
		}
		if groups[named{f.AppName, f.GroupID}] {
			return refuseFrontend(FrontendPath(i)+".ingress_gateway_group_id", "an ingress gateway group is named twice for an app")
		}
		apps[f.AppName], groups[named{f.AppName, f.GroupID}] = true, true
	}
	return nil
}

// PlanFrontends checks that each item names an HTTP app of apps and returns the items in the
// order they are written: by group id, the order a write of two groups locks them, then the
// opened ones before the others, the strict ones before the preferred ones, port, name and app.
// A preferred item whose port is in use takes a free one, which must not be the port of a
// strict item of the same create.
func PlanFrontends(apps []App, items []AppFrontendInput) ([]AppFrontend, error) {
	protocols := make(map[string]AppProtocol, len(apps))
	for _, a := range apps {
		protocols[a.Name] = a.Protocol
	}
	opened := openedApps(items)
	out := make([]AppFrontend, len(items))
	for i, f := range items {
		switch protocol, found := protocols[f.AppName]; {
		case !found:
			return nil, refuseFrontend(FrontendPath(i)+".app_name", "the session has no such app")
		case protocol != AppHTTP:
			return nil, refuseFrontend(FrontendPath(i)+".app_name", "a TCP app takes no ingress frontend")
		}
		out[i] = AppFrontend{AppFrontendInput: f, Index: i, Open: opened[f.AppName]}
	}
	slices.SortFunc(out, func(x, y AppFrontend) int {
		g, h := x.GroupID.UUID(), y.GroupID.UUID()
		return cmp.Or(
			bytes.Compare(g[:], h[:]),
			cmp.Compare(writeRank(x), writeRank(y)),
			cmp.Compare(addressPort(x), addressPort(y)),
			cmp.Compare(subdomainOf(x), subdomainOf(y)),
			cmp.Compare(x.AppName, y.AppName),
		)
	})
	return out, nil
}

func writeRank(f AppFrontend) int {
	switch {
	case !f.Open:
		return 2
	case f.Enforcement == PortPreferred:
		return 1
	}
	return 0
}

func addressPort(f AppFrontend) int {
	if f.Port == nil {
		return ingressfrontendentity.DefaultHTTPSPort
	}
	return *f.Port
}

func subdomainOf(f AppFrontend) string {
	if f.Subdomain == nil {
		return ""
	}
	return *f.Subdomain
}

// FrontendNotAllowed is the refusal of the group of the item at index, which the domain and the
// project of the session do not both allow.
func FrontendNotAllowed(index int) error {
	return refuseFrontend(FrontendPath(index)+".ingress_gateway_group_id",
		"the domain and the project of the session do not both allow the ingress gateway group")
}

// refuseFrontend is the invalid input of the list of a create, naming the field at path.
func refuseFrontend(path, msg string) error {
	return errcode.NewField(Type(), "ingress_frontend", errcode.Create, errcode.InvalidInput).WithMsg(msg).
		Wrap(entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: msg}})
}
