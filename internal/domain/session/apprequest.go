package session

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxAppRequestSize is the total size in bytes of the names and values of the arguments and the
// environment variables of one request.
const MaxAppRequestSize = 64 * 1024

// AppOperation is what a request asks of an app.
type AppOperation string

// The operations of an app.
const (
	AppStart AppOperation = "start"
	AppStop  AppOperation = "stop"
)

// AppRequestStatus is how far a request is.
type AppRequestStatus string

// The statuses. Only a pending request is superseded by a later one. The worker makes a request
// running before it calls the kernel.
const (
	AppRequestPending    AppRequestStatus = "pending"
	AppRequestRunning    AppRequestStatus = "running"
	AppRequestSucceeded  AppRequestStatus = "succeeded"
	AppRequestFailed     AppRequestStatus = "failed"
	AppRequestSuperseded AppRequestStatus = "superseded"
)

// Finished reports whether the request is ended. A finished request does not change again and is
// deleted after the retention period.
func (s AppRequestStatus) Finished() bool {
	return s == AppRequestSucceeded || s == AppRequestFailed || s == AppRequestSuperseded
}

// AppRequestFilter is the filter of a search of requests. The conditions that are set apply
// together.
type AppRequestFilter struct {
	Status    *query.EnumFilter[AppRequestStatus]
	AppName   *query.StringFilter
	Operation *query.EnumFilter[AppOperation]
}

// AppRequestOrderField is a field a search of requests sorts by.
type AppRequestOrderField int

// The order fields of a request.
const (
	AppRequestOrderCreatedAt AppRequestOrderField = iota + 1
)

// AppRequestSearchInput is the input of a search of the requests of a session.
type AppRequestSearchInput struct {
	Filter AppRequestFilter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[AppRequestOrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// AppArgument is one option of the command of an app: the name alone, or followed by values.
// The name holds no =, so that a value written into it is not returned as a name.
type AppArgument struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// AppRequestKind is the field kind of a request to start or stop an app of a session.
type AppRequestKind struct{}

// FieldType returns "session_app_request".
func (AppRequestKind) FieldType() entity.Type { return "session_app_request" }

// AppRequestID identifies a request to start or stop an app.
type AppRequestID = entity.FieldID[AppRequestKind]

// AppRequest is a request to start or stop an app of the main kernel of a session. The values of
// the environment variables and of the arguments may be secrets: no error, log or API answer
// holds them.
type AppRequest struct {
	ID        AppRequestID
	SessionID entity.SessionID
	KernelID  entity.KernelID
	AppName   string
	Operation AppOperation
	Arguments []AppArgument
	Environ   map[string]string
	Status    AppRequestStatus
	// ErrorMessage is why a failed request failed.
	ErrorMessage *string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// IngressID is the ingress of the app as the request is read, nil when it has none. It is
	// not filtered by the READ of the caller: an API answers it to a caller with that READ.
	IngressID *ingress.IngressID
}

// ArgumentNames returns the names of the arguments, in the order of the request.
func (r AppRequest) ArgumentNames() []string {
	out := make([]string, len(r.Arguments))
	for i, a := range r.Arguments {
		out[i] = a.Name
	}
	return out
}

// EnvironNames returns the names of the environment variables, sorted.
func (r AppRequest) EnvironNames() []string {
	out := make([]string, 0, len(r.Environ))
	for name := range r.Environ {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// StartAppInput is the input of a start of an app. The arguments the app needs are checked by the
// worker, which reads the service definition of the image.
type StartAppInput struct {
	Name      string
	Arguments []AppArgument
	Environ   []EnvironInput
}

// Validate checks the form and the size of the input. reserved are the names of environment
// variables a request cannot set. An error holds no value of the input.
func (in StartAppInput) Validate(reserved []string) error {
	size := 0
	arguments := make(map[string]bool, len(in.Arguments))
	for i, a := range in.Arguments {
		if a.Name == "" || strings.ContainsAny(a.Name, "=\x00") || arguments[a.Name] {
			return invalidAppInput(fmt.Sprintf("arguments[%d].name is empty, repeated or holds = or a NUL character", i))
		}
		arguments[a.Name] = true
		size += len(a.Name)
		for _, v := range a.Values {
			if strings.ContainsRune(v, 0) {
				return invalidAppInput(fmt.Sprintf("arguments[%d] has a NUL character in a value", i))
			}
			size += len(v)
		}
	}
	environ := make(map[string]bool, len(in.Environ))
	for i, e := range in.Environ {
		switch {
		case !isEnvironName(e.Key) || environ[e.Key]:
			return invalidAppInput(fmt.Sprintf("environ[%d] has a repeated or invalid name", i))
		case slices.Contains(reserved, e.Key):
			return invalidAppInput(fmt.Sprintf("environ[%d] is %s, a variable of the kernel", i, e.Key))
		case strings.ContainsRune(e.Value, 0):
			return invalidAppInput(fmt.Sprintf("environ[%d] has a NUL character in its value", i))
		}
		environ[e.Key] = true
		size += len(e.Key) + len(e.Value)
	}
	if size > MaxAppRequestSize {
		return invalidAppInput(fmt.Sprintf("the arguments and environ are %d bytes, over the limit %d", size, MaxAppRequestSize))
	}
	return nil
}

// isEnvironName reports whether name is a letter or _ followed by letters, digits and _.
func isEnvironName(name string) bool {
	for i, c := range name {
		switch {
		case c == '_', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && c >= '0' && c <= '9':
		default:
			return false
		}
	}
	return name != ""
}

// CheckAppRequest refuses a request on a session that is not running or is asked to stop or
// terminate.
func CheckAppRequest(s Session) error {
	if s.State != StateRunning {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the session is not running")
	}
	if s.DesiredState != DesiredRunning {
		return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the stop or termination of the session is requested")
	}
	return nil
}

// UnknownApp is the error of a name that is not an app of the session.
func UnknownApp() error { return invalidAppInput("the session has no app of this name") }

func invalidAppInput(msg string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
}
