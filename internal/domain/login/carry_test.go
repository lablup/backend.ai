package login_test

import (
	"maps"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/login"
)

func TestCarryRoundTripsAndKeepsOnlyTheAskedInputs(t *testing.T) {
	c := login.Carry{
		Username: "lara", Method: []byte("kept"), Prompt: "enter the code", Steps: 2,
		Fields: []login.InputField{{Name: "otp", Label: "Code", Secret: true}},
	}
	raw, err := c.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := login.DecodeCarry(raw)
	if err != nil || got.Username != "lara" || string(got.Method) != "kept" || got.Steps != 2 || len(got.Fields) != 1 || !got.Fields[0].Secret {
		t.Fatalf("decoded = %+v, %v", got, err)
	}
	kept := got.Accepted(map[string]string{"otp": "1", "role": "admin"})
	if !maps.Equal(kept, map[string]string{"otp": "1"}) {
		t.Errorf("accepted = %v, want only otp", kept)
	}
	if got := c.Accepted(nil); len(got) != 0 {
		t.Errorf("accepted of no inputs = %v", got)
	}
	if _, err := login.DecodeCarry([]byte(`{"v":9}`)); err == nil {
		t.Error("a carry of another version decoded")
	}
}

func TestOptionsNeedPositiveInputSteps(t *testing.T) {
	o := login.DefaultOptions()
	if o.MaxInputSteps != login.DefaultMaxInputSteps || o.Validate() != nil {
		t.Fatalf("defaults = %+v", o)
	}
	o.MaxInputSteps = 0
	if o.Validate() == nil {
		t.Error("zero MaxInputSteps was accepted")
	}
}
