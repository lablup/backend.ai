package chatconnection

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// UpdateInput is the input of a change of a connection. A nil Name or BaseURL and an omitted
// APIKey or Model are left as they are; a null APIKey or Model is cleared.
type UpdateInput struct {
	Name    *string
	BaseURL *string
	// APIKey holds a pointer: a value in a patch.Value is printed by fmt without its String
	// method, and a pointer prints as an address.
	APIKey patch.Value[*APIKey]
	Model  patch.Value[string]
}

// APIKeyPatch is the APIKey of an UpdateInput made from the value a request carries.
func APIKeyPatch(v patch.Value[string]) patch.Value[*APIKey] {
	if k, ok := v.Get(); ok {
		key := APIKey(k)
		return patch.Set(&key)
	}
	if v.IsNull() {
		return patch.Null[*APIKey]()
	}
	return patch.Omit[*APIKey]()
}

// IsEmpty reports an input that changes no field.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.BaseURL == nil && in.APIKey.IsOmitted() && in.Model.IsOmitted()
}

// Validate checks the input with the rules of CreateInput.Validate and returns it as it is
// stored: the base URL with no trailing `/` and a null model for an empty one.
func (in UpdateInput) Validate() (UpdateInput, error) {
	if in.Name != nil {
		if err := validateName(errcode.Update, *in.Name); err != nil {
			return in, err
		}
	}
	if in.BaseURL != nil {
		base, err := parseBaseURL(errcode.Update, *in.BaseURL)
		if err != nil {
			return in, err
		}
		in.BaseURL = &base
	}
	if key, ok := in.APIKey.Get(); ok {
		if err := validateAPIKey(errcode.Update, *key); err != nil {
			return in, err
		}
	}
	if model, ok := in.Model.Get(); ok {
		if err := validateModel(errcode.Update, model); err != nil {
			return in, err
		}
		if model == "" {
			in.Model = patch.Null[string]()
		}
	}
	return in, nil
}

// CheckAddress fails when in, which Validate returned, moves cur to another scheme, host or
// port while cur has an API key that in neither replaces nor deletes: the saved key would be
// sent to the new address. cur is the row the caller holds the lock of.
func (in UpdateInput) CheckAddress(cur ChatConnection) error {
	if !cur.HasAPIKey || !in.APIKey.IsOmitted() || in.BaseURL == nil || sameOrigin(cur.BaseURL, *in.BaseURL) {
		return nil
	}
	return invalid(errcode.Update, "the scheme, host or port of a connection with a saved API key changes only with apiKey set or null")
}

// origin is where a request to a base URL is sent.
type origin struct {
	scheme, host string
	port         int
}

// originOf reads the origin of s. The scheme and the host are compared without the case of the
// ASCII letters, and a port left out is the default of the scheme.
func originOf(s string) (origin, bool) {
	u, err := url.Parse(s)
	if err != nil {
		return origin{}, false
	}
	o := origin{scheme: lowerASCII(u.Scheme), host: lowerASCII(u.Hostname())}
	if p := u.Port(); p != "" {
		if o.port, err = strconv.Atoi(p); err != nil {
			return origin{}, false
		}
		return o, true
	}
	switch o.scheme {
	case "http":
		o.port = httpPort
	case "https":
		o.port = httpsPort
	default:
		return origin{}, false
	}
	return o, true
}

const (
	httpPort  = 80
	httpsPort = 443
)

// sameOrigin reports whether a and b have the same origin. An address that cannot be read is
// the same as none.
func sameOrigin(a, b string) bool {
	x, okX := originOf(a)
	y, okY := originOf(b)
	return okX && okY && x == y
}

// lowerASCII lowers the ASCII letters only: the Unicode folding of strings.ToLower would take
// two hosts that differ in other characters for one.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r - 'A' + 'a'
		}
		return r
	}, s)
}

// UpdateOperation is the change of a connection: an update of the user, by that user.
func UpdateOperation() rbac.SingleOp {
	return ownerOperation("update_chat_connection", errcode.Update)
}

// PurgeOperation is the delete of a connection: an update of the user, by that user.
func PurgeOperation() rbac.SingleOp {
	return ownerOperation("purge_chat_connection", errcode.Purge)
}

// ownerOperation is a pipeline write that only the user of the connection and a superadmin pass the gate
// of (rbac.Operation.SelfOnly).
func ownerOperation(action string, code errcode.Operation) rbac.SingleOp {
	op := operation(rbac.PermissionUpdate, action, code)
	op.SelfOnly = true
	return rbac.SingleOp{Operation: op}
}
