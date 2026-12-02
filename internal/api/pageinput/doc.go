// Package pageinput converts the page arguments of REST and GraphQL (limit and offset) to
// query.Page and rejects a negative one, with an errcode.InvalidInput. It imports
// internal/domain/errcode and internal/domain/query.
package pageinput
