package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/daemon"
	"github.com/zlcwwhq/agora/internal/harness"
	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/testdir"
)

// daemonDir gives e a daemon directory of its own, AGORA_DAEMON_DIR, whose
// socket's path is short enough for macOS, which the names of the tests
// that call it keep to.
func (e *testEnv) daemonDir(t *testing.T) string {
	t.Helper()
	dir := testdir.New(t)
	if s := daemon.SocketIn(dir); len(s) > 100 {
		t.Fatalf("socket path %q is %d bytes: too long for macOS; give the test a shorter name", s, len(s))
	}
	e.vars["AGORA_DAEMON_DIR"] = dir
	return dir
}

// aDaemon is agora daemon, run in the test's process.
type aDaemon struct {
	err          syncBuffer
	socket, file string
	joins        int
	// stop stops it, and returns its exit status.
	stop func() int
}

// startDaemon runs agora daemon --json with args, and the Env that tweak
// changes, until the test ends or it is stopped, once it listens.
func (e *testEnv) startDaemon(t *testing.T, tweak func(*Env), args ...string) *aDaemon {
	t.Helper()
	d := &aDaemon{}
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	env := e.env(append([]string{"daemon", "--json"}, args...), nil, pw, &d.err)
	env.Context = ctx
	if tweak != nil {
		tweak(&env)
	}
	done := make(chan int, 1)
	go func() {
		code := Run(env)
		_ = pw.Close()
		done <- code
	}()
	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil {
		cancel()
		t.Fatalf("daemon: %v, exit %d: %s", err, <-done, d.err.String())
	}
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	var once sync.Once
	code := -1
	d.stop = func() int {
		once.Do(func() {
			cancel()
			select {
			case code = <-done:
			case <-time.After(15 * time.Second):
				t.Errorf("the daemon didn't stop: %s", d.err.String())
			}
		})
		return code
	}
	t.Cleanup(func() {
		if c := d.stop(); c != 0 {
			t.Errorf("the daemon exited %d: %s", c, d.err.String())
		}
	})
	var out struct {
		Socket string `json:"socket"`
		File   string `json:"file"`
		Joins  int    `json:"joins"`
	}
	if err := json.Unmarshal([]byte(line), &out); err != nil {
		t.Fatalf("the daemon printed %q", line)
	}
	d.socket, d.file, d.joins = out.Socket, out.File, out.Joins
	return d
}

// members returns the room's members.
func (e *testEnv) members(t *testing.T) []post.Member {
	t.Helper()
	var ms []post.Member
	e.json(t, &ms, "room", "who", "dev")
	return ms
}

// waiting waits until the room's only member's carrier waits for its
// messages.
func (e *testEnv) waiting(t *testing.T) {
	t.Helper()
	eventually(t, "waited for the member's messages", func() bool {
		ms := e.members(t)
		return len(ms) == 1 && ms[0].Waiting
	})
}

// daemonJoins returns the joins that the daemon runs.
func (e *testEnv) daemonJoins(t *testing.T) []daemon.Join {
	t.Helper()
	var joins []daemon.Join
	e.json(t, &joins, "daemon", "status")
	return joins
}

// keptJoins returns the joins in the daemon's file.
func keptJoins(t *testing.T, file string) []daemon.Kept {
	t.Helper()
	kept, err := daemon.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	return kept
}

