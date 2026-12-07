package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zlcwwhq/agora/internal/harness"
	"github.com/zlcwwhq/agora/internal/post"
)

// delivery is how join delivers: the deliverer, the mode that it is, and,
// when auto chose it, why.
type delivery struct {
	harness.Deliverer
	mode, why string
}

// windowsClaude is why join can't deliver into Claude Code on Windows.
const windowsClaude = "Claude Code's inbox is a named pipe on Windows, which agora can't reach yet"

// delivery chooses how join delivers, as --deliver says, printing to stdout.
// It fails if the mode can't deliver at all.
func (c *ctx) delivery(stdout io.Writer) (delivery, error) {
	switch c.o.deliver {
	case "print":
		if c.o.set["session"] || c.o.set["resume"] {
			return delivery{}, usagef("--session and --resume aren't for --deliver print, which delivers to standard output")
		}
		return delivery{Deliverer: harness.Print{W: stdout}, mode: "print"}, nil
	case "auto":
		return c.autoDelivery(stdout)
	case "claude-code":
		return c.claudeDelivery(c.o.session)
	case "codex":
		return c.codexDelivery(c.o.session)
	case "antigravity":
		return c.antigravityDelivery(c.o.session)
	}
	return delivery{}, usagef("invalid --deliver %q: want auto, print, claude-code, codex, or antigravity", c.o.deliver)
}

// autoDelivery chooses the first of claude-code, codex, antigravity, and
// print that applies. When it chooses print, its why says what kept it from
// the others.
func (c *ctx) autoDelivery(stdout io.Writer) (delivery, error) {
	var notClaude string
	switch self := c.env.Getenv("CLAUDE_CODE_SESSION_ID"); {
	case c.env.Getenv("CLAUDE_CODE_MESSAGING_SOCKET") == "":
		notClaude = "CLAUDE_CODE_MESSAGING_SOCKET isn't set"
	case c.env.GOOS == "windows":
		notClaude = windowsClaude
	case c.o.session != "" && c.o.session != self:
		notClaude = "--session isn't the session that runs join"
	default:
		// The session that runs join is delivered to through its own socket.
		return c.claudeDelivery("")
	}

	who, _, _ := c.identity(true) // a failure shows when join resolves it again
	thread := c.o.session
	if thread == "" {
		thread = c.env.Getenv("CODEX_THREAD_ID")
	}
	var notCodex string
	switch {
	case who.Harness != "codex":
		notCodex = "the identity's harness isn't codex"
	case thread == "":
		notCodex = "no Codex thread is known: --session or CODEX_THREAD_ID gives one"
	default:
		return c.codexDelivery(thread)
	}

	conv := c.o.session
	if conv == "" {
		conv = c.env.Getenv("ANTIGRAVITY_CONVERSATION_ID")
	}
	var notAntigravity string
	switch {
	case who.Harness != "antigravity":
		notAntigravity = "the identity's harness isn't antigravity"
	case c.env.Getenv("ANTIGRAVITY_LS_ADDRESS") == "":
		notAntigravity = "ANTIGRAVITY_LS_ADDRESS isn't set"
	case c.env.Getenv("ANTIGRAVITY_CSRF_TOKEN") == "":
		notAntigravity = "ANTIGRAVITY_CSRF_TOKEN isn't set"
	case conv == "":
		notAntigravity = "no Antigravity conversation is known: --session or ANTIGRAVITY_CONVERSATION_ID gives one"
	default:
		return c.antigravityDelivery(conv)
	}
	return delivery{Deliverer: harness.Print{W: stdout}, mode: "print",
		why: "not claude-code: " + notClaude + "; not codex: " + notCodex + "; not antigravity: " + notAntigravity}, nil
}

// codexDelivery delivers into the Codex thread, else CODEX_THREAD_ID, with
// codex queue.
func (c *ctx) codexDelivery(thread string) (delivery, error) {
	if thread == "" {
		thread = c.env.Getenv("CODEX_THREAD_ID")
	}
	if thread == "" {
		return delivery{}, errors.New("--deliver codex needs a thread: pass --session ID or set CODEX_THREAD_ID")
	}
	return delivery{Deliverer: harness.CodexQueue{Program: c.env.CodexProgram, Thread: thread, Resume: c.o.resume}, mode: "codex"}, nil
}

