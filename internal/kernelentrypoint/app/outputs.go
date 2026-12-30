package app

import (
	"context"
	"os"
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
// open, so the reading is woken, and goes on for a while.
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
	woken, sent := false, false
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
		if !os.IsTimeout(err) || ctx.Err() != nil {
			return nil
		}
		// The command ended. What it wrote is there to read for a while; after that the
		// processes it left are writing.
		var deadline time.Time
		if woken {
			send()
		} else {
			woken, deadline = true, time.Now().Add(dumpPoll)
		}
		if err := c.read.SetReadDeadline(deadline); err != nil || ctx.Err() != nil {
			return nil
		}
	}
}
