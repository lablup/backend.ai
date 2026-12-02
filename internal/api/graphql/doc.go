// Package graphql holds the gqlgen configuration of the API (gqlgen.yml) and the
// generate directive that runs it. The generated executor and models are in gen, the
// hand-written resolvers in resolver.
package graphql

//go:generate go tool gqlgen generate --config gqlgen.yml
