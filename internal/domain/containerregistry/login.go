package containerregistry

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

// Login is the access values of a container registry: the host of its URL (the whole URL when
// it has no host), the user name and the password or token. A runtime builds the format it
// pulls an image with from it. It holds a secret: it prints and encodes without the password.
type Login struct {
	Host     string
	Username string
	Password string
}

// String hides the user name and the password.
func (l Login) String() string { return "login(" + l.Host + ", hidden)" }

// GoString is String for %#v.
func (l Login) GoString() string { return l.String() }

// Format is String for every verb.
func (l Login) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(l.String())) }

// MarshalJSON encodes String.
func (l Login) MarshalJSON() ([]byte, error) { return json.Marshal(l.String()) }

// LogValue is String for slog.
func (l Login) LogValue() slog.Value { return slog.StringValue(l.String()) }
