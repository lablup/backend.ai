// Package pageinput converts the page arguments of REST and GraphQL to query.Page and
// rejects a request that mixes the two forms, with an errcode.InvalidInput. It
// imports internal/domain/errcode and internal/domain/query.
package pageinput
