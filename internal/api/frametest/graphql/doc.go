// Package graphql holds the gqlgen configuration of the test entity and the go:generate
// line that runs it. The generated executor and models are in gen, the resolvers in
// resolver. The schema is api/graphql/common.graphqls and the files in schema.
package graphql

//go:generate go tool gqlgen generate --config gqlgen.yml
