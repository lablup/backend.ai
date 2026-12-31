package problem

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Removed are the fields a request body does not take, of the requests of Method.
type Removed struct {
	Method string
	// Path, when not empty, limits the check to the requests of that path.
	Path    string
	Message string
	Fields  []string
}

// RejectFields answers 400 to a request whose body names a field of r. The decoder of a strict
// server drops a field its input does not have, so the request would pass as if the field had
// taken effect.
func RejectFields(r Removed) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Method != r.Method || (r.Path != "" && req.URL.Path != r.Path) {
				next.ServeHTTP(w, req)
				return
			}
			body, err := io.ReadAll(req.Body)
			if err != nil {
				RequestError(w, req, err)
				return
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			// The decoder reads the first value, as the strict server does, which reports a body
			// that is not an object.
			var fields map[string]json.RawMessage
			if json.NewDecoder(bytes.NewReader(body)).Decode(&fields) == nil {
				for name := range fields {
					if slices.ContainsFunc(r.Fields, func(f string) bool { return strings.EqualFold(name, f) }) {
						RequestError(w, req, errors.New(r.Message))
						return
					}
				}
			}
			next.ServeHTTP(w, req)
		})
	}
}
