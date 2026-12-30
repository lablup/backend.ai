package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

// requestTimeout is longer than the longest request: a start that stops an earlier run, waits
// for the port and ends a failed one.
const requestTimeout = 2 * time.Minute

// appCommand is one `app` command.
type appCommand struct {
	socket string
	in     io.Reader
	out    io.Writer
}

// appRequest is the request the arguments of a command ask for.
type appRequest struct {
	route string // one of the routes of the contract
	name  string
}

func parseApp(args []string) (appRequest, error) {
	switch {
	case len(args) == 1 && args[0] == "list":
		return appRequest{route: kernelentrypoint.RouteListApps}, nil
	case len(args) == 2 && args[1] != "" && args[0] == "start":
		return appRequest{route: kernelentrypoint.RouteStartApp, name: args[1]}, nil
	case len(args) == 2 && args[1] != "" && args[0] == "stop":
		return appRequest{route: kernelentrypoint.RouteStopApp, name: args[1]}, nil
	}
	return appRequest{}, errors.New("usage: kernel-entrypoint app list | start <name> | stop <name>")
}

// run prints the Result of the command and returns the exit code.
func (c appCommand) run(ctx context.Context, args []string) int {
	req, err := parseApp(args)
	if err != nil {
		return c.print(resultOf(err), kernelentrypoint.ExitUsage)
	}
	// It starts as root in a Pod, and connects as the user: the socket is of the user.
	if err := becomeUser(); err != nil {
		return c.print(resultOf(err), kernelentrypoint.ExitFailure)
	}
	result, err := c.send(ctx, req)
	if err != nil {
		result = resultOf(err)
	}
	code := kernelentrypoint.ExitOK
	if !result.Success {
		code = kernelentrypoint.ExitFailure
	}
	return c.print(result, code)
}

func (c appCommand) print(result kernelentrypoint.Result, code int) int {
	if err := json.NewEncoder(c.out).Encode(result); err != nil {
		return kernelentrypoint.ExitFailure
	}
	return code
}

// becomeUser drops root to the user of the variables of the container.
func becomeUser() error {
	if os.Getuid() != 0 {
		return nil
	}
	cfg, err := kernelentrypoint.Parse(os.LookupEnv)
	if err != nil {
		return fmt.Errorf("invalid environment: %w", err)
	}
	return dropPrivileges(cfg)
}

// body reads the input of a start, nothing for none. No error quotes it.
func (c appCommand) body(route string) ([]byte, error) {
	if route != kernelentrypoint.RouteStartApp {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(c.in, kernelentrypoint.MaxAppRequestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read the standard input: %w", err)
	}
	if len(data) > kernelentrypoint.MaxAppRequestBytes {
		return nil, errors.New("the request is too large")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return []byte("{}"), nil
	}
	return data, nil
}

func (c appCommand) send(ctx context.Context, req appRequest) (kernelentrypoint.Result, error) {
	var result kernelentrypoint.Result
	if err := checkSocket(c.socket); err != nil {
		return result, err
	}
	body, err := c.body(req.route)
	if err != nil {
		return result, err
	}
	method, path, _ := strings.Cut(req.route, " ")
	target := "http://entrypoint" + strings.Replace(path, "{name}", url.PathEscape(req.name), 1)
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return result, fmt.Errorf("make the request: %w", err)
	}
	client := http.Client{Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", c.socket)
		},
	}}
	response, err := client.Do(r)
	if err != nil {
		return result, fmt.Errorf("ask the kernel entrypoint: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return result, fmt.Errorf("read the answer of the kernel entrypoint: %w", err)
	}
	return result, nil
}

// checkSocket refuses what is not a socket of this user, such as a link put in its place.
func checkSocket(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("find the socket of the kernel entrypoint: %w", err)
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if info.Mode()&os.ModeSocket == 0 || !ok || int(owner.Uid) != os.Getuid() {
		return errors.New("the socket of the kernel entrypoint is not a socket of the user")
	}
	return nil
}
