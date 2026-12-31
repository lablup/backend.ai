// Command ttydidle opens the websocket of a ttyd terminal, sends no input for a while and then checks
// that an input still gets its response. scripts/k8s-local-stack.sh smoke-terminal runs it.
//
//	go run ./tools/ttydidle --url wss://<address>/ws [--connect 127.0.0.1:18443] [--ca <file>] [--idle 5m]
//
// The input is sent with the first ping of ttyd after the idle time, so the connection stays idle
// until then but for the pings and their pongs.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultIdle = 5 * time.Minute
	// pingWait is the time past the idle time within which a ping of ttyd comes.
	pingWait    = time.Minute
	answerWait  = 30 * time.Second
	controlWait = 10 * time.Second
	// The messages of ttyd: the type, then the data.
	inputType  = '0'
	outputType = '0'
	// hello is the first message of a client: no token, and the size of the terminal.
	hello = `{"AuthToken":"","columns":80,"rows":24}`
	// input prints a text that the input itself does not hold, so the echo of the input is no answer.
	input  = "echo $((6*7*1000))\r"
	answer = "42000"
)

type options struct {
	url     string
	connect string // the address dialed instead of the host of the url, empty for the host
	ca      string // the file of the certificate authority, empty for the system ones
	idle    time.Duration
}

func main() {
	var opts options
	flag.StringVar(&opts.url, "url", "", "websocket URL of the terminal")
	flag.StringVar(&opts.connect, "connect", "", "address to dial instead of the host of the URL")
	flag.StringVar(&opts.ca, "ca", "", "file of the certificate authority of the URL")
	flag.DurationVar(&opts.idle, "idle", defaultIdle, "time with no input")
	flag.Parse()
	if err := run(context.Background(), opts); err != nil {
		slog.Error("the terminal did not stay", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, opts options) error {
	conn, err := dial(ctx, opts)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if err := conn.WriteMessage(websocket.TextMessage, []byte(hello)); err != nil {
		return fmt.Errorf("send the first message: %w", err)
	}
	slog.Info("the terminal is open", "idle", opts.idle)
	return (&terminal{conn: conn, idle: opts.idle, opened: time.Now()}).wait()
}

func dial(ctx context.Context, opts options) (*websocket.Conn, error) {
	dialer := websocket.Dialer{Subprotocols: []string{"tty"}, HandshakeTimeout: controlWait}
	if opts.connect != "" {
		dialer.NetDialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, opts.connect)
		}
	}
	if opts.ca != "" {
		pem, err := os.ReadFile(opts.ca)
		if err != nil {
			return nil, fmt.Errorf("read the certificate authority: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("the file of the certificate authority has no certificate")
		}
		dialer.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	conn, response, err := dialer.DialContext(ctx, opts.url, nil)
	if response != nil {
		defer func() { _ = response.Body.Close() }()
	}
	if err != nil {
		if response != nil {
			return nil, fmt.Errorf("open the websocket, status %d: %w", response.StatusCode, err)
		}
		return nil, fmt.Errorf("open the websocket: %w", err)
	}
	return conn, nil
}

type terminal struct {
	conn   *websocket.Conn
	idle   time.Duration
	opened time.Time
	sent   bool
}

// wait reads until the output holds the answer to the input.
func (t *terminal) wait() error {
	if err := t.conn.SetReadDeadline(t.opened.Add(t.idle + pingWait)); err != nil {
		return fmt.Errorf("set the read deadline: %w", err)
	}
	t.conn.SetPingHandler(t.ping)
	var output bytes.Buffer
	for !bytes.Contains(output.Bytes(), []byte(answer)) {
		_, message, err := t.conn.ReadMessage()
		if err != nil {
			stage := "with no input"
			if t.sent {
				stage = "after the input"
			}
			return fmt.Errorf("the connection gave no answer %s, %s after it opened: %w", stage, time.Since(t.opened).Round(time.Second), err)
		}
		if t.sent && len(message) > 0 && message[0] == outputType {
			output.Write(message[1:])
		}
	}
	slog.Info("the input got its answer", "open", time.Since(t.opened).Round(time.Second))
	return nil
}

// ping answers a ping of ttyd and, once the idle time passed, sends the input.
func (t *terminal) ping(data string) error {
	if err := t.conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(controlWait)); err != nil {
		return err
	}
	if t.sent || time.Since(t.opened) < t.idle {
		return nil
	}
	t.sent = true
	if err := t.conn.SetReadDeadline(time.Now().Add(answerWait)); err != nil {
		return err
	}
	slog.Info("sending the input", "open", time.Since(t.opened).Round(time.Second))
	return t.conn.WriteMessage(websocket.BinaryMessage, append([]byte{inputType}, input...))
}
