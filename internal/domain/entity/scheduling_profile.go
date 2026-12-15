package entity

// SchedulingProfileKind is the entity kind of a scheduling profile.
type SchedulingProfileKind struct{}

// Type returns "scheduling_profile".
func (SchedulingProfileKind) Type() Type { return "scheduling_profile" }

// SchedulingProfileID identifies a scheduling profile.
type SchedulingProfileID = ID[SchedulingProfileKind]
