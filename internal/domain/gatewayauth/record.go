package gatewayauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
)

// tokenBytes is the number of random bytes of a component token.
const tokenBytes = 32

// NewToken returns a new random component token.
func NewToken() Token {
	b := make([]byte, tokenBytes)
	// rand.Read does not fail; it crashes the process instead.
	_, _ = rand.Read(b)
	return Token(base64.RawURLEncoding.EncodeToString(b))
}

// Hash is the SHA-256 of the text of the token, which is how it is saved.
func (t Token) Hash() []byte {
	sum := sha256.Sum256([]byte(t))
	return sum[:]
}

// State says how far the settings of a Gateway are.
type State string

const (
	// StatePending is for settings the Gateway does not enforce yet.
	StatePending State = "pending"
	// StateApplied is for settings the Gateway enforces.
	StateApplied State = "applied"
	// StateFailed is for settings that could not be written.
	StateFailed State = "failed"
)

// Location names a Gateway of an execution environment.
type Location struct {
	Environment entity.ExecutionEnvironmentID
	Namespace   string
	Name        string
}

// Record is what is saved of the settings of a Gateway.
type Record struct {
	Location Location
	// IngressID is the ingress the settings are for, nil once it is deleted.
	IngressID *ingress.IngressID
	// TokenHash is the hash of the component token of that ingress the Gateway is to have, nil
	// while none was issued for it.
	TokenHash []byte
	State     State
	// Reason says why the settings are not applied.
	Reason string
}

// Target is an authenticated ingress with a Gateway and what is saved of that Gateway. The
// settings of the ingress are applied only when Record, the one of its present Gateway, has its
// IngressID and StateApplied. A record of a Gateway the ingress left does not count.
type Target struct {
	IngressID ingress.IngressID
	Location  Location
	// Record is nil when nothing is saved of the Gateway. It may be of another ingress.
	Record *Record
	// TokenValid is true when Record is of the ingress and the api takes its token.
	TokenValid bool
	// RotationDue is true when that token is older than the rotation period.
	RotationDue bool
}

// Holder names a lease and the server that is to hold it.
type Holder struct {
	Lease  string
	Holder string
}

// Write is the state of the Gateway of an ingress to save.
type Write struct {
	IngressID ingress.IngressID
	Location  Location
	// TokenHash is the hash of the record as read, nil when the Gateway had no record of the
	// ingress. A record that has another hash by now is not written.
	TokenHash []byte
	State     State
	Reason    string
}