// antigravityDelivery delivers into the Antigravity conversation conv, else
// ANTIGRAVITY_CONVERSATION_ID, through its running language server with agy
// agentapi send-message.
func (c *ctx) antigravityDelivery(conv string) (delivery, error) {
	if c.o.set["resume"] {
		return delivery{}, usagef("--resume isn't for --deliver antigravity: Antigravity has no background resume, and its language server already wakes saved conversations")
	}
	if conv == "" {
		conv = c.env.Getenv("ANTIGRAVITY_CONVERSATION_ID")
	}
	if conv == "" {
		return delivery{}, errors.New("--deliver antigravity needs a conversation: pass --session ID or set ANTIGRAVITY_CONVERSATION_ID")
	}
	addr := c.env.Getenv("ANTIGRAVITY_LS_ADDRESS")
	if addr == "" {
		return delivery{}, errors.New("--deliver antigravity needs ANTIGRAVITY_LS_ADDRESS, which Antigravity gives the commands of its session: run join from an Antigravity session")
	}
	token := c.env.Getenv("ANTIGRAVITY_CSRF_TOKEN")
	if token == "" {
		return delivery{}, errors.New("--deliver antigravity needs ANTIGRAVITY_CSRF_TOKEN, which Antigravity gives the commands of its session: run join from an Antigravity session")
	}
	program := c.env.AgyProgram
	if program == "" {
		if exe := c.env.Getenv("ANTIGRAVITY_AGENTAPI_EXE"); filepath.IsAbs(exe) {
			program = exe
		}
	}
	return delivery{
		Deliverer: harness.AntigravitySend{
			Program:      program,
			Conversation: conv,
			Address:      addr,
			Token:        token,
		},
		mode: "antigravity",
	}, nil
}

// claudeDelivery delivers into the Claude Code session with id session, or,
// without one, into the session that runs join.
func (c *ctx) claudeDelivery(session string) (delivery, error) {
	if c.env.GOOS == "windows" {
		return delivery{}, errors.New("--deliver claude-code can't be used here: " + windowsClaude + "; --deliver print writes the messages to standard output")
	}
	d := claudeCode{session: session}
	if dirs := c.harnessDirs("CLAUDE_CONFIG_DIR", ".claude"); len(dirs) > 0 {
		d.configDir = dirs[0]
	}
	if session == "" {
		d.inbox = harness.ClaudeInbox{Socket: c.env.Getenv("CLAUDE_CODE_MESSAGING_SOCKET"), Token: c.env.Getenv("CLAUDE_CODE_MESSAGING_TOKEN")}
		if d.inbox.Socket == "" {
			return delivery{}, errors.New("--deliver claude-code without --session needs CLAUDE_CODE_MESSAGING_SOCKET, which Claude Code gives the commands of its session: " +
				"run join from one, or pass --session ID to deliver to a session by its id")
		}
		d.session = c.env.Getenv("CLAUDE_CODE_SESSION_ID")
	}
	if who, _, err := c.identity(true); err == nil {
		if err := subagentSeat(who, d.session, session); err != nil {
			return delivery{}, err
		}
	}
	if c.o.resume {
		if d.session == "" {
			return delivery{}, errors.New("--resume needs the session to resume: pass --session ID or set CLAUDE_CODE_SESSION_ID")
		}
		d.resume = &claudeResume{program: c.env.ClaudeProgram, session: d.session, wait: cmp.Or(c.env.ClaudeResumeWait, time.Minute)}
	}
	if (session != "" || c.o.resume) && d.configDir == "" {
		return delivery{}, errors.New("can't tell where Claude Code keeps its session files: set CLAUDE_CONFIG_DIR to an absolute path, or HOME")
	}
	return delivery{Deliverer: d, mode: "claude-code"}, nil
}

