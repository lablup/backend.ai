package gatewayauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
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
	// IngressGatewayID is the ingress gateway the settings are for, nil once it is deleted.
	IngressGatewayID *ingressgateway.IngressGatewayID
	// TokenHash is the hash of the component token of that ingress gateway the Gateway is to have, nil
	// while none was issued for it.
	TokenHash []byte
	State     State
	// Reason says why the settings are not applied.
	Reason string
}

// Target is an authenticated ingress gateway with a Gateway and what is saved of that Gateway. The
// settings of the ingress gateway are applied only when Record, the one of its present Gateway, has its
// IngressGatewayID and StateApplied. A record of a Gateway the ingress gateway left does not count.
type Target struct {
	IngressGatewayID ingressgateway.IngressGatewayID
	Location         Location
	// Record is nil when nothing is saved of the Gateway. It may be of another ingress gateway.
	Record *Record
	// TokenValid is true when Record is of the ingress gateway and the api takes its token.
	TokenValid bool
	// RotationDue is true when that token is older than the rotation period.
	RotationDue bool
}

// Write is the state of the Gateway of an ingress gateway to save.
type Write struct {
	IngressGatewayID ingressgateway.IngressGatewayID
	Location         Location
	// TokenHash is the hash of the record as read, nil when the Gateway had no record of the
	// ingress gateway. A record that has another hash by now is not written.
	TokenHash []byte
	State     State
	Reason    string
}
