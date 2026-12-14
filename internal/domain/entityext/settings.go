package entityext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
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

// A `\uXXXX` escape of a JSON string: the prefix `\u` and the hex digits.
const (
	escapePrefixLen = len(`\u`)
	escapeHexDigits = 4
	escapeLen       = escapePrefixLen + escapeHexDigits
	// escapeKindAt is the offset of the letter after the backslash.
	escapeKindAt = len(`\`)
	// escapeAdvance and pairAdvance move the scan to the last byte of one escape and of a
	// surrogate pair; the loop adds the byte after it.
	escapeAdvance = escapeLen - 1
	pairAdvance   = 2*escapeLen - 1
)

// unstorableEscape reports whether a string of the JSON text has a `\u` escape that jsonb
// rejects: `\u0000`, a high surrogate with no low surrogate after it, or a lone low
// surrogate. Go decodes such an escape to U+FFFD without an error, so the text is read as it is.
func unstorableEscape(raw []byte) bool {
	hex4 := func(i int) (rune, bool) {
		if i+escapeLen > len(raw) || raw[i] != '\\' || raw[i+escapeKindAt] != 'u' {
			return 0, false
		}
		v, err := strconv.ParseUint(string(raw[i+escapePrefixLen:i+escapeLen]), 16, 32)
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
			if i+escapeKindAt >= len(raw) || raw[i+escapeKindAt] != 'u' {
				i++
				continue
			}
			r, ok := hex4(i)
			switch {
			case !ok || r == 0:
				return true
			case utf16.IsSurrogate(r):
				lo, ok := hex4(i + escapeLen)
				if !ok || utf16.DecodeRune(r, lo) == unicode.ReplacementChar {
					return true
				}
				i += pairAdvance
			default:
				i += escapeAdvance
			}
		}
	}
	return false
}

// Sizes in the jsonb text form: the separators `, ` and `: `, the quotes of a string, a short
// escape (`\n`), and the key and value slots of an object member.
const (
	separatorSize   = len(", ")
	quoteSize       = len(`""`)
	shortEscapeSize = len(`\n`)
	slotsPerMember  = 2
	keySlot         = 0
	valueSlot       = 1
	delimSize       = 1
)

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
			size += separatorSize
		case f.obj && f.idx%slotsPerMember == keySlot && f.idx > 0:
			size += separatorSize
		case f.obj && f.idx%slotsPerMember == valueSlot:
			size += separatorSize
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
				size += delimSize
				stack = append(stack, frame{obj: t == '{'})
			} else {
				size += delimSize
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
	n := quoteSize
	for _, r := range s {
		switch {
		case r == '"' || r == '\\' || r == '\b' || r == '\f' || r == '\n' || r == '\r' || r == '\t':
			n += shortEscapeSize
		case r < ' ':
			n += escapeLen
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
		sign = len("-")
	}
	if digits == "" {
		return sign + len("0")
	}
	e10 := int(exp) - len(fp)
	if e10 >= 0 {
		return sign + len(digits) + e10
	}
	frac := -e10
	intDigits := max(len(digits)-frac, len("0"))
	return sign + intDigits + len(".") + frac
}