// subagentSeat fails, as api/cli.md's --deliver claude-code says, when who is
// a Claude Code subagent's identity, claude-code/S.SUFFIX, S being at least 8
// characters, and the inbox delivered to, inbox, is that of a session whose
// id is S or starts with it, or when the --session given, flag, is itself a
// subagent's: what is delivered reaches the session, not the subagent.
func subagentSeat(who post.Identity, inbox, flag string) error {
	const fix = "a Claude Code subagent can't be woken, and what is delivered into its session's inbox reaches the session, not the subagent: run the member as a session of its own"
	if s, rest, ok := strings.Cut(flag, "."); ok && len(s) >= 8 && rest != "" {
		return fmt.Errorf("--session %s is a subagent's, whose inbox no session has; %s", flag, fix)
	}
	if who.Harness != "claude-code" {
		return nil
	}
	if s, rest, ok := strings.Cut(who.Session, "."); ok && len(s) >= 8 && rest != "" && inbox != "" && strings.HasPrefix(inbox, s) {
		return fmt.Errorf("%s is a subagent of claude-code session %s, whose inbox join would deliver into; %s", who.Reader(), inbox, fix)
	}
	return nil
}

// claudeCode delivers into a Claude Code session's inbox, and, with resume,
// brings the session back where it doesn't run.
type claudeCode struct {
	// inbox is the socket and token of the session that runs join, when
	// join delivers to it; else the session is looked up by its id.
	inbox harness.ClaudeInbox
	// session is the id of the session to look up, or to bring back;
	// configDir is where Claude Code keeps its session files.
	session, configDir string
	// resume, if set, brings back a session that isn't running.
	resume *claudeResume
	// detached, for a join that the daemon runs, looks the session up by
	// its id once its own socket can't be connected to.
	detached bool
}

// Deliver delivers text into the session, bringing it back when it doesn't
// run and join was told to.
func (d claudeCode) Deliver(ctx context.Context, text string) error {
	if d.resume != nil {
		return d.resume.deliver(ctx, d, text)
	}
	return toInbox(ctx, d.inbox, d.configDir, d.session, text, d.detached)
}

// toInbox delivers text to the inbox of a session: to inbox, its own socket
// and token, if it has one, and else to the socket that the session files
// in configDir name for session, looked up for each delivery, as one that
// was resumed or restarted listens at a socket of its own. With lookup, a
// session whose own socket is gone is looked up too, since it may have been
// brought back; without an id, it isn't running. A session found by its id
// is delivered to without a token, so that its crossSessionInbound setting
// decides whether it takes the text.
func toInbox(ctx context.Context, inbox harness.ClaudeInbox, configDir, session, text string, lookup bool) error {
	if inbox.Socket != "" {
		err := inbox.Deliver(ctx, text)
		if !lookup || session == "" || !errors.Is(err, harness.ErrNotRunning) {
			return err
		}
	}
	socket, err := harness.FindClaudeSocket(configDir, session)
	if err != nil {
		return err
	}
	return harness.ClaudeInbox{Socket: socket}.Deliver(ctx, text)
}

// resumePoll is how often join looks for a session that it brought back.
const resumePoll = 250 * time.Millisecond

// claudeResume brings back a Claude Code session that isn't running, once
// per time it stops: with claude respawn, if it is a background one, else
// with claude --bg --resume, without a prompt, so that what it is sent
// arrives through its socket, as a message from another session. It follows
// a copy that claude started in its place.
type claudeResume struct {
	// program is claude; wait how long a session that it brought back has to
	// listen.
	program string
	wait    time.Duration
	// log, if set, is where it says what it does.
	log io.Writer

	mu sync.Mutex
	// session is the id of the session that it delivers to and brings back:
	// join's, or, once claude started a copy, the copy's.
	session string
	// pending is the session that it brought back, until it listens or its
	// wait is over.
	pending *broughtBack
}

// broughtBack is a session that claude was run to bring back.
type broughtBack struct {
	// short is the id that claude named, matched by the session files'
	// jobId; when it named none, the session files' sessionId is session.
	short, session string
	// until is when its wait is over.
	until time.Time
}

