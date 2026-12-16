package vfolderfiletokenservice

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"time"
)

// Algorithm is the alg of the token header. The Storage Proxy fixes the algorithm per key and
// does not take it from the header.
const Algorithm = "HS256"

type header struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
	KID string `json:"kid"`
}

// Claims are the claims of a file token. Aud is the name of the Storage Proxy and Sub the id of
// the user the token is issued to.
type Claims struct {
	Aud          string   `json:"aud"`
	Sub          string   `json:"sub"`
	Iat          int64    `json:"iat"`
	Exp          int64    `json:"exp"`
	VFolderID    string   `json:"vfolder_id"`
	QuotaScopeID string   `json:"quota_scope_id"`
	Volume       string   `json:"volume"`
	Operations   []string `json:"operations"`
	PathPrefix   string   `json:"path_prefix"`
	ReadOnly     bool     `json:"read_only"`
}

// sign returns the compact JWT of the claims signed with key under kid.
func sign(kid string, key []byte, c Claims) (string, error) {
	h, err := json.Marshal(header{Alg: Algorithm, Typ: "JWT", KID: kid})
	if err != nil {
		return "", err
	}
	p, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(h) + "." + enc.EncodeToString(p)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

func unix(t time.Time) int64 { return t.Unix() }
