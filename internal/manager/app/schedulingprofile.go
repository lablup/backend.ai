package app

// schedulingProfileSlot is the slot of the SchedulingProfile (REST tag schedulingprofiles). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type schedulingProfileSlot struct{ emptySlot }