// matches reports whether s is the session that was brought back.
func (b *broughtBack) matches(s harness.ClaudeSession) bool {
	if b.short != "" {
		return s.JobID == b.short
	}
	return s.SessionID == b.session
}

func (r *claudeResume) logf(format string, args ...any) {
	if r.log != nil {
		fmt.Fprintf(r.log, "agora: "+format+"\n", args...)
	}
}

// deliver delivers text into the session, as d says where, bringing it back
// first if it isn't running and nothing that it ran is pending, then waiting
// for it.
func (r *claudeResume) deliver(ctx context.Context, d claudeCode, text string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending == nil {
		inbox := d.inbox
		if r.session != d.session {
			// Join's own socket and token are the session's that it left.
			inbox = harness.ClaudeInbox{}
		}
		err := toInbox(ctx, inbox, d.configDir, r.session, text, true)
		if !errors.Is(err, harness.ErrNotRunning) {
			return err
		}
		if err := r.bringBack(ctx); err != nil {
			return err
		}
	}
	return r.await(ctx, d.configDir, text)
}

// bringBack runs claude respawn for a background session that claude agents
// lists, else, or if either fails, claude --bg --resume, and makes what it
// started pending.
func (r *claudeResume) bringBack(ctx context.Context) error {
	if short := r.agentID(ctx); short != "" {
		err := harness.ClaudeRespawn{Program: r.program, ID: short}.Run(ctx)
		if err == nil {
			r.logf("claude-code session %s isn't running: restarted it with claude respawn %s", r.session, short)
			r.pending = &broughtBack{short: short, session: r.session, until: time.Now().Add(r.wait)}
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		r.logf("%v; resuming it instead", err)
	}
	short, err := harness.ClaudeResume{Program: r.program, Session: r.session}.Start(ctx)
	if err != nil {
		return err
	}
	r.logf("claude-code session %s isn't running: resumed it with claude --bg --resume", r.session)
	r.pending = &broughtBack{short: short, session: r.session, until: time.Now().Add(r.wait)}
	return nil
}

// agentID returns the short id under which claude agents lists the session
// as a background one, empty if it doesn't or can't list it.
func (r *claudeResume) agentID(ctx context.Context) string {
	agents, err := harness.ClaudeAgents(ctx, r.program)
	if err != nil {
		return ""
	}
	for _, a := range agents {
		if a.SessionID == r.session && a.Kind == "background" {
			return a.ID
		}
	}
	return ""
}

// await waits for the pending session to listen, and delivers text to it.
// Once it listens, the session that it is is the one delivered to from then
// on; once its wait is over, it is no longer pending, and the delivery fails
// as one to a session that isn't running.
func (r *claudeResume) await(ctx context.Context, configDir, text string) error {
	p := r.pending
	for {
		s, err := harness.FindClaudeSession(configDir, p.matches)
		if err == nil {
			err = harness.ClaudeInbox{Socket: s.Socket}.Deliver(ctx, text)
			if !errors.Is(err, harness.ErrNotRunning) {
				// It listens: delivered, or failed as to a running session.
				r.pending = nil
				r.follow(s.SessionID)
				return err
			}
		}
		if !errors.Is(err, harness.ErrNotRunning) {
			return err
		}
		if !time.Now().Before(p.until) {
			r.pending = nil
			return fmt.Errorf("%w: claude-code session %s didn't listen within %s of being brought back", harness.ErrNotRunning, p.session, r.wait)
		}
		if !sleep(ctx, resumePoll) {
			return fmt.Errorf("waiting for claude-code session %s: %w", p.session, ctx.Err())
		}
	}
}

// follow makes session the one delivered to and brought back from then on,
// saying so if it is a copy that claude started in place of the one before.
func (r *claudeResume) follow(session string) {
	if session == "" || session == r.session {
		return
	}
	r.logf("claude started claude-code session %s in place of %s, which it copied: delivering to %s from now on", session, r.session, session)
	r.session = session
}
