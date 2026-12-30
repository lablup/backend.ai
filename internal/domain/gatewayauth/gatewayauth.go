package gatewayauth

import "log/slog"

// TokenHeader is the header of the ext_authz request that carries the component token.
const TokenHeader = "x-backendai-component-token"

// AuthPath is the path of the Manager api that answers the ext_authz request: Auth.Path. The
// path of the request of the app follows it.
const AuthPath = "/ext-authz"

// redacted is what a Token prints as.
const redacted = "[redacted]"

// TokenPattern is the text a component token may have: 16 characters or more, none of which Envoy
// rewrites (`%` starts a variable of a header value) or the kube API escapes in an error.
const TokenPattern = `^[A-Za-z0-9._~+/=-]{16,}$`

// Token is the component token Envoy sends to the Manager api. It never prints its value;
// convert it with string to use it.
type Token string

// String implements fmt.Stringer.
func (Token) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (Token) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (Token) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText implements encoding.TextMarshaler, so that an encoded value has no token.
func (Token) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Auth is the settings of one Gateway.
type Auth struct {
	// Gateway is the name of the Gateway in the kernel namespace.
	Gateway string
	// Service and Port name the Service of the Manager api in the kernel namespace.
	Service string
	Port    int32
	// Path is put before the path of the request in the ext_authz request.
	Path string
	// Token is the component token, of at least 16 characters of A-Z, a-z, 0-9 and `._~+/=-`.
	Token Token
}

// Status is what the cluster says about the settings of a Gateway.
type Status struct {
	// Applied is true when the Gateway enforces the settings.
	Applied bool
	// Reason says why they are not applied.
	Reason string
	// Written is true when both policies of the settings are those of Backend.AI with the wanted
	// settings, whatever the Gateway says of them. The token is not compared; see TokenHash.
	Written bool
	// TokenHash is the SHA-256 of the text of the component token the cluster sets, nil when it
	// sets none. A caller compares it with the hash of the token it issued.
	TokenHash []byte
}

// Reply is the reply of the request that writes the settings. A rejected one is not repeated.
type Reply struct {
	Rejected bool
	Code     string
	Message  string
}