// The daemon replaces a socket at which nothing answers, needs no identity,
// board, or server, and fails while another answers; stopped, it removes its
// socket and keeps its file, and, started again, it runs the file's joins
// again, never joining: what was said meanwhile is delivered, and a member
// that left meanwhile stops its join. It refuses a later version's file.
func TestDaemonCmd(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	dir := e.daemonDir(t)
	sock, file := filepath.Join(dir, "daemon.sock"), filepath.Join(dir, "daemon.json")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	program, runs := fake(t, 0)

	d := e.startDaemon(t, withPrograms(program), "--as", "nobody", "--server", "127.0.0.1:1", "--board", "Nope", "--model", "two words")
	if d.socket != sock || d.file != file || d.joins != 0 {
		t.Errorf("the daemon printed %+v", d)
	}
	e.mustFail(t, 1, "a daemon, of agora v0.5.0-test, already answers at "+sock, "daemon")
	if joins := e.daemonJoins(t); joins == nil || len(joins) != 0 {
		t.Errorf("status = %#v", joins)
	}
	if out := e.ok(t, "daemon", "status"); !strings.Contains(out, "runs no joins") {
		t.Errorf("status = %q", out)
	}

	e.vars["CODEX_THREAD_ID"] = thread
	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach", "--no-probe")
	e.waiting(t)
	if code := d.stop(); code != 0 {
		t.Errorf("the daemon exited %d: %s", code, d.err.String())
	}
	if _, err := os.Stat(sock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the socket once the daemon stopped: %v", err)
	}
	if kept := keptJoins(t, file); len(kept) != 1 || kept[0].Join.Member != "codex/ops" {
		t.Errorf("the file once the daemon stopped: %+v", kept)
	}
	if !strings.Contains(d.err.String(), "agora: stopped: the joins stay in "+file) {
		t.Errorf("the daemon said %q", d.err.String())
	}

	e.say(t, "@codex/ops while you were away")
	d = e.startDaemon(t, withPrograms(program))
	if d.joins != 1 {
		t.Errorf("the daemon runs %d joins again", d.joins)
	}
	eventually(t, "delivered what was said meanwhile", func() bool { return e.cursor(t) == 1 })
	want := []string{"queue", "--thread", thread, "--message", news("codex/ops", "  #1 human/alice: @codex/ops while you were away")}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("codex ran with %q, want %q", got, want)
	}
	if !strings.Contains(d.err.String(), "agora: running again the join of codex/ops in room dev on http://"+e.vars["AGORA_SERVER"]) {
		t.Errorf("the daemon said %q", d.err.String())
	}

	d.stop()
	e.ok(t, "room", "leave", "dev")
	d = e.startDaemon(t, withPrograms(program))
	eventually(t, "stopped the join of a member that left", func() bool { return strings.Contains(d.err.String(), "for good") })
	if ms := e.members(t); len(ms) != 0 {
		t.Errorf("the daemon joined again: %+v", ms)
	}
	if kept := keptJoins(t, file); len(kept) != 0 {
		t.Errorf("the file: %+v", kept)
	}

	d.stop()
	later := `{"daemon": 2, "joins": [{"since": "2027-01-01T00:00:00Z", "join": {}}]}`
	if err := os.WriteFile(file, []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	e.mustFail(t, 1, file+" isn't a file of this agora's daemon", "daemon")
	if b, _ := os.ReadFile(file); string(b) != later {
		t.Errorf("the file became %s", b)
	}
	if _, err := os.Stat(sock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the socket of a daemon that refused its file: %v", err)
	}
}

