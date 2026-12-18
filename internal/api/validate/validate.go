package validate

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/go-playground/validator/v10"

	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// Domain and Operation make the error_code of an input validation failure.
const (
	Domain    errcode.ErrorDomain = "request"
	Operation errcode.Operation   = "validate"
)

// DecimalRule is the validate rule of a REST field of the `Decimal` schema.
const DecimalRule = "decimal"

// NetworkDriverRule is the validate rule of the name of a network driver.
const NetworkDriverRule = "network_driver_name"

// FieldError is one field that broke one rule.
type FieldError struct {
	// Field is the path of the field in the input: JSON names, `[index]` for a list element.
	Field string `json:"field"`
	// Rule is the tag that failed, for example min, max, email.
	Rule string `json:"rule"`
	// Param is the parameter of the rule, for example 64 for max.
	Param string `json:"param,omitempty"`
}

// Error lists the fields of an input that broke a rule. It carries no value of the input.
type Error struct {
	Fields []FieldError
}

func (e *Error) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + " " + f.Rule + "=" + f.Param
	}
	return "invalid input: " + strings.Join(parts, ", ")
}

// Validator checks the `validate` tags of an input.
type Validator struct {
	v *validator.Validate
	// mu holds the read lock while the validator checks and the write lock while it learns the
	// custom types of a new input type; known is the set of input types it has walked.
	mu    sync.RWMutex
	known map[reflect.Type]bool
}

// New returns a Validator whose field names are the JSON names.
func New() *Validator {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		return name
	})
	// The `decimal` rule is the format of the GraphQL `Decimal` scalar, for a REST field of the
	// `Decimal` schema, which oapi-codegen makes a string.
	if err := v.RegisterValidation(DecimalRule, func(fl validator.FieldLevel) bool {
		return scalar.IsDecimal(fl.Field().String())
	}); err != nil {
		panic(err)
	}
	if err := v.RegisterValidation(NetworkDriverRule, func(fl validator.FieldLevel) bool {
		return resourcegroup.IsNetworkDriverName(fl.Field().String())
	}); err != nil {
		panic(err)
	}
	return &Validator{v: v, known: map[reflect.Type]bool{}}
}

// Struct checks a struct or a pointer to one (not nil), nested objects and `dive` lists included.
func (v *Validator) Struct(in any) error {
	v.learn(reflect.TypeOf(in))
	v.mu.RLock()
	defer v.mu.RUnlock()
	return result(v.v.Struct(in))
}

// List checks the elements of a list of structs.
func (v *Validator) List(list any) error {
	v.learn(reflect.TypeOf(list))
	v.mu.RLock()
	defer v.mu.RUnlock()
	return result(v.v.Var(list, "dive"))
}

// varTag checks a value against a tag, with the lock of Struct held, and returns the validator error.
func (v *Validator) varTag(value any, tag string) error {
	v.learn(reflect.TypeOf(value))
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.v.Var(value, tag)
}

// learn registers the custom type function of every update field type reachable from t that the
// validator has not seen: a `patch.Value[T]` of oapi-codegen and a `graphql.Omittable[T]` of gqlgen.
// Both are structs, and `min`, `max`, `unique` and `dive` panic on a struct, so the rules
// check the value the field holds, a pointer to it, or a nil pointer while it is omitted or null:
// `omitnil` skips a nil pointer and a rule without it rejects one.
func (v *Validator) learn(t reflect.Type) {
	if v.seen(t) {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.walk(t)
}

func (v *Validator) seen(t reflect.Type) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.known[t]
}

func (v *Validator) walk(t reflect.Type) {
	if t == nil || v.known[t] {
		return
	}
	v.known[t] = true
	if k := t.Kind(); k == reflect.Pointer || k == reflect.Slice || k == reflect.Array || k == reflect.Map {
		v.walk(t.Elem())
		return
	}
	if t.Kind() != reflect.Struct {
		return
	}
	if inner, ok := updateValue(t); ok {
		v.v.RegisterCustomTypeFunc(updateFieldValue, reflect.Zero(t).Interface())
		v.walk(inner)
		return
	}
	for i := range t.NumField() {
		if f := t.Field(i); f.IsExported() {
			v.walk(f.Type)
		}
	}
}

const (
	patchGetter      = "Get"
	omittableGetter  = "ValueOK"
	patchValuePrefix = "Value["
	omittablePrefix  = "Omittable["
	patchPackage     = "github.com/lablup/backend.ai/internal/domain/patch"
	omittablePackage = "github.com/99designs/gqlgen/graphql"
)

// updateValue reports whether t is a `patch.Value[T]` or a `graphql.Omittable[T]` and returns T.
func updateValue(t reflect.Type) (reflect.Type, bool) {
	getter := ""
	switch {
	case t.PkgPath() == patchPackage && strings.HasPrefix(t.Name(), patchValuePrefix):
		getter = patchGetter
	case t.PkgPath() == omittablePackage && strings.HasPrefix(t.Name(), omittablePrefix):
		getter = omittableGetter
	default:
		return nil, false
	}
	m, ok := t.MethodByName(getter)
	if !ok || m.Type.NumOut() != 2 {
		return nil, false
	}
	return m.Type.Out(0), true
}

// updateFieldValue is the custom type function of an update field: the value of a field that is
// set, as a pointer to it, and a nil pointer of that type for a field that is omitted or null.
func updateFieldValue(f reflect.Value) any {
	inner, _ := updateValue(f.Type())
	getter := patchGetter
	if f.Type().PkgPath() == omittablePackage {
		getter = omittableGetter
	}
	elem := inner
	if inner.Kind() == reflect.Pointer {
		elem = inner.Elem()
	}
	out := f.MethodByName(getter).Call(nil)
	val, set := out[0], out[1].Bool()
	if !set || (val.Kind() == reflect.Pointer || val.Kind() == reflect.Slice || val.Kind() == reflect.Map) && val.IsNil() {
		return reflect.Zero(reflect.PointerTo(elem)).Interface()
	}
	if val.Kind() == reflect.Pointer {
		return val.Interface()
	}
	p := reflect.New(elem)
	p.Elem().Set(val)
	return p.Interface()
}

// result turns the validator error into an errcode.InvalidInput that wraps an *Error. An error that
// is not a validation failure is returned as an internal error.
func result(err error) error {
	list, ok := err.(validator.ValidationErrors)
	if err == nil || !ok {
		if err != nil {
			err = fmt.Errorf("validate input: %w", err)
		}
		return err
	}
	fields := make([]FieldError, len(list))
	for i, fe := range list {
		fields[i] = FieldError{Field: fieldPath(fe.Namespace()), Rule: fe.Tag(), Param: fe.Param()}
	}
	return errcode.NewSystem(Domain, Operation, errcode.InvalidInput).WithMsg("invalid input").Wrap(&Error{Fields: fields})
}

// fieldPath drops the type name and the `Body.` of a REST request object from a namespace.
func fieldPath(namespace string) string {
	if !strings.HasPrefix(namespace, "[") {
		_, namespace, _ = strings.Cut(namespace, ".")
	}
	return strings.TrimPrefix(namespace, "Body.")
}
