package session

import "fmt"

// WaitKind is why a pending session waits.
type WaitKind string

// The wait kinds, in the order the scheduler checks them.
const (
	WaitDependencyFailed WaitKind = "dependency_failed"
	WaitDependency       WaitKind = "dependency"
	WaitStartTime        WaitKind = "start_time"
	WaitSessionLimit     WaitKind = "session_limit"
	WaitNoAgent          WaitKind = "no_agent"
	WaitResourceLimit    WaitKind = "resource_limit"
)

// NoAgentMessage is the message of WaitNoAgent.
const NoAgentMessage = "No schedulable agent of the resource group has room for the requested resources."

// ResourceLimit is the limit of a slot in a resource policy that a request goes past.
type ResourceLimit struct {
	// Scope is user, project or domain.
	Scope string
	// PerGroup is true for the policy of the scope in the resource group of the session.
	PerGroup bool
	Slot     string
	Quantity string
}

// Message is the message of WaitResourceLimit.
func (l ResourceLimit) Message() string {
	group := ""
	if l.PerGroup {
		group = " for this resource group"
	}
	return fmt.Sprintf("The request goes past the limit of %s %s in the resource policy of the %s%s.", l.Quantity, l.Slot, l.Scope, group)
}
