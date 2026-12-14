package entityext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxSettingsSize is the size limit of a `settings` value in bytes: the length of the jsonb
// text form (`octet_length(settings::text)`), which the CHECK of the column uses.
const MaxSettingsSize = 8192

// ErrorDomain is the domain of the errors of this package.
const ErrorDomain errcode.ErrorDomain = "entityext"

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewSystem(ErrorDomain, op, errcode.InvalidInput).WithMsg(msg)
}

// invalidSettings is invalid input at the path `settings`, with the rule that failed.
func invalidSettings(op errcode.Operation, rule, msg string) *errcode.Error {
	return invalid(op, msg).Wrap(FieldErrors{{Path: "settings", Rule: rule, Msg: msg}})
}

// Settings is the `settings` value of an entity row: a JSON object of at most MaxSettingsSize
// bytes. The zero value is `{}`. It reads and writes a jsonb column as it is (it implements
// json.Marshaler and json.Unmarshaler, which pgx uses for jsonb); an entity extension reads it
// with DecodeSettings.
type Settings struct {
	raw json.RawMessage
}

// NewSettings checks raw and returns it as Settings: a JSON object (not null, an array or a
// scalar) of at most MaxSettingsSize bytes in the jsonb text form.
func NewSettings(raw []byte) (Settings, error) { return newSettings(errcode.Update, raw) }

func newSettings(op errcode.Operation, raw []byte) (Settings, error) {
	compact := bytes.NewBuffer(make([]byte, 0, len(raw)))
	if err := json.Compact(compact, raw); err != nil {
		return Settings{}, invalidSettings(op, "invalid", "settings is not valid JSON")
	}
	if c := compact.Bytes(); len(c) == 0 || c[0] != '{' {
		return Settings{}, invalidSettings(op, "type", "settings must be a JSON object")
	}
	if unstorableEscape(compact.Bytes()) {
		return Settings{}, invalidSettings(op, "invalid", "settings has a character that cannot be stored")
	}
	n, err := jsonbTextSize(compact.Bytes())
	if err != nil {
		return Settings{}, invalidSettings(op, "invalid", "settings is not valid JSON")
	}
	if n > MaxSettingsSize {
		return Settings{}, invalidSettings(op, "size", fmt.Sprintf("settings is over the limit of %d bytes", MaxSettingsSize))
	}
	return Settings{raw: compact.Bytes()}, nil
}

// JSON returns the value as JSON. The zero value is `{}`.
func (s Settings) JSON() json.RawMessage {
	if len(s.raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return s.raw
}

// MarshalJSON writes the object.
func (s Settings) MarshalJSON() ([]byte, error) { return s.JSON(), nil }

// UnmarshalJSON checks and reads the object.
func (s *Settings) UnmarshalJSON(b []byte) error {
	v, err := NewSettings(b)
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// DecodeSettings reads the stored s into the struct T of an entity extension. An unknown field
// is an error: a stored row that does not decode is a server data problem (errcode.Internal).
func DecodeSettings[T any](s Settings) (T, error) {
	var v T
	dec := json.NewDecoder(bytes.NewReader(s.JSON()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, errcode.NewSystem(ErrorDomain, errcode.Read, errcode.Internal).Wrap(err)
	}
	return v, nil
}

// EncodeSettings makes the Settings of the struct of an entity extension. It does not escape
// `<`, `>` and `&`.
func EncodeSettings[T any](v T) (Settings, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return Settings{}, invalid(errcode.Update, "settings cannot be encoded: "+err.Error())
	}
	return NewSettings(buf.Bytes())
}

// unstorableEscape reports whether a string of the JSON text has a `\u` escape that jsonb
// rejects: `\u0000`, a high surrogate with no low surrogate after it, or a lone low
// surrogate. Go decodes such an escape to U+FFFD without an error, so the text is read as it is.
func unstorableEscape(raw []byte) bool {
	hex4 := func(i int) (rune, bool) {
		if i+6 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
			return 0, false
		}
		v, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 32)
		return rune(v), err == nil
	}
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case !inString:
			inString = c == '"'
		case c == '"':
			inString = false
		case c == '\\':
			if i+1 >= len(raw) || raw[i+1] != 'u' {
				i++
				continue
			}
			r, ok := hex4(i)
			switch {
			case !ok || r == 0:
				return true
			case r >= 0xdc00 && r <= 0xdfff:
				return true
			case r >= 0xd800 && r <= 0xdbff:
				lo, ok := hex4(i + 6)
				if !ok || lo < 0xdc00 || lo > 0xdfff {
					return true
				}
				i += 11
			default:
				i += 5
			}
		}
	}
	return false
}

// jsonbTextSize is the length of the value in the text form of PostgreSQL jsonb: `: ` and
// `, ` as separators, a string with the escapes of jsonb (`"`, `\`, the control characters),
// and a number the way numeric prints it (an exponent is expanded).
func jsonbTextSize(raw []byte) (int, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	type frame struct {
		obj bool
		idx int
	}
	var stack []frame
	size := 0
	sep := func() {
		if len(stack) == 0 {
			return
		}
		f := &stack[len(stack)-1]
		switch {
		case !f.obj && f.idx > 0:
			size += 2
		case f.obj && f.idx%2 == 0 && f.idx > 0:
			size += 2
		case f.obj && f.idx%2 == 1:
			size += 2
		}
		f.idx++
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return size, nil
		}
		if err != nil {
			return 0, err
		}
		switch t := tok.(type) {
		case json.Delim:
			if t == '{' || t == '[' {
				sep()
				size++
				stack = append(stack, frame{obj: t == '{'})
			} else {
				size++
				stack = stack[:len(stack)-1]
			}
		case string:
			sep()
			size += jsonbStringSize(t)
		case json.Number:
			sep()
			size += jsonbNumberSize(string(t))
		case bool:
			sep()
			size += len(strconv.FormatBool(t))
		case nil:
			sep()
			size += len("null")
		}
	}
}

func jsonbStringSize(s string) int {
	n := 2
	for _, r := range s {
		switch {
		case r == '"' || r == '\\' || r == '\b' || r == '\f' || r == '\n' || r == '\r' || r == '\t':
			n += 2
		case r < 0x20:
			n += 6
		default:
			n += utf8.RuneLen(r)
		}
	}
	return n
}

// maxExponent bounds the exponent jsonbNumberSize expands; a larger one is over the limit.
const maxExponent = 1_000_000

// jsonbNumberSize is the length of a JSON number as numeric prints it: a number without an
// exponent as written, one with an exponent expanded to its digits.
func jsonbNumberSize(s string) int {
	mant, exps, hasExp := strings.Cut(strings.ToLower(s), "e")
	if !hasExp {
		return len(s)
	}
	exp, err := strconv.ParseInt(exps, 10, 64)
	if err != nil || exp > maxExponent || exp < -maxExponent {
		return MaxSettingsSize + 1
	}
	neg := strings.HasPrefix(mant, "-")
	mant = strings.TrimPrefix(mant, "-")
	ip, fp, _ := strings.Cut(mant, ".")
	digits := strings.TrimLeft(ip+fp, "0")
	sign := 0
	if neg {
		sign = 1
	}
	if digits == "" {
		return sign + 1
	}
	e10 := int(exp) - len(fp)
	if e10 >= 0 {
		return sign + len(digits) + e10
	}
	frac := -e10
	intDigits := max(len(digits)-frac, 1)
	return sign + intDigits + 1 + frac
}