// --detach joins once a daemon answers, prints the <member> alone with
// --json, and hands the join to the daemon, which delivers with codex as
// join would, as the identity that joined, and shows what it does.
func TestDetachCodex(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.daemonDir(t)
	program, runs := fake(t, 0)
	d := e.startDaemon(t, withPrograms(program))
	e.vars["CODEX_THREAD_ID"] = thread

	r := e.run("room", "join", "dev", "--name", "ops", "--detach", "--resume", "--json", "--no-probe")
	if r.code != 0 {
		t.Fatalf("join exited %d: %s", r.code, r.err)
	}
	var m post.Member
	if strings.Count(r.out, "\n") != 1 || json.Unmarshal([]byte(r.out), &m) != nil || m.Member != "codex/ops" {
		t.Errorf("standard output = %q", r.out)
	}
	for _, want := range []string{"agora: joined room dev as codex/ops, carried by codex/019a2b3c@testbox\n", "agora: the daemon at " + d.socket + " delivers with codex to " + thread + "\n"} {
		if !strings.Contains(r.err, want) {
			t.Errorf("standard error lacks %q: %q", want, r.err)
		}
	}
	e.waiting(t)
	e.say(t, "@codex/ops can you check?")
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	want := []string{"queue", "--thread", thread, "--message", news("codex/ops", "  #1 human/alice: @codex/ops can you check?"), "--resume"}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("codex ran with %q, want once with %q", got, want)
	}
	if !strings.Contains(d.err.String(), "agora: room dev, codex/ops: delivered 1 message, #1\n") {
		t.Errorf("the daemon said %q", d.err.String())
	}

	// agora daemon status shows the join, as <join>.
	var raw []map[string]any
	e.json(t, &raw, "daemon", "status")
	if len(raw) != 1 {
		t.Fatalf("status = %v", raw)
	}
	keys := []string{"all", "carrier", "deliver", "delivered", "error", "failed", "member", "resume", "room", "server", "session", "since", "upto"}
	got := raw[0]
	if k := slices.Sorted(func(yield func(string) bool) {
		for k := range got {
			if !yield(k) {
				return
			}
		}
	}); !slices.Equal(k, keys) {
		t.Errorf("status has %q, want %q", k, keys)
	}
	if got["server"] != "http://"+e.vars["AGORA_SERVER"] || got["room"] != "dev" || got["member"] != "codex/ops" || got["carrier"] != "codex/019a2b3c@testbox" ||
		got["deliver"] != "codex" || got["session"] != thread || got["all"] != false || got["resume"] != true || got["upto"] != 1.0 ||
		got["error"] != "" || got["failed"] != "" {
		t.Errorf("status = %v", got)
	}
	for _, k := range []string{"since", "delivered"} {
		if _, err := time.Parse(time.RFC3339, got[k].(string)); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}

	// A delivery that fails is said, shown, and tried again; a round that
	// succeeds clears it.
	t.Setenv(exitEnv, "3")
	t.Setenv(stderrEnv, "thread not found")
	e.say(t, "@codex/ops again")
	eventually(t, "showed the failure", func() bool {
		js := e.daemonJoins(t)
		return len(js) == 1 && strings.Contains(js[0].Error, "delivering 1 message, #2 failed") && strings.Contains(js[0].Error, "thread not found") && js[0].Failed != ""
	})
	if !strings.Contains(d.err.String(), "agora: room dev, codex/ops: delivering 1 message, #2 failed") || !strings.Contains(d.err.String(), "trying again in 1s") {
		t.Errorf("the daemon said %q", d.err.String())
	}
	if c := e.cursor(t); c != 1 {
		t.Errorf("cursor after a delivery that failed = %d", c)
	}
	t.Setenv(exitEnv, "0")
	eventually(t, "delivered once it could", func() bool {
		js := e.daemonJoins(t)
		return len(js) == 1 && js[0].Upto == 2 && js[0].Error == "" && js[0].Failed == ""
	})
	out := e.ok(t, "daemon", "status")
	for _, want := range []string{"codex/ops in room dev on http://", "carried by codex/019a2b3c@testbox · delivering with codex to " + thread + " --resume", "last delivered", "up to #2"} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q: %q", want, out)
		}
	}
}

// closableSocket listens on a Unix socket until it is closed, and returns
// what each connection sends.
func closableSocket(t *testing.T) (string, <-chan sent, func()) {
	t.Helper()
	path := socketPath(t)
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan sent, 16)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				b, err := readToEnd(conn, 5*time.Second)
				got <- sent{string(b), err}
			}()
		}
	}()
	var once sync.Once
	stop := func() { once.Do(func() { l.Close() }) }
	t.Cleanup(stop)
	return path, got, stop
}

