package notificationruleapi_test

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/lablup/backend.ai/internal/api/notificationruleapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestTestData(t *testing.T) {
	got, err := notificationruleapi.TestData(json.RawMessage(`{"name":"train","ok":true,"count":3,"none":null,"obj":{"a": [1, 2]},"list":["x"]}`))
	want := map[string]string{"name": "train", "ok": "true", "count": "3", "none": "", "obj": `{"a":[1,2]}`, "list": `["x"]`}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("TestData() = %v, %v, want %v", got, err, want)
	}
	if got, err := notificationruleapi.TestData(json.RawMessage(`{}`)); err != nil || len(got) != 0 {
		t.Errorf("TestData({}) = %v, %v, want an empty map", got, err)
	}
	for name, in := range map[string]string{"array": `["a"]`, "null": `null`, "text": `"x"`, "number": `3`} {
		if _, err := notificationruleapi.TestData(json.RawMessage(in)); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: TestData() error = %v, want invalid input", name, err)
		}
	}
}
