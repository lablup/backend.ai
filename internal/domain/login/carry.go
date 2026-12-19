package login

import (
	"encoding/json"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// carryVersion is the version of the stored form of a Carry.
const carryVersion = 1

// Carry is what a login keeps between the request that asked for more input and the one that
// answers it: the name that was entered (the failure count is by it), what the method keeps, and
// what to show again at login/state.
type Carry struct {
	Username string
	// Method is the Carry of the InputRequest.
	Method []byte
	Prompt string
	Fields []InputField
	// Steps is how many input_required steps the login has taken, this one included.
	Steps int
}

// Accepted keeps the inputs the step asked for: a name that is not one of its Fields is dropped, so
// a client cannot send values the method did not ask for.
func (c Carry) Accepted(inputs map[string]string) map[string]string {
	out := make(map[string]string, len(c.Fields))
	for _, f := range c.Fields {
		if v, ok := inputs[f.Name]; ok {
			out[f.Name] = v
		}
	}
	return out
}

type carryJSON struct {
	V        int         `json:"v"`
	Username string      `json:"username"`
	Method   []byte      `json:"method"`
	Prompt   string      `json:"prompt,omitempty"`
	Fields   []fieldJSON `json:"fields"`
	Steps    int         `json:"steps,omitempty"`
}

type fieldJSON struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Secret bool   `json:"secret"`
}

// Encode is the stored form of the Carry.
func (c Carry) Encode() ([]byte, error) {
	out := carryJSON{V: carryVersion, Username: c.Username, Method: c.Method, Prompt: c.Prompt, Fields: make([]fieldJSON, len(c.Fields)), Steps: c.Steps}
	for i, f := range c.Fields {
		out.Fields[i] = fieldJSON(f)
	}
	return json.Marshal(out)
}

// ErrCarry is the error of a stored Carry that does not decode.
var ErrCarry = errors.New("the stored carry of the login does not decode")

// DecodeCarry reads the stored form of a Carry.
func DecodeCarry(raw []byte) (Carry, error) {
	var in carryJSON
	if err := json.Unmarshal(raw, &in); err != nil || in.V != carryVersion {
		return Carry{}, ErrCarry
	}
	c := Carry{Username: in.Username, Method: in.Method, Prompt: in.Prompt, Fields: make([]InputField, len(in.Fields)), Steps: in.Steps}
	for i, f := range in.Fields {
		c.Fields[i] = InputField(f)
	}
	return c, nil
}

// ResolvedKind is what the link of an external identity to a user came to.
type ResolvedKind string

// The kinds of Resolved.
const (
	// ResolvedUser is a user the identity is linked to, or was linked to or created now.
	ResolvedUser ResolvedKind = "user"
	// ResolvedDenied is an identity the instance does not let in: the policy denies it, the
	// account has no user to link, or the username or email belongs to another user.
	ResolvedDenied ResolvedKind = "denied"
	// ResolvedInactive is a user that is not active.
	ResolvedInactive ResolvedKind = "inactive"
	// ResolvedApprovalPending is a user that waits for the approval of an administrator.
	ResolvedApprovalPending ResolvedKind = "approval_pending"
	// ResolvedLinkRequired is an identity that asks the user to log in to the existing account.
	ResolvedLinkRequired ResolvedKind = "link_required"
)

// Resolved is the user an external identity is, or why it is not one.
type Resolved struct {
	Kind ResolvedKind
	// UserID is the user of ResolvedUser, ResolvedInactive and ResolvedApprovalPending.
	UserID entity.UserID
	// Linked is true for a user the identity was linked to by this login (the link of the same
	// verified email). The ACR of the IdP is not trusted to skip the second factor of such a user.
	Linked bool
}
