// Package frametest is the test entity of the API frame: one tag and one GraphQL
// type that are not in the real schema (api/graphql, api/openapi). Its schema sources
// are in graphql/schema and rest/schema; the code generated from them is in
// graphql/gen and rest/gen. Tests use it to check that an operation added with its
// schema file and its registration line responds, and that an errcode error takes the
// problem and GraphQL error shapes. Only test files import it.
package frametest
