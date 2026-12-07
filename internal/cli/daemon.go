package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/config"
	"github.com/zlcwwhq/agora/internal/daemon"
	"github.com/zlcwwhq/agora/internal/harness"
	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/room"
)

var daemonCommand = command{
	name: "daemon", args: "[status]",
	summary: "run, outside any sandbox, the joins that agora room join --detach hands it, or list them",
	run:     runDaemon, positional: -2,
}

func runDaemon(c *ctx, args []string) error {
	switch {
	case len(args) == 0:
		return c.serveDaemon()
	case len(args) == 1 && args[0] == "status":
		return c.daemonStatus()
	}
	return usagef("usage: agora daemon [status]")
}

// version returns agora's version, as agora --version prints it, without
// "agora ".
func (c *ctx) version() string { return cmp.Or(c.env.Version, "(devel)") }

// daemonDir returns the daemon directory: AGORA_DAEMON_DIR if it is an
// absolute path, else agora's state directory.
func (c *ctx) daemonDir() (string, error) {
	if dir := c.env.Getenv("AGORA_DAEMON_DIR"); filepath.IsAbs(dir) {
		return dir, nil
	}
	state, err := config.StateDir(c.env.Getenv, c.env.GOOS, c.home())
	if err != nil {
		return "", fmt.Errorf("%w; set AGORA_DAEMON_DIR to an absolute directory for the daemon", err)
	}
	return state, nil
}

// daemonSocket returns the socket of the daemon directory.
func (c *ctx) daemonSocket() (string, error) {
	dir, err := c.daemonDir()
	if err != nil {
		return "", err
	}
	return daemon.SocketIn(dir), nil
}

// daemonError says what to do about a daemon that can't be reached, or that
// refused a request or answered with what this agora can't read.
func (c *ctx) daemonError(err error) error {
	var u *daemon.UnreachableError
	var r *daemon.RefusedError
	switch {
	case errors.As(err, &u):
		return fmt.Errorf("%w; start agora daemon, outside any sandbox, and let a sandbox that this command runs in connect to %s", err, u.Socket)
	case errors.As(err, &r):
		return fmt.Errorf("%w; start the daemon again with the agora that ran this command, %s", err, c.version())
	}
	return err
}

