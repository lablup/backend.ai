package app

// agentSlot is the slot of the Agent (REST tag agents). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type agentSlot struct{ emptySlot }
