package entity

// AgentKind is the entity kind of an agent.
type AgentKind struct{}

// Type returns "agent".
func (AgentKind) Type() Type { return "agent" }

// AgentID identifies an agent.
type AgentID = ID[AgentKind]