// A Claude Code session that joins with --detach is delivered to at its own
// socket, with its token, which status never shows; once that socket is
// gone, the daemon finds the session by its id in the session files.
func TestDetachClaude(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	dir := e.daemonDir(t)
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	own, ownGot, closeOwn := closableSocket(t)
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = own
	e.vars["CLAUDE_CODE_MESSAGING_TOKEN"] = "tok-secret"
	e.startDaemon(t, nil)

	r := e.run("room", "join", "dev", "--name", "reviewer", "--detach", "--no-probe")
	if r.code != 0 || !strings.Contains(r.err, "delivers with claude-code to "+self) {
		t.Fatalf("join exited %d: %s", r.code, r.err)
	}
	e.say(t, "@claude-code/reviewer hello")
	want := `{"type":"auth","token":"tok-secret"}` + "\n" + userLine(news("claude-code/reviewer", "  #1 human/alice: @claude-code/reviewer hello"))
	if s := receive(t, ownGot); s.data != want {
		t.Errorf("the session's socket got %q, want %q", s.data, want)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	for _, args := range [][]string{{"daemon", "status"}, {"daemon", "status", "--json"}} {
		if out := e.ok(t, args...); strings.Contains(out, "tok-secret") || !strings.Contains(out, self) {
			t.Errorf("%v = %q", args, out)
		}
	}
	file := filepath.Join(dir, "daemon.json")
	if kept := keptJoins(t, file); len(kept) != 1 || kept[0].Join.Deliver != (daemon.Deliver{Mode: "claude-code", Session: self, Socket: own, Token: "tok-secret", ConfigDir: config}) {
		t.Errorf("the file: %+v", kept)
	}
	if fi, err := os.Stat(file); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("the file's mode: %v, %v", fi, err)
	}

	closeOwn()
	sock, got := serveSocket(t)
	writeSession(t, config, "1.json", self, sock)
	e.say(t, "@claude-code/reviewer again")
	if s := receive(t, got); s.data != userLine(news("claude-code/reviewer", "  #2 human/alice: @claude-code/reviewer again")) {
		t.Errorf("the socket that the session file names got %q", s.data)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 2 })

	// Without the session's id, a session whose socket is gone isn't
	// running.
	gone := claudeCode{inbox: harness.ClaudeInbox{Socket: own, Token: "tok"}, configDir: config, detached: true}
	if err := gone.Deliver(t.Context(), "x"); !errors.Is(err, harness.ErrNotRunning) {
		t.Errorf("error = %v", err)
	}
}

