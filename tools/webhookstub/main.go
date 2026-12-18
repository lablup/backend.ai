// Command webhookstub is a stand-in of a customer authentication webhook for the local
// verification of the v2 login (scripts/auth-local.sh). The response is chosen by the user name.
//
//	go run ./tools/webhookstub [--addr 127.0.0.1:8190] [--secret <hmac secret>]
//
// The request is a JSON body {"apiVersion", "username", "password", "input"}. When --secret is
// set, the header X-Signature must be "sha256=" and the hex HMAC-SHA256 of the body.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	signatureHeader = "X-Signature"
	maxBodyBytes    = 1 << 20
	shutdownTimeout = 5 * time.Second
	readTimeout     = 10 * time.Second
	otpField        = "otp"
	otpValue        = "123456"
	serverPassword  = "stub-pass"
)

// Stub user names. Any other name is rejected.
const (
	userOK          = "ok-user"
	userDeny        = "deny-user"
	userUnavailable = "down-user"
	userInput       = "input-user"
)

type request struct {
	APIVersion string            `json:"apiVersion"`
	Username   string            `json:"username"`
	Password   string            `json:"password"`
	Input      map[string]string `json:"input,omitempty"`
}

type profile struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type inputField struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

type response struct {
	Status  string       `json:"status"`
	Subject string       `json:"subject,omitempty"`
	Profile *profile     `json:"profile,omitempty"`
	Fields  []inputField `json:"fields,omitempty"`
	Message string       `json:"message,omitempty"`
}

type stub struct {
	secret string
	log    *slog.Logger
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8190", "listen address")
	secret := flag.String("secret", os.Getenv("WEBHOOK_SECRET"), "HMAC secret; empty skips the signature check")
	flag.Parse()
	if err := serve(*addr, *secret); err != nil {
		fmt.Fprintln(os.Stderr, "webhookstub:", err)
		os.Exit(1)
	}
}

func serve(addr, secret string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	s := &stub{secret: secret, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /authenticate", s.authenticate)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: readTimeout}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Warn("shutdown", "err", err)
		}
	})
	log.Info("listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *stub) authenticate(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		s.write(w, http.StatusBadRequest, response{Status: "error", Message: "unreadable body"})
		return
	}
	if !s.signatureOK(body, r.Header.Get(signatureHeader)) {
		s.write(w, http.StatusUnauthorized, response{Status: "error", Message: "bad signature"})
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		s.write(w, http.StatusBadRequest, response{Status: "error", Message: "invalid JSON"})
		return
	}
	status, resp := decide(req)
	s.log.Info("authenticate", "username", req.Username, "http", status, "status", resp.Status)
	s.write(w, status, resp)
}

func (s *stub) signatureOK(body []byte, header string) bool {
	if s.secret == "" {
		return true
	}
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write(body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(header))
}

func decide(req request) (int, response) {
	switch req.Username {
	case userOK:
		if req.Password != serverPassword {
			return http.StatusForbidden, response{Status: "rejected", Message: "wrong password"}
		}
		return http.StatusOK, success(userOK)
	case userDeny:
		return http.StatusForbidden, response{Status: "rejected", Message: "denied by the customer server"}
	case userUnavailable:
		return http.StatusServiceUnavailable, response{Status: "error", Message: "customer server is down"}
	case userInput:
		if req.Input[otpField] == otpValue {
			return http.StatusOK, success(userInput)
		}
		return http.StatusOK, response{
			Status: "input_required",
			Fields: []inputField{{Name: otpField, Label: "One-time code"}},
		}
	default:
		return http.StatusForbidden, response{Status: "rejected", Message: "unknown user"}
	}
}

func success(name string) response {
	return response{
		Status:  "authenticated",
		Subject: "webhook-" + name + "-0001",
		Profile: &profile{Email: strings.ReplaceAll(name, "_", "-") + "@example.com", Name: name},
	}
}

func (s *stub) write(w http.ResponseWriter, status int, resp response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		s.log.Warn("write response", "err", err)
	}
}
