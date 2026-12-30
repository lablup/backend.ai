package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// managerKeySize is the size in bytes of a key of the secret encryption.
const managerKeySize = 32

// manager is the built `manager` command and the config of a run.
type manager struct {
	binary string
	// secretFile is the secret-encryption section of the config, with a key of this run.
	secretFile string
}

// buildManager builds cmd/manager into dir and writes its config there.
func buildManager(ctx context.Context, dir string) (manager, error) {
	m := manager{binary: filepath.Join(dir, "manager"), secretFile: filepath.Join(dir, "secret-encryption.json")}
	if _, err := output(command(ctx, "go", "build", "-o", m.binary, "github.com/lablup/backend.ai/cmd/manager")); err != nil {
		return manager{}, fmt.Errorf("build the manager: %w", err)
	}
	key := make([]byte, managerKeySize)
	// Read of crypto/rand never fails.
	_, _ = rand.Read(key)
	config, err := json.Marshal(map[string]any{
		"write-provider-type": "config",
		"config-provider":     map[string]any{"active-key-id": "v1db", "keys": map[string]string{"v1db": base64.StdEncoding.EncodeToString(key)}},
	})
	if err != nil {
		return manager{}, err
	}
	if err := os.WriteFile(m.secretFile, config, 0o600); err != nil {
		return manager{}, fmt.Errorf("write the manager config: %w", err)
	}
	return m, nil
}

// env is the environment of a manager on the database of url: the one of this process without the
// settings of another manager.
func (m manager) env(url string) []string {
	env := slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "BACKEND_AI_") })
	return append(env, "BACKEND_AI_POSTGRES_URL="+url, "BACKEND_AI_MANAGER_LISTEN_ADDR=127.0.0.1:0",
		"BACKEND_AI_SECRET_ENCRYPTION_FILE="+m.secretFile)
}

// migrate runs `manager migrate up` on the database of url.
func (m manager) migrate(ctx context.Context, url string) error {
	cmd := command(ctx, m.binary, "migrate", "up")
	cmd.Env = m.env(url)
	var stderr strings.Builder
	cmd.Stdout, cmd.Stderr = io.Discard, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("manager migrate up: %w: %s", err, commandError(stderr.String()))
	}
	return nil
}

// commandError is the message `manager migrate up` ended with in its error output, with every
// line of it: the error of a connection has a line for each attempt.
func commandError(output string) string {
	output = strings.TrimSpace(output)
	if i := strings.LastIndex("\n"+output, "\nmigrate: "); i >= 0 {
		return output[i:]
	}
	return output
}

// server is a running manager.
type server struct {
	cmd *exec.Cmd
	// log is the read end of the error output of the process.
	log *os.File
	url string
}

// serve starts the manager on the database of url and returns once it takes requests.
func (m manager) serve(ctx context.Context, url string) (server, error) {
	cmd := command(ctx, m.binary)
	cmd.Env = m.env(url)
	log, err := startWithLog(cmd)
	if err != nil {
		return server{}, err
	}
	s := server{cmd: cmd, log: log}
	s.url, err = s.waitForStart()
	if err != nil {
		return server{}, errors.Join(err, s.Stop())
	}
	return s, nil
}

// startWithLog starts cmd and returns the pipe its error output is read from, which ends when the
// process does.
func startWithLog(cmd *exec.Cmd) (_ *os.File, err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	// The process holds its own write end once it started.
	defer func() {
		_ = w.Close()
		if err != nil {
			_ = r.Close()
		}
	}()
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start the manager: %w", err)
	}
	return r, nil
}

// waitForStart reads the log until the line that says the server listens, and returns its URL.
func (s server) waitForStart() (string, error) {
	if err := s.log.SetReadDeadline(time.Now().Add(readyTimeout)); err != nil {
		return "", err
	}
	lines := bufio.NewScanner(s.log)
	var last string
	for lines.Scan() {
		last = lines.Text()
		if _, address, ok := strings.Cut(last, `msg="manager started" addr=`); ok {
			return "http://" + address, nil
		}
	}
	if err := lines.Err(); err != nil {
		return "", fmt.Errorf("the manager did not start: %w: %s", err, last)
	}
	return "", fmt.Errorf("the manager ended before it listened: %s", last)
}

// Stop sends the manager SIGTERM and waits for it to end. A manager that does not end in time is
// killed.
func (s server) Stop() error {
	defer func() { _ = s.log.Close() }()
	// The process may have ended.
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	err := s.log.SetReadDeadline(time.Now().Add(stopWait))
	if err == nil {
		_, err = io.Copy(io.Discard, s.log)
	}
	if err != nil {
		_ = s.cmd.Process.Kill()
	}
	// Wait returns the error of an interrupt for a process that ended well after it.
	if err := s.cmd.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("stop the manager: %w", err)
	}
	return nil
}

// loginCase is the login of one user of the data and what the Manager answers.
type loginCase struct {
	user   string
	status int
	step   string
}

// loginCases are the logins with the password of v1: each hash of v1 authenticates, a second
// factor stays asked for, the state of a user refuses it with 403, and a user with no password
// with 401.
func loginCases() []loginCase {
	return []loginCase{
		{"bcrypt", http.StatusOK, "authenticated"},
		{"sha256", http.StatusOK, "authenticated"},
		{"sha3", http.StatusOK, "authenticated"},
		{"pbkdf2", http.StatusOK, "authenticated"},
		{"pbkdf2-sha3", http.StatusOK, "authenticated"},
		{"totp", http.StatusOK, "second_factor_required"},
		{"inactive", http.StatusForbidden, ""},
		{"deleted", http.StatusForbidden, ""},
		{"before-verification", http.StatusForbidden, ""},
		{"purging", http.StatusForbidden, ""},
		{"plain", http.StatusUnauthorized, ""},
	}
}

// login sends the password login of email to the server of url and returns the status code and the
// step of the answer.
func login(ctx context.Context, url, email string) (loginCase, error) {
	body, err := json.Marshal(map[string]string{"slug": "password", "username": email, "password": testPassword})
	if err != nil {
		return loginCase{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/api/v2/auth/login", strings.NewReader(string(body)))
	if err != nil {
		return loginCase{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return loginCase{}, fmt.Errorf("login: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	got := loginCase{status: resp.StatusCode}
	if resp.StatusCode == http.StatusOK {
		var out struct {
			Status string `json:"status"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			return loginCase{}, fmt.Errorf("read the login answer: %w", err)
		}
		got.step = out.Status
	}
	return got, nil
}
