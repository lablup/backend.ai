package entity

// ExecutionEnvironmentKind is the entity kind of an execution environment.
type ExecutionEnvironmentKind struct{}

// Type returns "execution_environment".
func (ExecutionEnvironmentKind) Type() Type { return "execution_environment" }

// ExecutionEnvironmentID identifies an execution environment.
type ExecutionEnvironmentID = ID[ExecutionEnvironmentKind]
