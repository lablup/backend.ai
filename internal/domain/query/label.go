package query

// EntityLabelFilter matches the labels of an entity. The conditions that are set apply
// together to one label row, so a key and a value condition limit the same label.
type EntityLabelFilter struct {
	Key        *StringFilter
	Value      *StringFilter
	EntityType *StringFilter
	EntityID   *UUIDFilter
	FieldID    *UUIDFilter
	CreatedAt  *TimeFilter
	UpdatedAt  *TimeFilter
}

// IsEmpty reports whether the filter sets no condition: a filter with no operator is none.
func (f EntityLabelFilter) IsEmpty() bool {
	return !hasStringOperator(f.Key) && !hasStringOperator(f.Value) && !hasStringOperator(f.EntityType) &&
		!hasUUIDOperator(f.EntityID) && !hasUUIDOperator(f.FieldID) &&
		!hasTimeOperator(f.CreatedAt) && !hasTimeOperator(f.UpdatedAt)
}

func hasStringOperator(f *StringFilter) bool { return f != nil && *f != (StringFilter{}) }

func hasUUIDOperator(f *UUIDFilter) bool {
	return f != nil && (f.Equals != nil || f.NotEquals != nil || f.In != nil || f.NotIn != nil)
}

func hasTimeOperator(f *TimeFilter) bool { return f != nil && *f != (TimeFilter{}) }

// EntityLabelRelationFilter is the condition of the search of an entity on its labels. Some,
// Every and None take a filter that holds at least one condition. Every holds for an entity
// with no label. Exists true matches an entity with a label and false one with none.
type EntityLabelRelationFilter struct {
	Some   *EntityLabelFilter
	Every  *EntityLabelFilter
	None   *EntityLabelFilter
	Exists *bool
}
