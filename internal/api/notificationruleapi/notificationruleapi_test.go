package notificationruleapi_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/api/notificationruleapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestTestData(t *testing.T) {
	got, err := notificationruleapi.TestData(json.RawMessage(`{"session_name":"train","status":"terminated"}`))
	if err != nil || len(got) != 2 || got["session_name"] != "train" || got["status"] != "terminated" {
		t.Errorf("TestData() = %v, %v, want the two strings", got, err)
	}
	if got, err := notificationruleapi.TestData(json.RawMessage(`{}`)); err != nil || len(got) != 0 {
		t.Errorf("TestData({}) = %v, %v, want an empty map", got, err)
	}
	for name, in := range map[string]string{
		"not an object": `["a"]`,
		"null":          `null`,
		"number":        `{"count":3}`,
		"nested":        `{"a":{}}`,
		"text":          `"x"`,
	} {
		if _, err := notificationruleapi.TestData(json.RawMessage(in)); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: TestData() error = %v, want invalid input", name, err)
		}
	}
}
