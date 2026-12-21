package problem

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// ContentType is the media type of a problem response.
const ContentType = "application/problem+json"

// TypePrefix starts the type of a problem; the error_code follows it.
const TypePrefix = "https://api.backend.ai/probs/"

const (
	serverDomain  errcode.ErrorDomain = "server"
	requestDomain errcode.ErrorDomain = "request"

	opHandle errcode.Operation = "handle"
	opParse  errcode.Operation = "parse"

	// levelTrace is the log level of an error the caller caused (4xx).
	levelTrace slog.Level = -8
)

// Body is the body of a problem response (RFC 7807).
type Body struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	ErrorCode string `json:"error_code"`
	Msg       string `json:"msg,omitempty"`
	Data      *Data  `json:"data,omitempty"`
}

// Data is the extra data of a problem. Errors lists the fields of an input validation
// failure; GraphQL puts the same list in `extensions.errors`.
type Data struct {
	Errors []validate.FieldError `json:"errors"`
}

// Status returns the HTTP status of an error kind.
func Status(k errcode.Kind) int {
	switch k {
	case errcode.InvalidInput:
		return http.StatusBadRequest
	case errcode.Unauthorized:
		return http.StatusUnauthorized
	case errcode.Forbidden:
		return http.StatusForbidden
	case errcode.NotFound:
		return http.StatusNotFound
	case errcode.Conflict:
		return http.StatusConflict
	case errcode.NotImplemented:
		return http.StatusNotImplemented
	case errcode.TooManyRequests:
		return http.StatusTooManyRequests
	case errcode.BadGateway:
		return http.StatusBadGateway
	case errcode.Unavailable:
		return http.StatusServiceUnavailable
	case errcode.Internal:
		return http.StatusInternalServerError
	}
	return http.StatusInternalServerError
}

// Of returns the status and the body of err. An error that carries no errcode.Error
// is an internal system error. A 5xx body has no msg. An input validation failure
// carries its field list in Data.
func Of(err error) (int, Body) {
	var e *errcode.Error
	if !errors.As(err, &e) {
		e = errcode.NewSystem(serverDomain, opHandle, errcode.Internal)
	}
	status := Status(e.Kind)
	b := Body{
		Type:      TypePrefix + e.Code(),
		Title:     http.StatusText(status),
		ErrorCode: e.Code(),
	}
	if status < http.StatusInternalServerError {
		b.Msg = e.Msg
		var invalid *validate.Error
		var fields entityext.FieldErrors
		switch {
		case errors.As(err, &invalid):
			b.Data = &Data{Errors: invalid.Fields}
		case errors.As(err, &fields):
			b.Data = &Data{Errors: fieldsOf(fields)}
		}
	}
	return status, b
}

// fieldsOf turns the invalid fields of an entity extension value into the fields of a
// problem. The message of a field stays out of the response, as for a validation failure.
func fieldsOf(fields entityext.FieldErrors) []validate.FieldError {
	out := make([]validate.FieldError, len(fields))
	for i, f := range fields {
		out[i] = validate.FieldError{Field: f.Path, Rule: f.Rule}
	}
	return out
}

// Failure is a failed request to log.
type Failure struct {
	Status int
	// Code is the error_code of the response.
	Code string
	Err  error
	// Attrs are added to the line.
	Attrs []slog.Attr
}

// Log logs a failed request once: at trace level for a 4xx and at error level for a
// 5xx.
func Log(ctx context.Context, f Failure) {
	level := levelTrace
	if f.Status >= http.StatusInternalServerError {
		level = slog.LevelError
	}
	attrs := append(slices.Clone(f.Attrs), slog.Int("status", f.Status), slog.String("error_code", f.Code), slog.Any("error", f.Err))
	slog.LogAttrs(ctx, level, "request failed", attrs...)
}

// Write writes err as a problem response and logs it once: at trace level for a 4xx
// and at error level for a 5xx.
func Write(w http.ResponseWriter, r *http.Request, err error) {
	status, body := Of(err)
	Log(r.Context(), Failure{Status: status, Code: body.ErrorCode, Err: err, Attrs: []slog.Attr{slog.String("method", r.Method), slog.String("path", r.URL.Path)}})
	w.Header().Set("Content-Type", ContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ResponseError is the ResponseErrorHandlerFunc of an oapi-codegen strict server: an
// error a handler returned.
func ResponseError(w http.ResponseWriter, r *http.Request, err error) { Write(w, r, err) }

// RequestError is the RequestErrorHandlerFunc and the ErrorHandlerFunc of an
// oapi-codegen server: a request that cannot be decoded or whose parameters do not
// bind. It answers 400.
func RequestError(w http.ResponseWriter, r *http.Request, err error) {
	var e *errcode.Error
	if errors.As(err, &e) {
		Write(w, r, err)
		return
	}
	Write(w, r, errcode.NewSystem(requestDomain, opParse, errcode.InvalidInput).WithMsg(err.Error()).Wrap(err))
}
