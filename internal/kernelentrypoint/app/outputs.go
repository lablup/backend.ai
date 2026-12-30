package app

import (
	"context"
	"os"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/routine"
)

// maxActionOutput is how much of each output of a command of an action is kept.
const maxActionOutput = 1 << 20

// outputs reads the outputs of the commands of the prepare actions, each until every process
// that holds it closed it, so that none of them is blocked or killed for writing.
type outputs struct {
	captures chan capture
}

func (outputs) Name() string { return "action outputs" }

// Run starts the reading of each output: one routine starts and waits for them.
func (o outputs) Run(ctx context.Context) error {
	g, _ := routine.NewGroup(ctx)
	for {
		select {
		case c := <-o.captures:
			g.Go(c)
		case <-ctx.Done():
			return g.Wait()
		}
	}
}

// capture reads one output.
type capture struct {
	read *os.File
	kept chan string // gets the first maxActionOutput bytes once
}

// captured is a capture and the end of its pipe the command writes.
type captured struct {
	capture
	write *os.File
}

// take returns what the command wrote, after it ended. A process it left behind keeps the pipe
// open, so the reading is woken to take what is there.
func (c captured) take() string {
	// The pipe that reached its end is closed, and then there is nothing to wake.
	_ = c.read.SetReadDeadline(time.Unix(1, 0))
	return <-c.kept
}

func (capture) Name() string { return "action output" }

// Run keeps the start of the output, then drops the rest.
func (c capture) Run(ctx context.Context) error {
	defer func() { _ = c.read.Close() }()
	// A deadline in the past ends the Read that is waiting.
	stop := context.AfterFunc(ctx, func() { _ = c.read.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()
	var kept []byte
	sent := false
	send := func() {
		if !sent {
			sent = true
			c.kept <- string(kept)
			kept = nil
		}
	}
	defer send()
	buf := make([]byte, 32*1024)
	for {
		n, err := c.read.Read(buf)
		if !sent {
			kept = append(kept, buf[:min(n, maxActionOutput-len(kept))]...)
		}
		if err == nil {
			continue
		}
		// The end of the output, or of the group.
		if !os.IsTimeout(err) || ctx.Err() != nil || sent {
			return nil
		}
		// The command ended, so all it wrote is in the pipe.
		if err := c.read.SetReadDeadline(time.Time{}); err != nil || ctx.Err() != nil {
			return nil
		}
		kept = readReady(c.read, kept)
		send()
	}
}

// readReady adds what the pipe holds now, without waiting for more. A process that goes on
// writing is read until kept is full.
func readReady(pipe *os.File, kept []byte) []byte {
	conn, err := pipe.SyscallConn()
	if err != nil {
		return kept
	}
	buf := make([]byte, 32*1024)
	// The error is that of a closed file, which holds nothing.
	_ = conn.Read(func(fd uintptr) bool {
		for len(kept) < maxActionOutput {
			n, err := syscall.Read(int(fd), buf)
			if err == syscall.EINTR {
				continue
			}
			// Nothing now (EAGAIN), or the end.
			if n <= 0 {
				break
			}
			kept = append(kept, buf[:min(n, maxActionOutput-len(kept))]...)
		}
		return true
	})
	return kept
}
