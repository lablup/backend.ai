package app

// agentResourceSlot is the slot of the AgentResource (REST tag agentresources). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type agentResourceSlot struct{ emptySlot }