// With --resume, the daemon brings back a session that isn't running, as
// join does, and says so naming the room and the member.
func TestDetachResume(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.daemonDir(t)
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	program, runs := fake(t, 0)
	t.Setenv(stdoutEnv, "backgrounded · 7e9a1b22 (idle — send a prompt to start)\n")
	d := e.startDaemon(t, withPrograms(program))

	e.ok(t, "room", "join", "dev", "--name", "reviewer", "--deliver", "claude-code", "--session", other, "--resume", "--detach")
	e.say(t, "@claude-code/reviewer wake up")
	eventually(t, "resumed", func() bool { return len(runs()) == 2 })
	want := [][]string{{"agents", "--json", "--all"}, {"--bg", "--resume", other}}
	if got := runs(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("claude ran with %q, want %q", got, want)
	}
	sock, got := serveSocket(t)
	writeJob(t, config, "114422.json", other, "7e9a1b22", sock)
	if s := receive(t, got); s.data != userLine(news("claude-code/reviewer", "  #1 human/alice: @claude-code/reviewer wake up")) {
		t.Errorf("the socket got %q", s.data)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	if !strings.Contains(d.err.String(), "agora: room dev, claude-code/reviewer: claude-code session "+other+" isn't running: resumed it with claude --bg --resume") {
		t.Errorf("the daemon said %q", d.err.String())
	}
}

// Joining the same member again with --detach replaces the daemon's join of
// it; so does another identity's join with --detach, unless the join that it
// took the member from stopped for good first: never do two run.
func TestDetachReplace(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.daemonDir(t)
	program, runs := fake(t, 0)
	d := e.startDaemon(t, withPrograms(program))
	e.vars["CODEX_THREAD_ID"] = thread

	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach", "--no-probe")
	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach", "--session", other, "--no-probe")
	if js := e.daemonJoins(t); len(js) != 1 || js[0].Session != other || js[0].Carrier != "codex/019a2b3c@testbox" {
		t.Errorf("status = %+v", js)
	}
	if n := strings.Count(d.err.String(), "agora: replaced the join of codex/ops in room dev"); n != 1 {
		t.Errorf("the daemon said it replaced the join %d times: %q", n, d.err.String())
	}
	const taker = "019b4d5e-0000-7000-8000-000000000004"
	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach", "--as", "codex/"+taker, "--session", taker, "--no-probe")
	if js := e.daemonJoins(t); len(js) != 1 || js[0].Session != taker || js[0].Carrier != "codex/019b4d5e@testbox" {
		t.Errorf("status = %+v", js)
	}
	e.waiting(t)
	e.say(t, "@codex/ops which thread?")
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	if got := runs(); len(got) != 1 || got[0][2] != taker {
		t.Errorf("codex ran with %q", got)
	}
}

// Two Codex threads started within a minute or so of each other share the
// first 8 characters of their ids, which is all that <member>'s member shows
// of them: joined without --name, each is a member of its own, which the
// daemon keeps apart, in full, and delivers to.
func TestDetachTwins(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.daemonDir(t)
	program, runs := fake(t, 0)
	e.startDaemon(t, withPrograms(program))
	const a, b = "019a2b3c-aaaa-7000-8000-000000000005", "019a2b3c-bbbb-7000-8000-000000000006"
	for _, th := range []string{a, b} {
		e.vars["CODEX_THREAD_ID"] = th
		e.ok(t, "room", "join", "dev", "--detach", "--no-probe")
	}
	js := e.daemonJoins(t)
	if len(js) != 2 || js[0].Member != "codex/"+a || js[0].Session != a || js[1].Member != "codex/"+b || js[1].Session != b {
		t.Fatalf("status = %+v", js)
	}
	eventually(t, "both waited for their messages", func() bool {
		ms := e.members(t)
		return len(ms) == 2 && ms[0].Waiting && ms[1].Waiting
	})
	e.say(t, "@codex twins?")
	eventually(t, "delivered to both", func() bool {
		ms := e.members(t)
		return len(ms) == 2 && ms[0].Cursor == 1 && ms[1].Cursor == 1
	})
	var threads []string
	for _, r := range runs() {
		threads = append(threads, r[2])
	}
	if slices.Sort(threads); !slices.Equal(threads, []string{a, b}) {
		t.Errorf("codex queued to %q", threads)
	}
}

// agora room leave, and another session's taking the member over, stop the
// daemon's join, which it removes from its file, saying why.
func TestDetachLeave(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	file := filepath.Join(e.daemonDir(t), "daemon.json")
	program, _ := fake(t, 0)
	d := e.startDaemon(t, withPrograms(program))
	e.vars["CODEX_THREAD_ID"] = thread

	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach")
	e.waiting(t)
	e.ok(t, "room", "leave", "dev")
	eventually(t, "stopped the join", func() bool { return len(e.daemonJoins(t)) == 0 })
	if kept := keptJoins(t, file); len(kept) != 0 {
		t.Errorf("the file: %+v", kept)
	}
	if !strings.Contains(d.err.String(), "agora: stopped the join of codex/ops in room dev on http://"+e.vars["AGORA_SERVER"]+" for good, and removed it from "+file+
		": stopped delivering to codex/ops in room dev") {
		t.Errorf("the daemon said %q", d.err.String())
	}

	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach")
	e.waiting(t)
	if _, err := e.roomClient(post.Identity{Harness: "codex", Session: "019b4d5e-2222", Node: "desk"}).Join(t.Context(), "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "stopped the join", func() bool { return len(e.daemonJoins(t)) == 0 })
	if kept := keptJoins(t, file); len(kept) != 0 {
		t.Errorf("the file: %+v", kept)
	}
	if !strings.Contains(d.err.String(), "codex/019b4d5e@desk took it") {
		t.Errorf("the daemon said %q", d.err.String())
	}
}

// --detach fails before it joins without a daemon, saying where it looked
// and what to do, and with a delivery that the daemon can't make.
func TestDetachFails(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	dir := e.daemonDir(t)
	sock := filepath.Join(dir, "daemon.sock")
	e.vars["CODEX_THREAD_ID"] = thread

	r := e.run("room", "join", "dev", "--name", "ops", "--detach", "--json")
	for _, want := range []string{"no daemon answers at " + sock, "start agora daemon, outside any sandbox, and let a sandbox that this command runs in connect to " + sock} {
		if r.code != 1 || r.out != "" || !strings.Contains(r.err, want) {
			t.Errorf("join without a daemon: exit %d, %q, %q; want %q", r.code, r.out, r.err, want)
		}
	}
	e.mustFail(t, 2, "--deliver print isn't for --detach", "room", "join", "dev", "--detach", "--deliver", "print")
	e.mustFail(t, 1, "auto chose none of them: not claude-code: CLAUDE_CODE_MESSAGING_SOCKET isn't set; not codex: the identity's harness isn't codex",
		"room", "join", "dev", "--detach", "--as", "human/alice")
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = filepath.Join(dir, "cc.sock")
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	e.vars["HOME"] = "relative"
	e.mustFail(t, 1, "can't tell where Claude Code keeps its session files", "room", "join", "dev", "--detach")
	e.vars["HOME"] = e.home
	delete(e.vars, "CLAUDE_CODE_MESSAGING_SOCKET")
	delete(e.vars, "CLAUDE_CODE_SESSION_ID")

	// Without AGORA_DAEMON_DIR, or with one that isn't absolute, the daemon
	// directory is agora's state directory.
	state := filepath.Join(e.vars["XDG_STATE_HOME"], "agora", "daemon.sock")
	for _, v := range []string{"", "relative"} {
		e.vars["AGORA_DAEMON_DIR"] = v
		e.mustFail(t, 1, "no daemon answers at "+state, "room", "join", "dev", "--name", "ops", "--detach")
		e.mustFail(t, 1, "no daemon answers at "+state, "daemon", "status")
	}
	if ms := e.members(t); len(ms) != 0 {
		t.Errorf("members = %+v", ms)
	}
}

// fakeDaemon answers at sock what answer returns for each request's op,
// closing the connection without an answer for "".
func fakeDaemon(t *testing.T, sock string, answer func(op string) string) {
	t.Helper()
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				line, err := bufio.NewReader(conn).ReadString('\n')
				var req struct{ Op string }
				if err != nil || json.Unmarshal([]byte(line), &req) != nil {
					return
				}
				if a := answer(req.Op); a != "" {
					io.WriteString(conn, a+"\n")
				}
			}()
		}
	}()
}

