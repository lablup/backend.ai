package vfolder

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
)

// FileTokenAlgorithm is the alg of the token header. The verifier accepts this algorithm only,
// whatever the header says.
const FileTokenAlgorithm = "HS256"

// MinFileTokenKeyBytes is the shortest signing key: 256 bits.
const MinFileTokenKeyBytes = 32

// tokenParts is the number of parts of a compact JWT.
const tokenParts = 3

type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	KID string `json:"kid"`
}

// FileTokenClaims are the claims of a file token. Aud is the name of the Storage Proxy and Sub the
// id of the user the token is issued to.
type FileTokenClaims struct {
	Aud          string          `json:"aud"`
	Sub          string          `json:"sub"`
	Iat          int64           `json:"iat"`
	Exp          int64           `json:"exp"`
	VFolderID    string          `json:"vfolder_id"`
	QuotaScopeID string          `json:"quota_scope_id"`
	Volume       string          `json:"volume"`
	Operations   []FileOperation `json:"operations"`
	PathPrefix   string          `json:"path_prefix"`
	ReadOnly     bool            `json:"read_only"`
	// RelativePath is the folder of the vfolder relative to the volume root, as the Storage Proxy
	// reported it. Empty means `<kind>/<scope id>/<vfolder id>`.
	RelativePath string `json:"relative_path,omitempty"`
}

// Allows reports whether the token allows the operation. A read-only token allows no operation
// that changes the files.
func (c FileTokenClaims) Allows(o FileOperation) bool {
	return (o.Reads() || !c.ReadOnly) && slices.Contains(c.Operations, o)
}

// Covers reports whether the valid file path p is the path prefix or below it.
func (c FileTokenClaims) Covers(p string) bool {
	return c.PathPrefix == RootPath || p == c.PathPrefix || strings.HasPrefix(p, c.PathPrefix+"/")
}

// ValidFilePath reports whether p is a path inside a vfolder: RootPath, or names separated by `/`
// with no empty, `.` or `..` name, at most MaxPathPrefixBytes long and without a NUL.
func ValidFilePath(p string) bool {
	return len(p) <= MaxPathPrefixBytes && fs.ValidPath(p) && !strings.ContainsRune(p, 0)
}

// FileTokenKeys are what a Storage Proxy verifies file tokens with: its name, which is the aud of
// the tokens, and the signing keys by kid. It does not print or log a key.
type FileTokenKeys struct {
	Name string
	Keys map[string][]byte
}

// String lists the name and the kids.
func (k FileTokenKeys) String() string {
	return fmt.Sprintf("FileTokenKeys{name: %s, kids: %v (keys hidden)}", k.Name, slices.Sorted(maps.Keys(k.Keys)))
}

// GoString is String.
func (k FileTokenKeys) GoString() string { return k.String() }

// LogValue logs the name and the kids.
func (k FileTokenKeys) LogValue() slog.Value {
	return slog.GroupValue(slog.String("name", k.Name), slog.Any("kids", slices.Sorted(maps.Keys(k.Keys))))
}

// DecodeFileTokenKeys decodes the keys by kid, each standard base64 of at least
// MinFileTokenKeyBytes. The error does not repeat a key.
func DecodeFileTokenKeys(encoded map[string]string) (map[string][]byte, error) {
	keys := make(map[string][]byte, len(encoded))
	for kid, enc := range encoded {
		if kid == "" {
			return nil, fmt.Errorf("a key has an empty kid")
		}
		key, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return nil, fmt.Errorf("key %q is not base64", kid)
		}
		if len(key) < MinFileTokenKeyBytes {
			return nil, fmt.Errorf("key %q is shorter than %d bytes", kid, MinFileTokenKeyBytes)
		}
		keys[kid] = key
	}
	return keys, nil
}

func tokenMAC(key []byte, signing string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signing))
	return mac.Sum(nil)
}

// SignFileToken returns the compact JWT of the claims signed with key under kid.
func SignFileToken(kid string, key []byte, c FileTokenClaims) (string, error) {
	h, err := json.Marshal(tokenHeader{Alg: FileTokenAlgorithm, Typ: "JWT", KID: kid})
	if err != nil {
		return "", err
	}
	p, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(h) + "." + enc.EncodeToString(p)
	return signing + "." + enc.EncodeToString(tokenMAC(key, signing)), nil
}

func decodePart[T any](part string, v *T) error {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// Verify returns the claims of a token that is signed with the key of its kid under
// FileTokenAlgorithm, is for this Storage Proxy, has not expired at now and names a path prefix
// inside the vfolder. The error tells which check failed and holds no key.
func (k FileTokenKeys) Verify(token string, now time.Time) (FileTokenClaims, error) {
	var none FileTokenClaims
	parts := strings.Split(token, ".")
	if len(parts) != tokenParts {
		return none, fmt.Errorf("the token is not a compact JWT")
	}
	var h tokenHeader
	if err := decodePart(parts[0], &h); err != nil {
		return none, fmt.Errorf("the token header does not decode: %w", err)
	}
	if h.Alg != FileTokenAlgorithm {
		return none, fmt.Errorf("the token algorithm is not %s", FileTokenAlgorithm)
	}
	key, ok := k.Keys[h.KID]
	if !ok {
		return none, fmt.Errorf("the token kid is unknown")
	}
	sig, err := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	if err != nil || !hmac.Equal(sig, tokenMAC(key, parts[0]+"."+parts[1])) {
		return none, fmt.Errorf("the token signature is wrong")
	}
	var c FileTokenClaims
	if err := decodePart(parts[1], &c); err != nil {
		return none, fmt.Errorf("the token claims do not decode: %w", err)
	}
	if c.Aud != k.Name {
		return none, fmt.Errorf("the token is for another Storage Proxy")
	}
	if now.Unix() >= c.Exp {
		return none, fmt.Errorf("the token has expired")
	}
	if !ValidFilePath(c.PathPrefix) {
		return none, fmt.Errorf("the token path prefix is not a path inside the vfolder")
	}
	return c, nil
}
