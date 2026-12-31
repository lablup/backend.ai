package migration

import (
	"slices"

	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// refs is the names a parse tree refers to.
type refs struct {
	relations []*pg.RangeVar
	types     []string
	functions []string
	sequences []string
}

func (r *refs) walk(msg protoreflect.Message) {
	switch node := msg.Interface().(type) {
	case *pg.RangeVar:
		r.relations = append(r.relations, node)
	case *pg.TypeName:
		r.types = append(r.types, qualifiedName(names(node.GetNames())))
	case *pg.FuncCall:
		name := qualifiedName(names(node.GetFuncname()))
		r.functions = append(r.functions, name)
		if name == "nextval" {
			r.sequences = append(r.sequences, constants(node.GetArgs())...)
		}
	}
	msg.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.Kind() != protoreflect.MessageKind:
		case field.IsList():
			list := value.List()
			for i := range list.Len() {
				r.walk(list.Get(i).Message())
			}
		default:
			r.walk(value.Message())
		}
		return true
	})
}

// constants returns the string constants of the arguments, a cast (`'x'::regclass`) included.
func constants(args []*pg.Node) []string {
	var out []string
	for _, arg := range args {
		if cast := arg.GetTypeCast(); cast != nil {
			arg = cast.GetArg()
		}
		if s := arg.GetAConst().GetSval(); s != nil {
			parts, err := tokens(s.GetSval())
			if err == nil {
				ids := identifiers(parts)
				out = append(out, slices.DeleteFunc(ids, func(w string) bool { return w == "." || w == "public" })...)
			}
		}
	}
	return out
}
