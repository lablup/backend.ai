package chatconnection

import (
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Limits of a connection.
const (
	MaxNameLength    = 64
	MaxBaseURLLength = 2048
	MaxAPIKeyBytes   = 8192
	MaxModelLength   = 256
)

// MaxBulkItems is the number of items of a partial bulk operation.
const MaxBulkItems = 100

// secretMarker begins the stored form of an encrypted secret (domain/secret). A key that begins
// with it would be read back as one.
const secretMarker = "bai-enc:"

// redacted is what an APIKey prints as.
const redacted = "[redacted]"

// APIKey is the key of an endpoint. It never prints its value; convert it with string to use it.
type APIKey string

// String implements fmt.Stringer.
func (APIKey) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (APIKey) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (APIKey) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText implements encoding.TextMarshaler, so that an encoded value has no key.
func (APIKey) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Kind is the field kind of a row of chat_connections. The owner of a row is the user who saved
// the connection.
type Kind struct{}

// FieldType returns "chat_connection".
func (Kind) FieldType() entity.Type { return "chat_connection" }

// ID identifies a row of chat_connections.
type ID = entity.FieldID[Kind]

// ChatConnection is a saved connection as the layers exchange it. The API key is not part of it.
type ChatConnection struct {
	ID        ID
	UserID    entity.UserID
	Name      string
	BaseURL   string
	HasAPIKey bool
	// Model is nil when the connection names no model.
	Model     *string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Type is the field type of a connection.
func Type() entity.Type { return Kind{}.FieldType() }

// CreateInput is the input of a new connection of the acting user.
type CreateInput struct {
	Name    string
	BaseURL string
	// APIKey is nil for an endpoint that needs no key.
	APIKey *APIKey
	Model  *string
}

// Validate checks the input and returns it as it is stored: the base URL with no trailing `/`
// and no model for an empty one.
func (in CreateInput) Validate() (CreateInput, error) {
	if err := validateName(errcode.Create, in.Name); err != nil {
		return in, err
	}
	base, err := parseBaseURL(errcode.Create, in.BaseURL)
	if err != nil {
		return in, err
	}
	in.BaseURL = base
	if in.APIKey != nil {
		if err := validateAPIKey(errcode.Create, *in.APIKey); err != nil {
			return in, err
		}
	}
	if in.Model != nil {
		if err := validateModel(errcode.Create, *in.Model); err != nil {
			return in, err
		}
		if *in.Model == "" {
			in.Model = nil
		}
	}
	return in, nil
}

func validateName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("the name has %d characters, not between 1 and %d", n, MaxNameLength))
	}
	return nil
}

func validateAPIKey(op errcode.Operation, key APIKey) error {
	switch k := string(key); {
	case k == "" || len(k) > MaxAPIKeyBytes:
		return invalid(op, fmt.Sprintf("the API key is not between 1 and %d bytes", MaxAPIKeyBytes))
	case strings.HasPrefix(k, secretMarker):
		return invalid(op, "the API key begins with the marker of an encrypted secret")
	}
	return nil
}

func validateModel(op errcode.Operation, model string) error {
	if n := utf8.RuneCountInString(model); n > MaxModelLength {
		return invalid(op, fmt.Sprintf("the model has %d characters, over the limit %d", n, MaxModelLength))
	}
	return nil
}

// parseBaseURL checks s and returns it with no trailing `/`. The errors do not repeat s, which
// may hold a password, and do not wrap the error of url.Parse, which quotes it.
func parseBaseURL(op errcode.Operation, s string) (string, error) {
	if n := utf8.RuneCountInString(s); n < 1 || n > MaxBaseURLLength {
		return "", invalid(op, fmt.Sprintf("the base URL has %d characters, not between 1 and %d", n, MaxBaseURLLength))
	}
	// url.Parse drops an empty fragment, so the mark is looked for in the text.
	if strings.Contains(s, "#") {
		return "", invalid(op, "the base URL has a fragment")
	}
	// Spaces are refused and not removed, as a name is not trimmed.
	if strings.ContainsFunc(s, unicode.IsSpace) {
		return "", invalid(op, "the base URL has a space")
	}
	trimmed := strings.TrimRight(s, "/")
	u, err := url.Parse(trimmed)
	switch {
	case err != nil:
		return "", invalid(op, "the base URL is not a URL")
	case u.Scheme != "http" && u.Scheme != "https":
		return "", invalid(op, "the base URL is not an http or https address")
	case u.Hostname() == "":
		return "", invalid(op, "the base URL names no host")
	case !validPort(u):
		return "", invalid(op, "the base URL has a port that is not between 1 and 65535")
	case u.User != nil:
		return "", invalid(op, "the base URL has user information")
	case u.RawQuery != "" || u.ForceQuery:
		return "", invalid(op, "the base URL has a query")
	}
	return trimmed, nil
}

// validPort reports whether u names no port, or one between 1 and 65535. A colon with no port
// after it is not valid.
func validPort(u *url.URL) bool {
	if u.Port() == "" {
		return !strings.HasSuffix(u.Host, ":")
	}
	_, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && strings.Trim(u.Port(), "0") != ""
}

// NameTaken is the conflict of a name the user has used.
func NameTaken(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("a connection of this name exists")
}

// UserNotReady is the conflict of a write on the connections of a user that is not ready.
func UserNotReady(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the user is not ready")
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each once.
func ValidateBulkIDs(ids []ID) error {
	switch {
	case len(ids) == 0:
		return invalid(errcode.Read, "no connection is named")
	case len(ids) > MaxBulkItems:
		return invalid(errcode.Read, fmt.Sprintf("%d connections are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[ID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(errcode.Read, fmt.Sprintf("the connection %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// Filter is the filter of the connection search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	FieldID   *query.UUIDFilter
	Name      *query.StringFilter
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the connection search sorts by.
type OrderField int

// The order fields of the connection search.
const (
	OrderName OrderField = iota
	OrderCreatedAt
	OrderUpdatedAt
)

// SearchInput is the input of the connection search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// CreateOperation is the save of a connection: an update of the user.
func CreateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "create_chat_connection", errcode.Create)}
}

// GetOperation is the read of a connection: a read of its user.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_chat_connection", errcode.Read)}
}

// BulkGetOperation is the read of connections by id: a read of the user of each.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_chat_connections", errcode.Read)}
}

// SearchOperation is the search of the connections of the acting user: a read of the user.
func SearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "search_chat_connections", errcode.Search)}
}
