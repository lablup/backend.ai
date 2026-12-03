// Package validate checks the input of a request before an operation runs. The rules
// are the `validate` struct tags that code generation makes from the schema
// (`x-oapi-codegen-extra-tags` in OpenAPI, `@goTag` in GraphQL); an entity writes no
// validation code.
//
// A Validator checks the tags with go-playground/validator and rejects a NUL character
// in any string of the input. A failure is an errcode.InvalidInput
// (`request_validate_bad-request`) that wraps an *Error: one FieldError per field and
// rule, the field named by its JSON path. The input value is in neither the error nor
// the log.
//
// REST: Middleware is an oapi-codegen strict server middleware that checks the request
// body. GraphQL: FieldMiddleware is a gqlgen field middleware that checks the arguments
// of a field before its resolver runs. The app builds one Validator and passes it to
// both.
//
// The package uses `any` where validator, oapi-codegen and gqlgen require it
// (anyBoundaries of tools/codecheck).
package validate