// A daemon of another version, or one that refuses the join, or can't be
// reached, once joined, fails join: before it joins, or leaving the member
// joined.
func TestDetachRefused(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	sock := daemon.SocketIn(e.daemonDir(t))
	e.vars["CODEX_THREAD_ID"] = thread
	var answers atomic.Pointer[map[string]string]
	answer := func(a map[string]string) { answers.Store(&a) }
	fakeDaemon(t, sock, func(op string) string { return (*answers.Load())[op] })
	join := []string{"room", "join", "dev", "--name", "ops", "--detach", "--json"}

	answer(map[string]string{"hello": `{"daemon":2,"agora":"v9.0.0"}`})
	for _, want := range []string{"the daemon at " + sock + ", of agora v9.0.0, answered with what this agora can't read: it is of version 2",
		"start the daemon again with the agora that ran this command, v0.5.0-test"} {
		e.mustFail(t, 1, want, join...)
	}
	if ms := e.members(t); len(ms) != 0 {
		t.Errorf("members = %+v", ms)
	}

	answer(map[string]string{
		"hello": `{"daemon":1,"agora":"v9.0.0"}`,
		"join":  `{"daemon":1,"agora":"v9.0.0","error":"agora v9.0.0's daemon doesn't take this request: join: no delivery mode \"codex\""}`,
	})
	for _, want := range []string{"refused the request: agora v9.0.0's daemon doesn't take this request: join: no delivery mode", "start the daemon again with the agora that ran this command",
		"codex/ops stays in room dev, as after a join that stops: agora room leave dev lets it go, and agora room join dev --name ops --detach hands it on again"} {
		e.mustFail(t, 1, want, join...)
	}
	if ms := e.members(t); len(ms) != 1 || ms[0].Member != "codex/ops" {
		t.Errorf("members = %+v", ms)
	}

	answer(map[string]string{"hello": `{"daemon":1,"agora":"v9.0.0"}`})
	for _, want := range []string{"no daemon answers at " + sock, "without an answer", "codex/ops stays in room dev"} {
		e.mustFail(t, 1, want, join...)
	}
	if ms := e.members(t); len(ms) != 1 {
		t.Errorf("members = %+v", ms)
	}
}

