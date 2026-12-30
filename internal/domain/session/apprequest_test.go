package session_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestStartAppInputValidateRefusesWrongNamesWithoutTheValues(t *testing.T) {
	const secret = "s3cr3t-value"
	env := func(pairs ...string) []session.EnvironInput {
		var out []session.EnvironInput
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, session.EnvironInput{Key: pairs[i], Value: pairs[i+1]})
		}
		return out
	}
	for name, in := range map[string]session.StartAppInput{
		"a name with =":       {Environ: env("A="+secret, secret)},
		"a leading digit":     {Environ: env("1A", secret)},
		"an empty name":       {Environ: env("", secret)},
		"a repeated name":     {Environ: env("A", secret, "A", secret)},
		"a reserved name":     {Environ: env("RESERVED", secret)},
		"a NUL value":         {Environ: env("A", secret+"\x00")},
		"a repeated argument": {Arguments: []session.AppArgument{{Name: "--a", Values: []string{secret}}, {Name: "--a"}}},
		"a value in the name": {Arguments: []session.AppArgument{{Name: "--token=" + secret}}},
		"an unnamed argument": {Arguments: []session.AppArgument{{Values: []string{secret}}}},
		"too large":           {Arguments: []session.AppArgument{{Name: "--a", Values: []string{strings.Repeat("x", session.MaxAppRequestSize)}}}},
	} {
		err := in.Validate([]string{"RESERVED"})
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: error = %v, want invalid input", name, err)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error holds the value: %v", name, err)
		}
	}
	in := session.StartAppInput{Arguments: []session.AppArgument{{Name: "--a"}}, Environ: env("_a1", secret)}
	if err := in.Validate([]string{"RESERVED"}); err != nil {
		t.Errorf("a valid input: %v", err)
	}
}
