package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/harness"
	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/room"
)

// joinWindow is how long join waits, once an answer has messages, for those
// that arrive meanwhile, which it delivers with them.
const joinWindow = 2 * time.Second

// holdQuiet and holdMax are how long join holds an answer of the server's
// messages only: until no message arrived for holdQuiet, or holdMax after it
// first had messages, as api/cli.md's agora room join says.
const (
	holdQuiet = 10 * time.Second
	holdMax   = time.Minute
)

// probeWithin is how long the harness has to take the probe.
const probeWithin = 45 * time.Second

// joinPause returns how long join pauses after failures that failed in a
// row: a second, doubling up to a minute.
func joinPause(failures int) time.Duration {
	return min(time.Second<<min(failures-1, 6), time.Minute)
}

// stdinIsTerminal reports whether standard input is a terminal.
func (c *ctx) stdinIsTerminal() bool {
	if c.env.StdinIsTerminal != nil {
		return c.env.StdinIsTerminal()
	}
	f, ok := c.env.Stdin.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// roomJoin is agora room join: it joins, then delivers the member's unread
// messages until it is stopped.
func (c *ctx) roomJoin(roomID string) error {
	if c.o.set["name"] {
		if err := post.CheckName("x", c.o.name); err != nil {
			return usagef("invalid --name %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter, such as reviewer", c.o.name)
		}
	}
	if c.o.detached {
		return c.detachJoin(roomID)
	}
	// join writes as it goes, also with --json.
	stdout := c.env.Stdout
	d, err := c.delivery(stdout)
	if err != nil {
		return err
	}
	cl, err := c.serverClient(true)
	if err != nil {
		return err
	}
	ctx := c.env.Context
	if ctx == nil {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	log := &stopWriter{w: c.env.Stderr}
	defer log.stop()

	m, err := cl.Join(ctx, roomID, post.JoinRequest{Name: c.o.name})
	if err != nil {
		return err
	}
	if c.o.json {
		if err := writeJSONLine(stdout, m); err != nil {
			return err
		}
	}
	fmt.Fprintf(log, "agora: joined room %s as %s, carried by %s\n", roomID, m.Member, m.Carrier)
	if d.why != "" {
		fmt.Fprintf(log, "agora: delivering with %s: %s\n", d.mode, d.why)
	} else {
		fmt.Fprintf(log, "agora: delivering with %s\n", d.mode)
	}
	if cc, ok := d.Deliverer.(claudeCode); ok && cc.resume != nil {
		cc.resume.log = log
	}
	if !c.o.noProbe && d.mode != "print" {
		if err := probe(ctx, cl, roomID, m.Member, probeDeliverer(d.Deliverer), log); err != nil {
			return err
		}
	}
	j := &joiner{cl: cl, room: roomID, member: m.Member, all: c.o.all, deliver: d, text: room.Envelope, log: log, window: joinWindow, pause: joinPause}
	if d.mode != "print" {
		j.quiet, j.most = holdQuiet, holdMax
	}
	if c.o.json {
		if d.mode == "print" {
			// print writes the <unread> instead of the envelope.
			j.text = jsonLine
		} else {
			j.delivered = func(u post.RoomUnread) error { return writeJSONLine(stdout, u) }
		}
	}
	if d.mode == "print" && c.stdinIsTerminal() {
		sayer := *cl
		go sayLines(ctx, &sayer, roomID, c.env.Stdin, log)
	}
	err = j.run(ctx)
	// join says itself that the member was taken.
	cl.Displaced = ""
	if errors.Is(err, errClosed) {
		// The room's work is over: that is no failure of join's.
		fmt.Fprintf(log, "agora: %v\n", err)
		return nil
	}
	return err
}

// jsonLine returns v as JSON on one line, without its newline.
func jsonLine(v post.RoomUnread) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// writeJSONLine writes v as JSON on one line.
func writeJSONLine(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

// sayLines says in a room each line of in but empty ones, as agora room say
// would, until in ends or ctx is done.
func sayLines(ctx context.Context, cl *client.Client, roomID string, in io.Reader, log io.Writer) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		m, err := cl.Say(ctx, roomID, post.NewMessage{Body: line})
		if err != nil {
			fmt.Fprintf(log, "agora: saying a line in room %s: %v\n", roomID, err)
			continue
		}
		fmt.Fprintf(log, "agora: said #%d\n", m.ID)
	}
}

// joiner delivers a member's unread messages, as agora room join does once
// it joined.
type joiner struct {
	cl     *client.Client
	room   string
	member string
	all    bool
	// deliver delivers the text of each answer that has messages, which
	// text makes; delivered, if set, is told of each once it is delivered,
	// before it is marked.
	deliver   harness.Deliverer
	text      func(post.RoomUnread) string
	delivered func(post.RoomUnread) error
	// log is where it says what it does, and what fails. ok and failed, if
	// set, are told of each round that succeeded, one that found nothing
	// to deliver included, and of each failure that it tries again after.
	log    io.Writer
	ok     func()
	failed func(error)
	// window is how long it waits, once an answer has messages, for those
	// that arrive meanwhile; pause how long it pauses after failures in a
	// row.
	window time.Duration
	pause  func(failures int) time.Duration
	// quiet and most, unless zero, hold an answer of the server's messages
	// only until no message arrived for quiet, or most after it first had
	// messages.
	quiet, most time.Duration
}

// errNothing is a round that found nothing to deliver.
var errNothing = errors.New("nothing to deliver")

// errClosed is the room that join delivers in being closed, which stops it
// with exit status 0.
var errClosed = errors.New("the room was closed")

// run delivers until ctx is done, which returns nil, until the room is
// closed, which returns an error that is errClosed, or until the identity no
// longer carries the member, which returns why. Other failures are said, and
// tried again after a pause.
func (j *joiner) run(ctx context.Context) error {
	failures := 0
	for {
		err := j.round(ctx)
		switch {
		case ctx.Err() != nil:
			return nil
		case err == nil || errors.Is(err, errNothing):
			failures = 0
			if j.ok != nil {
				j.ok()
			}
			continue
		case post.KindOf(err) == post.Gone:
			return fmt.Errorf("stopped delivering to %s in room %s: %w: %v", j.member, j.room, errClosed, err)
		case lost(err):
			return fmt.Errorf("stopped delivering to %s in room %s: %w", j.member, j.room, err)
		case errors.Is(err, harness.ErrNamedPipe):
			// Trying again won't make the pipe a socket.
			return fmt.Errorf("stopped delivering to %s in room %s: %w; --deliver print writes the messages to standard output instead", j.member, j.room, err)
		}
		failures++
		if j.failed != nil {
			j.failed(err)
		}
		pause := j.pause(failures)
		fmt.Fprintf(j.log, "agora: %v; trying again in %s\n", err, pause)
		if !sleep(ctx, pause) {
			return nil
		}
	}
}

// lost reports whether err says that the identity no longer carries the
// member: it left, another identity took it, or another carries it.
func lost(err error) bool {
	switch post.KindOf(err) {
	case post.NotFound, post.Conflict, post.Forbidden:
		return true
	}
	return false
}

// round waits for the member's unread messages, then, window later, asks for
// them again, delivers them all at once, and marks them delivered.
func (j *joiner) round(ctx context.Context) error {
	req := post.RoomUnreadRequest{All: j.all, Wait: int64(post.MaxWait / time.Second)}
	first, err := j.cl.RoomUnread(ctx, j.room, req)
	if err != nil {
		return err
	}
	if len(first.Messages) == 0 {
		return errNothing
	}
	u, err := j.gather(ctx, first)
	if err != nil {
		return err
	}
	if err := j.deliver.Deliver(ctx, j.text(u)); err != nil {
		if ctx.Err() == nil {
			j.report(ctx, u.Upto, err)
		}
		return fmt.Errorf("delivering %s failed: %w", room.Span(u), err)
	}
	if j.delivered != nil {
		if err := j.delivered(u); err != nil {
			return err
		}
	}
	fmt.Fprintf(j.log, "agora: delivered %s\n", room.Span(u))
	if _, err := j.cl.Seen(ctx, j.room, u.Upto); err != nil {
		return fmt.Errorf("marking %s delivered: %w", room.Span(u), err)
	}
	return nil
}

// gather asks for the member's unread messages again, window after first,
// and returns what the answers hold together; while they are the server's
// messages only, it asks on, every window, until none arrived for j.quiet,
// or j.most after first, so that a burst of them goes in one envelope.
func (j *joiner) gather(ctx context.Context, first post.RoomUnread) (post.RoomUnread, error) {
	req := post.RoomUnreadRequest{All: j.all}
	u := first
	start := time.Now()
	last := start
	for {
		if !sleep(ctx, j.window) {
			return u, ctx.Err()
		}
		then, err := j.cl.RoomUnread(ctx, j.room, req)
		if err != nil {
			return u, err
		}
		n := len(u.Messages)
		u = room.Merge(u, then)
		if j.quiet == 0 || !room.ServerOnly(u) {
			return u, nil
		}
		now := time.Now()
		if len(u.Messages) > n {
			last = now
		}
		if now.Sub(last) >= j.quiet || now.Sub(start) >= j.most {
			return u, nil
		}
	}
}

// report reports to the server, best-effort, that delivering up to upto, 0
// for the probe, failed with err, writing a report that fails to the log.
func (j *joiner) report(ctx context.Context, upto int64, err error) {
	reportFailure(ctx, j.cl, j.room, upto, err, j.log)
}

// reportFailure reports to the server, best-effort, that a delivery in room
// up to upto, 0 for the probe, failed with err, as api/cli.md's Receipts
// says: a report that fails is written to log, and changes nothing else.
func reportFailure(ctx context.Context, cl *client.Client, roomID string, upto int64, err error, log io.Writer) {
	if _, rerr := cl.Failed(ctx, roomID, upto, err.Error()); rerr != nil {
		fmt.Fprintf(log, "agora: reporting the failed delivery to the server: %v\n", rerr)
	}
}

// probeDeliverer returns d as the probe delivers: without bringing a session
// or a thread back.
func probeDeliverer(d harness.Deliverer) harness.Deliverer {
	switch dd := d.(type) {
	case claudeCode:
		dd.resume = nil
		return dd
	case harness.CodexQueue:
		dd.Resume = false
		return dd
	}
	return d
}

// probe delivers the probe of member, displayed, of a room, which says that
// it joined, as api/cli.md's agora room join says, within probeWithin, and
// reports its result: it returns why the harness refused it, which join
// fails with. A Claude Code session that isn't running isn't probed.
func probe(ctx context.Context, cl *client.Client, roomID, member string, d harness.Deliverer, log io.Writer) error {
	pctx, cancel := context.WithTimeout(ctx, probeWithin)
	err := d.Deliver(pctx, room.Probe(roomID, member))
	timedOut := pctx.Err() != nil && ctx.Err() == nil
	cancel()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case timedOut:
		err = fmt.Errorf("the harness didn't take it within %s: %w", probeWithin, err)
	case errors.Is(err, harness.ErrNotRunning):
		fmt.Fprintf(log, "agora: no probe: %v; what is said to %s waits until the session runs\n", err, member)
		return nil
	case err == nil:
		if _, err := cl.Seen(ctx, roomID, 0); err != nil {
			fmt.Fprintf(log, "agora: reporting the probe to the server: %v\n", err)
		}
		fmt.Fprintf(log, "agora: delivered the probe to %s\n", member)
		return nil
	}
	reportFailure(ctx, cl, roomID, 0, err, log)
	if errors.Is(err, harness.ErrNamedPipe) {
		// As the loop would stop at its first delivery.
		return fmt.Errorf("stopped delivering to %s in room %s: %w; --deliver print writes the messages to standard output instead", member, roomID, err)
	}
	return &probeError{room: roomID, member: member, err: err}
}

// probeError is a probe that the harness refused.
type probeError struct {
	room, member string
	err          error
}

func (e *probeError) Error() string {
	return fmt.Sprintf("the harness refused the probe, the envelope that says that %s joined room %s: %v; %s stays in the room, undeliverable, as agora room who %s shows: "+
		"join again once what refused it is fixed, or agora room leave %s lets it go", e.member, e.room, e.err, e.member, e.room, e.room)
}

func (e *probeError) Unwrap() error { return e.err }

// sleep waits for d, and reports whether ctx stayed undone meanwhile.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// stopWriter writes to w, one write at a time, until stop, after which it
// drops what it is given, so that what runs on after a command returns
// doesn't write to its output.
type stopWriter struct {
	mu      sync.Mutex
	w       io.Writer
	stopped bool
}

func (s *stopWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return len(p), nil
	}
	return s.w.Write(p)
}

func (s *stopWriter) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
}
