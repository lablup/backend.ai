package gatewayauth_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
)

func TestTokenIsNeverPrinted(t *testing.T) {
	const value = "value-that-must-not-show"
	auth := gatewayauth.Auth{Gateway: "gw", Token: value}
	var log strings.Builder
	slog.New(slog.NewJSONHandler(&log, nil)).Info("auth", "token", auth.Token, "auth", auth)
	encoded, err := json.Marshal(auth)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{
		"format": fmt.Sprintf("%v %+v %#v %s", auth, auth, auth, auth.Token),
		"log":    log.String(),
		"json":   string(encoded),
	} {
		if strings.Contains(out, value) {
			t.Errorf("%s shows the token", name)
		}
	}
}
