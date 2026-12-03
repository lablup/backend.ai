package entity

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// DomainKind is the entity kind of a domain.
type DomainKind struct{}

// Type returns "domain".
func (DomainKind) Type() Type { return "domain" }

// DomainID identifies a domain.
type DomainID = ID[DomainKind]

// DomainName is the natural key of a domain. Make it from a string with
// ParseDomainName; a value read from the database is used as it is.
type DomainName string

// KeyName returns the key column name.
func (DomainName) KeyName() string { return "domain_name" }

// MaxDomainNameLength is the length limit of a domain name in characters, the size of
// the `domains.name` column.
const MaxDomainNameLength = 64

// ParseDomainName checks that s is a domain name: 1 to MaxDomainNameLength characters
// of valid UTF-8 without a NUL character.
func ParseDomainName(s string) (DomainName, error) {
	n := utf8.RuneCountInString(s)
	switch {
	case n == 0:
		return "", fmt.Errorf("parse domain name: empty")
	case n > MaxDomainNameLength:
		return "", fmt.Errorf("parse domain name: %d characters, over the limit %d", n, MaxDomainNameLength)
	case !utf8.ValidString(s):
		return "", fmt.Errorf("parse domain name: not valid UTF-8")
	case strings.ContainsRune(s, 0):
		return "", fmt.Errorf("parse domain name: contains a NUL character")
	}
	return DomainName(s), nil
}
