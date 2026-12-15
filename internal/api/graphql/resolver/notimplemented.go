package resolver

import (
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// notImplementedDomain is the errcode domain of a resolver nobody has written.
const notImplementedDomain errcode.ErrorDomain = "graphql"

// mutationType is the GraphQL type of the writes.
const mutationType = "Mutation"

// notImplemented is the body of a resolver gqlgen wrote from the schema and an entity Story
// has not implemented yet (`resolver.gotpl` in internal/api/graphql). The error is
// `graphql_<operation>_not-implemented` with status 501, and the server keeps answering. The
// input is validated before the resolver runs. The operation follows the field: the verb of a
// mutation (create, restore, purge, soft-delete, else update), a search for a field that answers
// a page, a connection or an aggregate, else read. When a Story changes the return type of a
// field, delete its stub and generate it again, or gqlgen keeps the old signature.
func notImplemented(typeName, field, result string) error {
	return errcode.NewSystem(notImplementedDomain, operationOf(typeName, field, result), errcode.NotImplemented).
		WithMsg(typeName + "." + field + " is not implemented")
}

func operationOf(typeName, field, result string) errcode.Operation {
	if typeName != mutationType {
		for _, sfx := range []string{"Page", "Connection", "Aggregate"} {
			if strings.HasSuffix(result, sfx) {
				return errcode.Search
			}
		}
		return errcode.Read
	}
	verb := strings.ToLower(field)
	for _, p := range []string{"admin", "scoped", "my", "partialbulk", "atomicbulk"} {
		verb = strings.TrimPrefix(verb, p)
	}
	switch {
	case strings.HasPrefix(verb, "create"):
		return errcode.Create
	case strings.HasPrefix(verb, "restore"):
		return errcode.Restore
	case strings.HasPrefix(verb, "purge"):
		return errcode.Purge
	case strings.HasPrefix(verb, "delete"):
		return errcode.SoftDelete
	}
	return errcode.Update
}