// An Antigravity conversation that joins with --detach is delivered to
// through the language server that join handed the daemon, which runs its
// own agy, never ANTIGRAVITY_AGENTAPI_EXE; status never shows the token.
// Once the language server is gone, deliveries fail until the conversation
// joins again with --detach, handing the daemon the one that runs it now.
func TestDetachAgy(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	dir := e.daemonDir(t)
	program, runs := fake(t, 0)
	envPath := filepath.Join(testdir.New(t), "env.json")
	t.Setenv(envOutEnv, envPath)
	childEnv := func() map[string]string {
		t.Helper()
		var got map[string]string
		b, err := os.ReadFile(envPath)
		if err != nil || json.Unmarshal(b, &got) != nil {
			t.Fatalf("the child's environment: %s, %v", b, err)
		}
		return got
	}
	d := e.startDaemon(t, withPrograms(program))
	e.vars["ANTIGRAVITY_CONVERSATION_ID"] = conv
	e.vars["ANTIGRAVITY_LS_ADDRESS"] = "localhost:46745"
	e.vars["ANTIGRAVITY_CSRF_TOKEN"] = "csrf-secret"
	e.vars["ANTIGRAVITY_AGENTAPI_EXE"] = filepath.Join(testdir.New(t), "not-agy")

	e.mustFail(t, 2, "--resume isn't for --deliver antigravity", "room", "join", "dev", "--name", "reviewer", "--detach", "--resume")
	r := e.run("room", "join", "dev", "--name", "reviewer", "--detach", "--no-probe")
	if r.code != 0 || !strings.Contains(r.err, "agora: the daemon at "+d.socket+" delivers with antigravity to "+conv+"\n") {
		t.Fatalf("join exited %d: %s", r.code, r.err)
	}
	e.waiting(t)
	e.say(t, "@antigravity/reviewer hello")
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	want := []string{"agentapi", "send-message", "--", conv, news("antigravity/reviewer", "  #1 human/alice: @antigravity/reviewer hello")}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("agy ran with %q, want once with %q", got, want)
	}
	if got := childEnv(); got["ANTIGRAVITY_LS_ADDRESS"] != "localhost:46745" || got["ANTIGRAVITY_CSRF_TOKEN"] != "csrf-secret" || got["ANTIGRAVITY_CONVERSATION_ID"] != "" {
		t.Errorf("agy's environment = %v", got)
	}
	for _, args := range [][]string{{"daemon", "status"}, {"daemon", "status", "--json"}} {
		if out := e.ok(t, args...); strings.Contains(out, "csrf-secret") || !strings.Contains(out, conv) || !strings.Contains(out, "antigravity") {
			t.Errorf("%v = %q", args, out)
		}
	}
	if js := e.daemonJoins(t); len(js) != 1 || js[0].Deliver != "antigravity" || js[0].Session != conv {
		t.Errorf("status = %+v", js)
	}
	agy := daemon.Deliver{Mode: "antigravity", Session: conv, Address: "localhost:46745", Token: "csrf-secret"}
	if kept := keptJoins(t, filepath.Join(dir, "daemon.json")); len(kept) != 1 || kept[0].Join.Deliver != agy {
		t.Errorf("the file: %+v", kept)
	}

	// The language server is gone: agentapi fails, and the daemon tries
	// again, until the conversation, running again, joins again.
	t.Setenv(exitEnv, "1")
	t.Setenv(stdoutEnv, `{"response":{},"error":"connection refused"}`)
	e.say(t, "@antigravity/reviewer are you there?")
	eventually(t, "showed the failure", func() bool {
		js := e.daemonJoins(t)
		return len(js) == 1 && strings.Contains(js[0].Error, "connection refused")
	})
	e.vars["ANTIGRAVITY_LS_ADDRESS"] = "localhost:50123"
	e.vars["ANTIGRAVITY_CSRF_TOKEN"] = "csrf-2"
	e.ok(t, "room", "join", "dev", "--name", "reviewer", "--detach", "--no-probe")
	t.Setenv(exitEnv, "0")
	t.Setenv(stdoutEnv, "")
	eventually(t, "delivered through the new language server", func() bool { return e.cursor(t) == 2 })
	if got := childEnv(); got["ANTIGRAVITY_LS_ADDRESS"] != "localhost:50123" || got["ANTIGRAVITY_CSRF_TOKEN"] != "csrf-2" {
		t.Errorf("agy's environment = %v", got)
	}
	agy.Address, agy.Token = "localhost:50123", "csrf-2"
	if kept := keptJoins(t, filepath.Join(dir, "daemon.json")); len(kept) != 1 || kept[0].Join.Deliver != agy {
		t.Errorf("the file: %+v", kept)
	}
}
