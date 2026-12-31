package ingressclaim

import (
	"bytes"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim/internal/sqlgen"
)

// purposeAuthenticated is the purpose of the default group of an app that has none saved.
const purposeAuthenticated = "authenticated"

// groupType is the entity type of an ingress gateway group.
const groupType entity.Type = "ingress_gateway_group"

// SessionApp is an app of a session and the ingress it has.
type SessionApp struct {
	Protocol Protocol
	// SavedGroup is the ingress gateway group saved for the app, uuid.Nil for none.
	SavedGroup uuid.UUID
	// Ingress is the ingress of the app, uuid.Nil for none.
	Ingress uuid.UUID
	// Purging reports that the deletion of the ingress is wanted.
	Purging bool
}

// SessionApp reads the app of the session, false for a name the session has no app of. It takes
// no lock: what it says of the ingress holds under the row lock of the session.
func (w *Writer) SessionApp(ctx context.Context, tx pgx.Tx, session entity.SessionID, name string) (SessionApp, bool, error) {
	app, found, err := db.Optional(w.q.GetClaimSessionApp(ctx, tx, sqlgen.GetClaimSessionAppParams{SessionID: session.UUID(), Name: name}))
	if err != nil {
		return SessionApp{}, false, db.TranslateError(err, entity.SessionKind{}.Type(), errcode.Read)
	}
	return SessionApp{Protocol: Protocol(app.Protocol), SavedGroup: app.SavedGroup, Ingress: app.Ingress, Purging: app.Purging}, found, nil
}

// AppIngressInput is the ingress to make for an app that has none.
type AppIngressInput struct {
	Session entity.SessionID
	AppName string
	// Addresses are its addresses, each in a group of its own. Empty is one in the group saved
	// for the app, or in the default authenticated group when none is saved.
	Addresses []AppAddress
	// Path is the field of a refusal that is under no address.
	Path string
}

// AppAddress is an address of a new ingress of an app, the fields of Input of the same names.
type AppAddress struct {
	Group       entity.RuntimeID
	Subdomain   *string
	Port        *int
	Enforcement PortEnforcement
	Path        string
}

// CreateAppIngress makes the ingress of an HTTP app of the session and its frontends, as Create
// does, and returns the first frontend made. The caller holds the row lock of the session, which
// makes of two calls for one app one succeed, and checks that the session takes an address.
//
// An app the session does not have, a TCP app, no default group for an app with none saved and
// what Create refuses as invalid are invalid input. An app that has an ingress, one with no
// frontend or being deleted included, is a conflict, as are those of Create.
func (w *Writer) CreateAppIngress(ctx context.Context, tx pgx.Tx, in AppIngressInput) (uuid.UUID, error) {
	addresses, err := w.appAddresses(ctx, tx, in)
	if err != nil {
		return uuid.Nil, err
	}
	// The locks of two groups are taken in the order of their ids.
	slices.SortFunc(addresses, func(a, b AppAddress) int { return bytes.Compare(a.Group.UUID[:], b.Group.UUID[:]) })
	made := &NewIngresses{}
	var first uuid.UUID
	for _, a := range addresses {
		id, err := w.Create(ctx, tx, Input{
			Target: in.Session.Runtime(), AppName: &in.AppName, Group: a.Group, Protocol: ProtocolHTTP,
			Subdomain: a.Subdomain, Port: a.Port, Enforcement: a.Enforcement,
			Path: a.Path, WholePath: len(in.Addresses) == 0, Made: made,
		})
		if err != nil {
			return uuid.Nil, err
		}
		if first == uuid.Nil {
			first = id
		}
	}
	return first, nil
}

// appAddresses checks that the app can take a new ingress and returns a copy of the addresses to
// make.
func (w *Writer) appAddresses(ctx context.Context, tx pgx.Tx, in AppIngressInput) ([]AppAddress, error) {
	whole := Input{Target: in.Session.Runtime(), Path: in.Path, WholePath: true}
	app, found, err := w.SessionApp(ctx, tx, in.Session, in.AppName)
	switch {
	case err != nil:
		return nil, err
	case !found:
		return nil, refuse(whole, errcode.InvalidInput, "the session has no such app")
	case app.Protocol != ProtocolHTTP:
		return nil, refuse(whole, errcode.InvalidInput, "a TCP app takes no ingress")
	}
	// The name of an app is longer than an ingress backend keeps in some images.
	if err := w.rules.CheckAppName(whole.Target.Type, errcode.Create, in.AppName); err != nil {
		return nil, atPath(whole, err)
	}
	if app.Ingress != uuid.Nil {
		return nil, inUse(whole, "", "the app already has an ingress")
	}
	if len(in.Addresses) > 0 {
		return slices.Clone(in.Addresses), nil
	}
	group := app.SavedGroup
	if group == uuid.Nil {
		group, found, err = w.defaults.Default(ctx, tx, purposeAuthenticated)
		if err != nil {
			return nil, db.TranslateError(err, whole.Target.Type, errcode.Create)
		}
		if !found {
			return nil, refuse(whole, errcode.InvalidInput, "there is no default ingress gateway group")
		}
	}
	return []AppAddress{{Group: entity.RuntimeID{Type: groupType, UUID: group}, Path: in.Path}}, nil
}
