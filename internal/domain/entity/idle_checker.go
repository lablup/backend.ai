package entity

// IdleCheckerKind is the entity kind of an idle checker.
type IdleCheckerKind struct{}

// Type returns "idle_checker".
func (IdleCheckerKind) Type() Type { return "idle_checker" }

// IdleCheckerID identifies an idle checker.
type IdleCheckerID = ID[IdleCheckerKind]
