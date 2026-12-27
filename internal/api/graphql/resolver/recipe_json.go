package resolver

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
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

// of is v, or the default of its variable when the request gave the variable no other value.
func (w writtenValue) of(v *ast.Value) writtenValue {
	w.v = v
	if v == nil || v.Kind != ast.Variable || v.VariableDefinition == nil || v.VariableDefinition.DefaultValue == nil {
		return w
	}
	written := v.VariableDefinition.DefaultValue
	got, err := json.Marshal(w.oc.Variables[v.Raw], json.Deterministic(true))
	if err == nil && isValueOf(written, got) {
		w.v = written
	}
	return w
}

// isValueOf reports whether got is the value of the written default: a list written as one
// item with no brackets is the list of that item.
func isValueOf(written *ast.Value, got jsontext.Value) bool {
	t := written.ExpectedType
	if t != nil && t.Elem != nil && written.Kind != ast.ListValue && written.Kind != ast.NullValue {
		var items []jsontext.Value
		if json.Unmarshal(got, &items) != nil || len(items) != 1 {
			return false
		}
		got = items[0]
	}
	switch written.Kind {
	case ast.ObjectValue:
		var fields map[string]jsontext.Value
		if json.Unmarshal(got, &fields) != nil || len(fields) != len(written.Children) {
			return false
		}
		return !slices.ContainsFunc(written.Children, func(c *ast.ChildValue) bool {
			v, ok := fields[c.Name]
			return !ok || !isValueOf(c.Value, v)
		})
	case ast.ListValue:
		var items []jsontext.Value
		if json.Unmarshal(got, &items) != nil || len(items) != len(written.Children) {
			return false
		}
		for i, c := range written.Children {
			if !isValueOf(c.Value, items[i]) {
				return false
			}
		}
		return true
	case ast.Variable, ast.IntValue, ast.FloatValue, ast.StringValue, ast.BlockValue,
		ast.BooleanValue, ast.NullValue, ast.EnumValue:
	}
	def, err := written.Value(nil)
	if err != nil {
		return false
	}
	want, err := json.Marshal(def)
	return err == nil && bytes.Equal(want, got)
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
