package problem

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Removed are the fields a request body does not take, of the requests of Method.
type Removed struct {
	Method string
	// Path, when not empty, limits the check to the requests of that path. A segment `{name}`
	// stands for any one segment.
	Path    string
	Message string
	Fields  []string
	// In, when not empty, names the objects the fields are refused in, in place of the body
	// itself (`component.deployment`, `components[].deployment` for each item of a list). The
	// response then names each field refused.
	In []string
}

// RejectFields answers 400 to a request whose body names a field of r. The decoder of a strict
// server drops a field its input does not have, so the request would pass as if the field had
// taken effect.
func RejectFields(r Removed) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Method != r.Method || !r.covers(req.URL.Path) {
				next.ServeHTTP(w, req)
				return
			}
			body, err := io.ReadAll(req.Body)
			if err != nil {
				RequestError(w, req, err)
				return
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			if err := r.refuse(body); err != nil {
				RequestError(w, req, err)
				return
			}
			next.ServeHTTP(w, req)
		})
	}
}

// covers reports whether the check applies to the requests of path.
func (r Removed) covers(path string) bool {
	if r.Path == "" {
		return true
	}
	return slices.EqualFunc(strings.Split(r.Path, "/"), strings.Split(path, "/"), func(want, got string) bool {
		return want == got || got != "" && strings.HasPrefix(want, "{") && strings.HasSuffix(want, "}")
	})
}

// refuse returns the error of a body that names a field of r, and nil for any other.
func (r Removed) refuse(body []byte) error {
	// The decoder reads the first value, as the strict server does, which reports a body that
	// is not an object.
	var value json.RawMessage
	if json.NewDecoder(bytes.NewReader(body)).Decode(&value) != nil {
		return nil
	}
	if len(r.In) == 0 {
		if len(r.named(value, "")) > 0 {
			return errors.New(r.Message)
		}
		return nil
	}
	var found entityext.FieldErrors
	for _, path := range r.In {
		for _, object := range objectsAt(value, strings.Split(path, ".")) {
			found = append(found, r.named(object.value, object.path+".")...)
		}
	}
	if len(found) == 0 {
		return nil
	}
	return errcode.NewSystem(requestDomain, opParse, errcode.InvalidInput).WithMsg(r.Message).Wrap(found)
}

// named lists the fields of r that the object value holds, each below prefix. A name matches
// in any case, as for the decoder.
func (r Removed) named(value json.RawMessage, prefix string) entityext.FieldErrors {
	var fields map[string]json.RawMessage
	if json.Unmarshal(value, &fields) != nil {
		return nil
	}
	var out entityext.FieldErrors
	for _, f := range r.Fields {
		for name := range fields {
			if strings.EqualFold(name, f) {
				out = append(out, entityext.FieldError{Path: prefix + f, Rule: "unknown", Msg: r.Message})
				break
			}
		}
	}
	return out
}

// located is a value of a body and its path.
type located struct {
	path  string
	value json.RawMessage
}

// objectsAt returns the values of body at the path of segments. A segment ending in `[]`
// stands for each item of the list of that name.
func objectsAt(body json.RawMessage, segments []string) []located {
	found := []located{{value: body}}
	for _, segment := range segments {
		name, list := strings.CutSuffix(segment, "[]")
		var next []located
		for _, at := range found {
			var fields map[string]json.RawMessage
			if json.Unmarshal(at.value, &fields) != nil {
				continue
			}
			path := name
			if at.path != "" {
				path = at.path + "." + name
			}
			for _, key := range slices.Sorted(maps.Keys(fields)) {
				if !strings.EqualFold(key, name) {
					continue
				}
				if !list {
					next = append(next, located{path: path, value: fields[key]})
					continue
				}
				var items []json.RawMessage
				if json.Unmarshal(fields[key], &items) != nil {
					continue
				}
				for i, item := range items {
					next = append(next, located{path: fmt.Sprintf("%s[%d]", path, i), value: item})
				}
			}
		}
		found = next
	}
	return found
}
