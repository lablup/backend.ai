package servicedef

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrUndefinedVariable is a template that names a variable with no value.
var ErrUndefinedVariable = errors.New("no value for the template variable")

// Value is the value of a template variable: a text, a list or named texts.
type Value struct {
	Text   string
	List   []string
	Fields map[string]string
}

type variables map[string]Value

// format does what str.format_map of Python does for {name} and {name[key]}, with {{ and }} as
// literal braces. Conversions, format specifications and attributes are refused.
func (v variables) format(template string) (string, error) {
	var out strings.Builder
	for i := 0; i < len(template); i++ {
		c := template[i]
		if c != '{' && c != '}' {
			out.WriteByte(c)
			continue
		}
		if i+1 < len(template) && template[i+1] == c {
			out.WriteByte(c)
			i++
			continue
		}
		end := strings.IndexByte(template[i+1:], '}')
		if c == '}' || end < 0 {
			return "", fmt.Errorf("%w: unmatched brace in a template", ErrInvalidDefinition)
		}
		text, err := v.field(template[i+1 : i+1+end])
		if err != nil {
			return "", err
		}
		out.WriteString(text)
		i += end + 1
	}
	return out.String(), nil
}

func (v variables) field(field string) (string, error) {
	end := strings.IndexAny(field, ".[!:")
	if end < 0 {
		end = len(field)
	}
	name, rest := field[:end], field[end:]
	// Only an identifier goes into an error: other text between braces may be a literal value.
	notName := func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	if name == "" || strings.IndexFunc(name, notName) >= 0 {
		return "", fmt.Errorf("%w: malformed expression in a template", ErrInvalidDefinition)
	}
	value, ok := v[name]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUndefinedVariable, name)
	}
	for strings.HasPrefix(rest, "[") {
		key, after, closed := strings.Cut(rest[1:], "]")
		index, err := strconv.ParseUint(key, 10, 31)
		switch {
		case closed && value.List != nil && err == nil && index < uint64(len(value.List)):
			value = Value{Text: value.List[index]}
		case closed && value.Fields != nil:
			text, found := value.Fields[key]
			if !found {
				return "", fmt.Errorf("%w: a key of %s", ErrUndefinedVariable, name)
			}
			value = Value{Text: text}
		default:
			return "", fmt.Errorf("%w: a key of %s", ErrUndefinedVariable, name)
		}
		rest = after
	}
	if rest != "" || value.Fields != nil {
		return "", fmt.Errorf("%w: unsupported format of variable %s", ErrInvalidDefinition, name)
	}
	if value.List != nil {
		return "[" + strings.Join(value.List, ", ") + "]", nil
	}
	return value.Text, nil
}

// apply fills ${{ expr }} and {expr} of a command, an argument or an environment variable. A start
// right after $ or { stays, so a shell expansion such as ${HOME} is untouched.
func (v variables) apply(part string) (string, error) {
	var out strings.Builder
	copied := 0
	for i := 0; i < len(part); i++ {
		if i > 0 && (part[i-1] == '$' || part[i-1] == '{') {
			continue
		}
		expr, length := match(part[i:], "${{", "}}")
		if length == 0 {
			expr, length = match(part[i:], "{", "}")
		}
		if length == 0 {
			continue
		}
		text, err := v.format("{" + expr + "}")
		if err != nil {
			return "", err
		}
		out.WriteString(part[copied:i])
		out.WriteString(text)
		copied = i + length
		i = copied - 1
	}
	out.WriteString(part[copied:])
	return out.String(), nil
}

// match matches `start\s*(.*?)\s*end` at the head of s and returns the expression and the length
// of the match, 0 when there is none. The expression does not span lines.
func match(s, start, end string) (string, int) {
	body, ok := strings.CutPrefix(s, start)
	if !ok {
		return "", 0
	}
	body = strings.TrimLeftFunc(body, unicode.IsSpace)
	for i := 0; i < len(body); {
		if rest, found := strings.CutPrefix(strings.TrimLeftFunc(body[i:], unicode.IsSpace), end); found {
			return body[:i], len(s) - len(rest)
		}
		r, size := utf8.DecodeRuneInString(body[i:])
		if r == '\n' {
			break
		}
		i += size
	}
	return "", 0
}
