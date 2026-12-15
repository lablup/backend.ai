// Package restfilter converts the filter inputs every REST entity shares (`StringFilter`,
// `IntFilter`, `DecimalFilter`, `DateTimeFilter`, `UUIDFilter`, the enum filter, the labels
// filter and the order direction) into the filters of internal/domain/query.
//
// Each tag generates its own copy of the shared types, so a converter takes the Input type
// of this package and a handler converts the pointer of the generated type to it:
//
//	restfilter.String((*restfilter.StringInput)(f.Name))
//
// The conversion compiles while the generated type keeps the fields of the schema. The
// labels filter holds pointers of the generated filter types, which do not convert as one:
// a handler converts each field and builds the LabelInput of `Some`, `Every` and `None`:
//
//	restfilter.Label(&restfilter.LabelInput{
//		Key: (*restfilter.StringInput)(f.Key), ID: (*restfilter.UUIDInput)(f.Id), ...})
//
// A converter that can fail takes the invalid function of the entity (the InvalidFilter of its
// api package), which makes the error of a filter the entity cannot apply.
package restfilter
