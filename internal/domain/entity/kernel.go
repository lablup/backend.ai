package entity

// KernelKind is the field kind of a kernel, a row owned by a session.
type KernelKind struct{}

// FieldType returns "kernel".
func (KernelKind) FieldType() Type { return "kernel" }

// KernelID identifies a kernel.
type KernelID = FieldID[KernelKind]

// KernelGroupKind is the field kind of a kernel group, a row owned by a session.
type KernelGroupKind struct{}

// FieldType returns "kernel_group".
func (KernelGroupKind) FieldType() Type { return "kernel_group" }

// KernelGroupID identifies a kernel group.
type KernelGroupID = FieldID[KernelGroupKind]

// ResourceAllocationKind is the field kind of a resource allocation of a kernel.
type ResourceAllocationKind struct{}

// FieldType returns "resource_allocation".
func (ResourceAllocationKind) FieldType() Type { return "resource_allocation" }

// ResourceAllocationID identifies a resource allocation.
type ResourceAllocationID = FieldID[ResourceAllocationKind]

// SessionAppRequestKind is the field kind of a request to start or stop an app, a row owned by a
// session.
type SessionAppRequestKind struct{}

// FieldType returns "session_app_request".
func (SessionAppRequestKind) FieldType() Type { return "session_app_request" }

// SessionAppRequestID identifies a request to start or stop an app.
type SessionAppRequestID = FieldID[SessionAppRequestKind]
