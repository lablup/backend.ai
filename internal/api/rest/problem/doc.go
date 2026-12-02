// Package problem turns an errcode error into an application/problem+json response:
// the status of the kind, the body (type, title, error_code, msg) and one log line.
// A 4xx body shows the msg of the error, a 5xx body shows the title only. The
// handlers of an oapi-codegen server are ResponseError (an error a handler returned)
// and RequestError (a request that does not decode or bind). It imports
// internal/domain/errcode.
package problem
