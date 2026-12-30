package ingressfrontend

// The judgement of an app request that carries an access token (BEP-1092).

import (
	"crypto/sha256"
	"crypto/subtle"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// AccessLoginOperation is the creation of the access login of an app: the open of the app, with
// the UPDATE of the ingress.
func AccessLoginOperation() rbac.SingleOp {
	op := OpenAppOperation()
	op.CodeOperation = errcode.Create
	return op
}

// AppAddress is the address an app request names. Domain is the wildcard domain of a group.
type AppAddress struct {
	Subdomain string
	Domain    string
	Port      int
}

// ParseAppHost splits the host of a request into the name, the domain and the port of an
// address. The host is not case-sensitive and a host with no port is on DefaultHTTPSPort. It is
// false for a host that cannot be the host of an address.
func ParseAppHost(host string) (AppAddress, bool) {
	port := DefaultHTTPSPort
	if name, text, found := strings.Cut(host, ":"); found {
		n, err := strconv.ParseUint(text, 10, 16)
		if err != nil || n == 0 {
			return AppAddress{}, false
		}
		host, port = name, int(n)
	}
	// Checked before lower-casing: some non-ASCII letters lower-case to ASCII ones.
	if strings.ContainsFunc(host, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '.'
	}) {
		return AppAddress{}, false
	}
	subdomain, domain, found := strings.Cut(strings.ToLower(host), ".")
	if !found || subdomain == "" || domain == "" {
		return AppAddress{}, false
	}
	return AppAddress{Subdomain: subdomain, Domain: domain, Port: port}, true
}

// HashComponentToken is the hash a component token is saved as.
func HashComponentToken(text string) TokenHash {
	sum := sha256.Sum256([]byte(text))
	return sum[:]
}

// PresentedToken is the access token of a request. It holds no text of the token.
type PresentedToken struct {
	// ID is the row id of a `<row id>.<secret>` token. It is nil for a JWT moved from an earlier
	// version.
	ID *ingressfrontend.AccessTokenID
	// Hash is the SHA-256 of the secret part when ID is set, and of the whole text otherwise.
	Hash TokenHash
}

// jwtDots is the number of dots of a JWT.
const jwtDots = 2

// ParseAuthorization reads the access token of the values of the Authorization header: one value
// of the scheme Bearer or BackendAI. The token is `<row id>.<secret>`, whose secret has no dot, or
// a JWT. No other text is a token, so the secret alone or a JWT after a row id is refused.
func ParseAuthorization(values []string) (PresentedToken, bool) {
	if len(values) != 1 {
		return PresentedToken{}, false
	}
	scheme, text, found := strings.Cut(values[0], " ")
	if !found || (!strings.EqualFold(scheme, "Bearer") && !strings.EqualFold(scheme, "BackendAI")) ||
		text == "" || strings.ContainsAny(text, " \t") {
		return PresentedToken{}, false
	}
	var out PresentedToken
	hashed := text
	dots := strings.Count(text, ".")
	// uuid.Parse also reads other forms; a token has the canonical one only.
	if row, secret, _ := strings.Cut(text, "."); dots == 1 && len(row) == len(uuid.Nil.String()) {
		if parsed, err := uuid.Parse(row); err == nil {
			id := entity.NewFieldID[ingressfrontend.AccessTokenKind](parsed)
			out.ID, hashed = &id, secret
		}
	}
	if out.ID == nil && dots != jwtDots {
		return PresentedToken{}, false
	}
	sum := sha256.Sum256([]byte(hashed))
	out.Hash = sum[:]
	return out, true
}

// AccessCredential is what a token row holds to judge a request.
type AccessCredential struct {
	IngressID ingress.IngressID
	Hash      TokenHash
	// ExpiresAt is nil for a token a dependency of a deployment group refers to only.
	ExpiresAt *time.Time
	// User is the user of a personal token.
	User *TokenUser
}

// TokenUser is the user of a personal token.
type TokenUser struct {
	ID       entity.UserID
	DomainID entity.DomainID
	// Role is the value of users.role.
	Role   string
	Active bool
}

// Allows reports whether the token p is this unexpired token of the ingress, and its user, if it
// has one, is active. The permission of the user is not checked here.
func (c AccessCredential) Allows(of ingress.IngressID, p PresentedToken, now time.Time) bool {
	hashOK := subtle.ConstantTimeCompare(p.Hash, c.Hash) == 1
	return hashOK && c.IngressID == of &&
		(c.ExpiresAt == nil || now.Before(*c.ExpiresAt)) &&
		(c.User == nil || c.User.Active)
}

// AppFrontend is the frontend of an address and its ingress.
type AppFrontend struct {
	ID        ingressfrontend.FrontendID
	IngressID ingress.IngressID
}

// OpenAppOperation is the open of the app of an ingress: the UPDATE of the ingress.
func OpenAppOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionUpdate, ActionName: "open_app", CodeOperation: errcode.Read}}
}