// serveDaemon is agora daemon: it runs the daemon until it is interrupted.
// It needs no identity, board, or server.
func (c *ctx) serveDaemon() error {
	dir, err := c.daemonDir()
	if err != nil {
		return err
	}
	d, err := daemon.Open(daemon.Options{Dir: dir, Version: c.version(), Run: c.runHanded, Probe: c.probeHanded, Log: c.env.Stderr, Now: c.env.Now})
	if err != nil {
		return err
	}
	if c.o.json {
		// One line, which callers wait for, so it goes out now.
		line, err := json.Marshal(struct {
			Socket string `json:"socket"`
			File   string `json:"file"`
			Joins  int    `json:"joins"`
		}{d.Socket(), d.File(), d.Joins()})
		if err == nil {
			_, err = fmt.Fprintf(c.env.Stdout, "%s\n", line)
		}
		if err != nil {
			_ = d.Close()
			return err
		}
	} else {
		fmt.Fprintf(c.env.Stdout, "agora daemon listening on %s\nfile %s, %s to run again\n", d.Socket(), d.File(), plural(d.Joins(), "join", "joins"))
	}
	ctx := c.env.Context
	if ctx == nil {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	return d.Serve(ctx)
}

// daemonStatus is agora daemon status: the joins that the daemon runs.
func (c *ctx) daemonStatus() error {
	sock, err := c.daemonSocket()
	if err != nil {
		return err
	}
	joins, err := daemon.Status(c.ctx(), sock)
	if err != nil {
		return c.daemonError(err)
	}
	if c.o.json {
		return c.printJSON(joins)
	}
	if len(joins) == 0 {
		c.printf("the daemon at %s runs no joins: agora room join ROOM --detach hands it one\n", sock)
	}
	for _, j := range joins {
		to := j.Session
		if to == "" {
			to = "the session that ran join"
		}
		flags := ""
		if j.All {
			flags += " --all"
		}
		if j.Resume {
			flags += " --resume"
		}
		c.printf("%s in room %s on %s\n  carried by %s · delivering with %s to %s%s · since %s\n", j.Member, j.Room, j.Server, j.Carrier, j.Deliver, to, flags, when(j.Since))
		if j.Delivered != "" {
			c.printf("  last delivered %s, up to #%d\n", when(j.Delivered), j.Upto)
		}
		if j.Error != "" {
			c.printf("  failed %s: %s\n", when(j.Failed), j.Error)
		}
	}
	return nil
}

// detachJoin is agora room join --detach: it asks the daemon whether it
// runs, joins, and hands the daemon the join.
func (c *ctx) detachJoin(roomID string) error {
	if c.o.deliver == "print" {
		return usagef("--deliver print isn't for --detach: the daemon delivers, and nobody reads its standard output")
	}
	d, err := c.delivery(io.Discard)
	if err != nil {
		return err
	}
	if d.mode == "print" {
		return fmt.Errorf("--detach delivers with claude-code, codex, or antigravity, as nobody reads the daemon's standard output, and auto chose none of them: %s", d.why)
	}
	deliver, err := handedDelivery(d)
	if err != nil {
		return err
	}
	cl, err := c.serverClient(true)
	if err != nil {
		return err
	}
	sock, err := c.daemonSocket()
	if err != nil {
		return err
	}
	ctx := c.ctx()
	if _, err := daemon.Hello(ctx, sock); err != nil {
		return c.daemonError(err)
	}

	m, err := cl.Join(ctx, roomID, post.JoinRequest{Name: c.o.name})
	if err != nil {
		return err
	}
	fmt.Fprintf(c.env.Stderr, "agora: joined room %s as %s, carried by %s\n", roomID, m.Member, m.Carrier)
	// The member in full: a session that the display shortens may begin as
	// another member's does.
	member := post.MemberKey{Harness: m.Harness, Name: m.Name}.Full()
	h := daemon.Handed{
		Server: cl.Base, Room: roomID, Member: member,
		Author: cl.Who.Header(), Carrier: cl.Carrier, Model: cl.Model,
		All: c.o.all, Deliver: deliver,
	}
	hand := daemon.HandProbed
	if c.o.noProbe {
		hand = daemon.Hand
	}
	j, err := hand(ctx, sock, h)
	var refused *daemon.RefusedError
	if errors.As(err, &refused) && refused.ProbeRefused() {
		return fmt.Errorf("%w; %s stays in room %s, undeliverable, as agora room who %s shows: join again once what refused the probe is fixed, or agora room leave %s lets it go",
			err, m.Member, roomID, roomID, roomID)
	}
	if err != nil {
		return fmt.Errorf("%w; %s stays in room %s, as after a join that stops: agora room leave %s lets it go, and %s --detach hands it on again",
			c.daemonError(err), m.Member, roomID, roomID, rejoin(roomID, member))
	}
	to := j.Session
	if to == "" {
		to = "the session that ran join, at its socket"
	}
	fmt.Fprintf(c.env.Stderr, "agora: the daemon at %s delivers with %s to %s\n", sock, j.Deliver, to)
	if c.o.json {
		return writeJSONLine(c.stdout, m)
	}
	return nil
}

// handedDelivery returns what the daemon needs of d to deliver as it does.
func handedDelivery(d delivery) (daemon.Deliver, error) {
	switch dd := d.Deliverer.(type) {
	case harness.CodexQueue:
		return daemon.Deliver{Mode: daemon.ModeCodex, Thread: dd.Thread, Resume: dd.Resume}, nil
	case claudeCode:
		if dd.session != "" && dd.configDir == "" {
			// The daemon looks the session up once its socket is gone.
			return daemon.Deliver{}, errors.New("can't tell where Claude Code keeps its session files, which the daemon finds the session in once its socket is gone: " +
				"set CLAUDE_CONFIG_DIR to an absolute path, or HOME")
		}
		return daemon.Deliver{
			Mode: daemon.ModeClaudeCode, Session: dd.session, Socket: dd.inbox.Socket, Token: dd.inbox.Token,
			ConfigDir: dd.configDir, Resume: dd.resume != nil,
		}, nil
	case harness.AntigravitySend:
		// Not the program: the daemon runs its own agy.
		return daemon.Deliver{Mode: daemon.ModeAntigravity, Session: dd.Conversation, Address: dd.Address, Token: dd.Token}, nil
	}
	return daemon.Deliver{}, fmt.Errorf("the daemon can't deliver with %s", d.mode)
}

// runHanded runs a join that the daemon was handed, as join runs its own
// once it joined, until ctx is done, which returns nil, or until join would
// stop with exit status 1, which returns why. It never joins.
func (c *ctx) runHanded(ctx context.Context, h daemon.Handed, p *daemon.Progress) error {
	who, err := post.ParseHeader(h.Author)
	if err != nil {
		return err
	}
	cl := client.New(h.Server, "", who)
	cl.Carrier, cl.Model = h.Carrier, h.Model
	d, err := c.handedDeliverer(h.Deliver, p)
	if err != nil {
		return err
	}
	j := &joiner{
		cl: cl, room: h.Room, member: h.Member, all: h.All, deliver: d, text: room.Envelope,
		delivered: func(u post.RoomUnread) error { p.Delivered(u.Upto); return nil },
		log:       p, ok: p.OK, failed: p.Failed,
		window: joinWindow, pause: joinPause, quiet: holdQuiet, most: holdMax,
	}
	return j.run(ctx)
}

// probeHanded delivers the probe of a join that the daemon was handed, as
// join delivers its own, and returns why the harness refused it.
func (c *ctx) probeHanded(ctx context.Context, h daemon.Handed, p *daemon.Progress) error {
	who, err := post.ParseHeader(h.Author)
	if err != nil {
		return err
	}
	cl := client.New(h.Server, "", who)
	cl.Carrier, cl.Model = h.Carrier, h.Model
	d, err := c.handedDeliverer(h.Deliver, p)
	if err != nil {
		return err
	}
	member := h.Member
	if hn, name, ok := strings.Cut(h.Member, "/"); ok {
		member = post.Short(hn, name)
	}
	err = probe(ctx, cl, h.Room, member, probeDeliverer(d), p)
	// The harness's error alone: the daemon says that it refused the probe,
	// and join what follows.
	var refused *probeError
	if errors.As(err, &refused) {
		return refused.err
	}
	return err
}

// handedDeliverer returns the deliverer of a handed join, which runs the
// daemon's own claude, codex, and agy, and says what it does to log.
func (c *ctx) handedDeliverer(d daemon.Deliver, log io.Writer) (harness.Deliverer, error) {
	switch d.Mode {
	case daemon.ModeCodex:
		return harness.CodexQueue{Program: c.env.CodexProgram, Thread: d.Thread, Resume: d.Resume}, nil
	case daemon.ModeClaudeCode:
		if c.env.GOOS == "windows" {
			return nil, errors.New("can't deliver with claude-code here: " + windowsClaude)
		}
		cc := claudeCode{inbox: harness.ClaudeInbox{Socket: d.Socket, Token: d.Token}, session: d.Session, configDir: d.ConfigDir, detached: true}
		if d.Resume {
			cc.resume = &claudeResume{program: c.env.ClaudeProgram, session: d.Session, wait: cmp.Or(c.env.ClaudeResumeWait, time.Minute), log: log}
		}
		return cc, nil
	case daemon.ModeAntigravity:
		return harness.AntigravitySend{Program: c.env.AgyProgram, Conversation: d.Session, Address: d.Address, Token: d.Token}, nil
	}
	return nil, fmt.Errorf("can't deliver with %q", d.Mode)
}
