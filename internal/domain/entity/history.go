package entity

// TransitionHistoryKind is the field kind of a row of transition_history. A row outlives
// its target (an audit record), so it has no owner entity of its own.
type TransitionHistoryKind struct{}

// FieldType returns "transition_history".
func (TransitionHistoryKind) FieldType() Type { return "transition_history" }

// TransitionHistoryID identifies a row of transition_history.
type TransitionHistoryID = FieldID[TransitionHistoryKind]
