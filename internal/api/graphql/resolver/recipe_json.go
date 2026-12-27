package resolver

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// writtenValue is a value of the input argument as the request wrote it. The value gqlgen
// gives a JSON field rounds a number written in the query to a float64 and makes an empty
// list written there a null.
type writtenValue struct {
	oc *graphql.OperationContext
	// v is nil for a value that is not written in the query.
	v *ast.Value
}

func writtenInput(ctx context.Context) writtenValue {
	w := writtenValue{oc: graphql.GetOperationContext(ctx)}
	return w.of(graphql.GetFieldContext(ctx).Field.Arguments.ForName("input").Value)
}

// of is v, or the default of its variable when the request did not give the variable.
func (w writtenValue) of(v *ast.Value) writtenValue {
	w.v = v
	if v == nil || v.Kind != ast.Variable || v.VariableDefinition == nil || v.VariableDefinition.DefaultValue == nil {
		return w
	}
	if _, given := sentVariables(w.oc)[v.Raw]; !given {
		w.v = v.VariableDefinition.DefaultValue
	}
	return w
}

func (w writtenValue) field(name string) writtenValue {
	if w.v == nil || w.v.Kind != ast.ObjectValue {
		return writtenValue{oc: w.oc}
	}
	return w.of(w.v.Children.ForName(name))
}

// item is the i-th item of a list. A list input also takes one item with no brackets.
func (w writtenValue) item(i int) writtenValue {
	switch {
	case w.v == nil || w.v.Kind == ast.Variable:
		return writtenValue{oc: w.oc}
	case w.v.Kind == ast.ListValue:
		return w.of(w.v.Children[i].Value)
	}
	return w
}

// fields are the fields at path of an object the request wrote, in the query or in a variable.
// The value gqlgen gives holds the schema defaults of the others as well.
func (w writtenValue) fields(path ...string) (map[string]jsontext.Value, error) {
	var out map[string]jsontext.Value
	if w.v == nil {
		return out, nil
	}
	var raw bytes.Buffer
	if err := w.encode(jsontext.NewEncoder(&raw), w.v); err != nil {
		return nil, fmt.Errorf("write the value: %w", err)
	}
	if err := json.Unmarshal(raw.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("read the written value: %w", err)
	}
	for _, name := range path {
		next := out[name]
		out = nil
		if len(next) == 0 {
			break
		}
		if err := json.Unmarshal(next, &out); err != nil {
			return nil, fmt.Errorf("read the written %s: %w", name, err)
		}
	}
	return out, nil
}

// json writes the value as JSON with the numbers as written. A value the request gave in a
// variable is that of decoded, which keeps them already.
func (w writtenValue) json(decoded []byte) (jsontext.Value, error) {
	if w.v == nil || w.v.Kind == ast.Variable {
		return decoded, nil
	}
	var out bytes.Buffer
	if err := w.encode(jsontext.NewEncoder(&out), w.v); err != nil {
		return nil, fmt.Errorf("write the value: %w", err)
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

func (w writtenValue) encode(enc *jsontext.Encoder, v *ast.Value) error {
	v = w.of(v).v
	switch v.Kind {
	case ast.ObjectValue:
		return w.encodeObject(enc, v)
	case ast.ListValue:
		return w.encodeList(enc, v)
	case ast.IntValue, ast.FloatValue, ast.BooleanValue:
		return enc.WriteValue(jsontext.Value(v.Raw))
	case ast.StringValue, ast.BlockValue, ast.EnumValue:
		return enc.WriteToken(jsontext.String(v.Raw))
	case ast.Variable:
		raw, err := json.Marshal(w.oc.Variables[v.Raw])
		if err != nil {
			return err
		}
		return enc.WriteValue(raw)
	case ast.NullValue:
	}
	return enc.WriteToken(jsontext.Null)
}

func (w writtenValue) encodeObject(enc *jsontext.Encoder, v *ast.Value) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, c := range v.Children {
		// A field whose variable has no value is left out.
		if c.Value.Kind == ast.Variable {
			_, given := w.oc.Variables[c.Value.Raw]
			if !given && c.Value.VariableDefinition.DefaultValue == nil {
				continue
			}
		}
		if err := enc.WriteToken(jsontext.String(c.Name)); err != nil {
			return err
		}
		if err := w.encode(enc, c.Value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

func (w writtenValue) encodeList(enc *jsontext.Encoder, v *ast.Value) error {
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, c := range v.Children {
		if err := w.encode(enc, c.Value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

const sentVariablesKey = "sentVariables"

// sentVariableNames is the extension that keeps the names of the variables a request gives:
// the variables of an operation also hold the defaults of the ones it does not give.
type sentVariableNames struct{}

func (sentVariableNames) ExtensionName() string { return "SentVariableNames" }

func (sentVariableNames) Validate(graphql.ExecutableSchema) error { return nil }

func (sentVariableNames) MutateOperationParameters(ctx context.Context, params *graphql.RawParams) *gqlerror.Error {
	names := make(map[string]struct{}, len(params.Variables))
	for name := range params.Variables {
		names[name] = struct{}{}
	}
	graphql.GetOperationContext(ctx).Stats.SetExtension(sentVariablesKey, names)
	return nil
}

func sentVariables(oc *graphql.OperationContext) map[string]struct{} {
	names, _ := oc.Stats.GetExtension(sentVariablesKey).(map[string]struct{})
	return names
}
