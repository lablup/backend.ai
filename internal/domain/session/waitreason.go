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

// WaitReason is why a pending session waits, as the acting user may see it.
type WaitReason struct {
	Kind WaitKind
	// Message is nil when the acting user may not read what it names: the session of a
	// dependency, or a resource policy of a limit.
	Message *string
}

// The messages of WaitNoAgent. They differ, so the classification of the scan deletes only the
// reasons it wrote.
const (
	// NoCapacityMessage is what the classification of the pending sessions finds.
	NoCapacityMessage = "No schedulable agent of the resource group has free capacity for the requested resources."
	// NoAgentMessage is what the placement and the GPU scan find.
	NoAgentMessage = "No agent of the resource group with room for the request meets its GPU, architecture and designated agent conditions."
)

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
