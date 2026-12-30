package servicedef

import (
	"fmt"
	"strings"
)

// split splits a command as shlex.split of Python does (POSIX mode, no comments).
func split(script string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	started, escaped := false, false
	for _, r := range script {
		switch {
		case escaped:
			// Inside double quotes a backslash escapes only a quote and a backslash.
			if quote == '"' && r != '"' && r != '\\' {
				word.WriteRune('\\')
			}
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, started = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, started = r, true
		case strings.ContainsRune(" \t\r\n", r):
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if quote != 0 || escaped {
		return nil, fmt.Errorf("%w: unterminated quote or escape in the command", ErrInvalidDefinition)
	}
	if started {
		words = append(words, word.String())
	}
	return words, nil
}
