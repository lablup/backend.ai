package storageproxy

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A usage signed under the context of another file is refused, with the same key and body.
func TestVerifyUsageRefusesTheSignatureOfAnotherContext(t *testing.T) {
	key, err := NewKey(1, bytes.Repeat([]byte{'k'}, 32))
	if err != nil {
		t.Fatal(err)
	}
	v, err := NewVerifier([]Key{key}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	u := Usage{Volume: "vol1", StorageProxyID: uuid.Must(uuid.NewV7()), KeyVersion: 1, UpdatedAt: time.Unix(1_800_000_000, 0).UTC(), Scopes: map[string]int64{}}
	body, err := u.canonical()
	if err != nil {
		t.Fatal(err)
	}
	for name, context := range map[string]string{"state": stateMacContext, "request": macContext, "usage": usageMacContext} {
		data, err := SignedUsage{Usage: u, HMAC: key.sum(context, body)}.Encode()
		if err != nil {
			t.Fatal(err)
		}
		_, err = v.VerifyUsage(data, ExpectedUsage{StorageProxyID: u.StorageProxyID, Volume: u.Volume})
		if own := context == usageMacContext; own != (err == nil) || (!own && !errors.Is(err, ErrBadSignature)) {
			t.Errorf("%s context: VerifyUsage() = %v", name, err)
		}
	}
}
