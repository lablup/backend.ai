package entity

// DomainKind is the entity kind of a domain.
type DomainKind struct{}

// Type returns "domain".
func (DomainKind) Type() Type { return "domain" }

// DomainID identifies a domain.
type DomainID = ID[DomainKind]

// DomainName is the natural key of a domain.
type DomainName string

// KeyName returns the key column name.
func (DomainName) KeyName() string { return "domain_name" }
