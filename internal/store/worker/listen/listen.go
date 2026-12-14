package listenstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

const (
	defaultRetry          = time.Second
	defaultConnectTimeout = 10 * time.Second
	defaultIdle           = 30 * time.Second
	defaultPingTimeout    = 5 * time.Second
	defaultBuffer         = 64
)

// Options tunes the Listener. A zero field takes its default.
type Options struct {
	// Retry is the wait before connecting again after the connection failed. Zero means 1s.
	Retry time.Duration
	// ConnectTimeout bounds the connect and the LISTEN together. Zero means 10s.
	ConnectTimeout time.Duration
	// Idle is how long Run waits for a notification before it pings the server. Zero means
	// 30s.
	Idle time.Duration
	// PingTimeout bounds the ping. Zero means 5s.
	PingTimeout time.Duration
	// Buffer is the capacity of the notification channel. Zero means 64.
	Buffer int
}

// Listener receives the wake-up notifications. Build it with New.
type Listener struct {
	cfg            db.Config
	retry          time.Duration
	connectTimeout time.Duration
	idle           time.Duration
	pingTimeout    time.Duration
	ch             chan worker.Notification
}

// Validate reports a negative field, as New does.
func (o Options) Validate() error {
	if o.Retry < 0 || o.ConnectTimeout < 0 || o.Idle < 0 || o.PingTimeout < 0 || o.Buffer < 0 {
		return fmt.Errorf("wake-up listener: options must not be negative: %+v", o)
	}
	return nil
}

// New returns a Listener. cfg is the completed connection config.
func New(cfg db.Config, o Options) (*Listener, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	l := &Listener{cfg: cfg, retry: o.Retry, connectTimeout: o.ConnectTimeout, idle: o.Idle, pingTimeout: o.PingTimeout}
	if l.retry == 0 {
		l.retry = defaultRetry
	}
	if l.connectTimeout == 0 {
		l.connectTimeout = defaultConnectTimeout
	}
	if l.idle == 0 {
		l.idle = defaultIdle
	}
	if l.pingTimeout == 0 {
		l.pingTimeout = defaultPingTimeout
	}
	if o.Buffer == 0 {
		o.Buffer = defaultBuffer
	}
	l.ch = make(chan worker.Notification, o.Buffer)
	return l, nil
}

// Name names the routine.
func (l *Listener) Name() string { return "wake-up listener" }

// Notifications returns the channel of the notifications. It is never closed.
func (l *Listener) Notifications() <-chan worker.Notification { return l.ch }

// Run listens until ctx ends, then returns nil.
func (l *Listener) Run(ctx context.Context) error {
	for {
		err := l.listen(ctx)
		if ctx.Err() != nil {
			return nil
		}
		slog.WarnContext(ctx, "wake-up listener lost; connecting again", "error", err, "retry", l.retry)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(l.retry):
		}
	}
}

// listen runs one connection until it fails or ctx ends.
func (l *Listener) listen(ctx context.Context) error {
	conn, err := l.open(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	slog.InfoContext(ctx, "wake-up listener listening")
	l.send(worker.Notification{Connected: true})
	for {
		n, idle, err := l.wait(ctx, conn)
		switch {
		case err != nil:
			return err
		case idle:
			if err := l.ping(ctx, conn); err != nil {
				return err
			}
		default:
			l.send(worker.Notification{Type: entity.Type(n.Payload)})
		}
	}
}

// open connects and runs LISTEN within ConnectTimeout. It closes the connection when the
// LISTEN fails.
func (l *Listener) open(ctx context.Context) (_ *pgx.Conn, err error) {
	octx, cancel := context.WithTimeout(ctx, l.connectTimeout)
	defer cancel()
	conn, err := db.OpenListener(octx, l.cfg)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = conn.Close(context.WithoutCancel(ctx))
		}
	}()
	if _, err := conn.Exec(octx, "LISTEN "+wakeup.Channel); err != nil {
		return nil, fmt.Errorf("listen on %s: %w", wakeup.Channel, err)
	}
	return conn, nil
}

// wait waits for a notification for at most Idle. It reports idle when none arrived; a
// wait that ends by Idle keeps the connection.
func (l *Listener) wait(ctx context.Context, conn *pgx.Conn) (*pgconn.Notification, bool, error) {
	wctx, cancel := context.WithTimeout(ctx, l.idle)
	defer cancel()
	n, err := conn.WaitForNotification(wctx)
	switch {
	case err == nil:
		return n, false, nil
	case wctx.Err() != nil && ctx.Err() == nil:
		return nil, true, nil
	}
	return nil, false, fmt.Errorf("wait for a notification on %s: %w", wakeup.Channel, err)
}

// ping checks the connection within PingTimeout.
func (l *Listener) ping(ctx context.Context, conn *pgx.Conn) error {
	pctx, cancel := context.WithTimeout(ctx, l.pingTimeout)
	defer cancel()
	if err := conn.Ping(pctx); err != nil {
		return errors.Join(errors.New("ping the listening connection"), err)
	}
	return nil
}

// send sends n, or drops it when the channel is full.
func (l *Listener) send(n worker.Notification) {
	select {
	case l.ch <- n:
	default:
	}
}
