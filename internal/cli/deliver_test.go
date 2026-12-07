package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/harness"
	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/testdir"
)

// The test binary doubles as the fake claude, codex, and agy that join runs,
// as harness' tests do, so that the tests need no shell and no other
// executable, and run alike on Linux, macOS, and Windows. A run with fakeEnv
// set is the fake: it appends its arguments, as a JSON array on a line, to the
// file that argsEnv names, writes stdoutEnv to its standard output and
// stderrEnv to its standard error, and exits with the status of exitEnv. As
// claude agents, it writes agentsEnv to its standard output, and exits with 0;
// as claude respawn, it exits with the status of respawnExitEnv. When envOutEnv
// is set, it writes the ANTIGRAVITY_* variables that it received to that file.
const (
	fakeEnv        = "AGORA_CLI_FAKE"
	argsEnv        = "AGORA_CLI_FAKE_ARGS"
	envOutEnv      = "AGORA_CLI_FAKE_ENV"
	stdoutEnv      = "AGORA_CLI_FAKE_STDOUT"
	stderrEnv      = "AGORA_CLI_FAKE_STDERR"
	exitEnv        = "AGORA_CLI_FAKE_EXIT"
	agentsEnv      = "AGORA_CLI_FAKE_AGENTS"
	respawnExitEnv = "AGORA_CLI_FAKE_RESPAWN_EXIT"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) != "" {
		os.Exit(runFake())
	}
	os.Exit(m.Run())
}

func runFake() int {
	if path := os.Getenv(argsEnv); path != "" {
		b, err := json.Marshal(os.Args[1:])
		if err != nil {
			return 99
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return 99
		}
		if _, err := f.Write(append(b, '\n')); err != nil || f.Close() != nil {
			return 99
		}
	}
	if path := os.Getenv(envOutEnv); path != "" {
		got := map[string]string{}
		for _, k := range []string{"ANTIGRAVITY_LS_ADDRESS", "ANTIGRAVITY_CSRF_TOKEN", "ANTIGRAVITY_CONVERSATION_ID", "ANTIGRAVITY_SOURCE_METADATA"} {
			if v, ok := os.LookupEnv(k); ok {
				got[k] = v
			}
		}
		b, err := json.Marshal(got)
		if err != nil || os.WriteFile(path, b, 0o644) != nil {
			return 99
		}
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "agents":
			os.Stdout.WriteString(os.Getenv(agentsEnv))
			return 0
		case "respawn":
			code, _ := strconv.Atoi(os.Getenv(respawnExitEnv))
			return code
		}
	}
	os.Stdout.WriteString(os.Getenv(stdoutEnv))
	os.Stderr.WriteString(os.Getenv(stderrEnv))
	code, _ := strconv.Atoi(os.Getenv(exitEnv))
	return code
}

// fake makes the test binary the program that join runs, which exits with
// status exit. It returns the program and a function that returns the
// arguments of each of its runs.
func fake(t *testing.T, exit int) (string, func() [][]string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(testdir.New(t), "args")
	t.Setenv(fakeEnv, "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0") // else the race detector holds a successful exit for a second
	t.Setenv(argsEnv, path)
	t.Setenv(stdoutEnv, "")
	t.Setenv(stderrEnv, "")
	t.Setenv(exitEnv, strconv.Itoa(exit))
	t.Setenv(agentsEnv, "[]")
	t.Setenv(respawnExitEnv, "0")
	return self, func() [][]string {
		b, err := os.ReadFile(path)
		// A run that is still writing its line hasn't run yet.
		b = b[:bytes.LastIndexByte(b, '\n')+1]
		if err != nil || len(b) == 0 {
			return nil
		}
		var runs [][]string
		for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
			var args []string
			if json.Unmarshal([]byte(line), &args) != nil {
				t.Fatalf("the fake program's arguments: %q", b)
			}
			runs = append(runs, args)
		}
		return runs
	}
}

// What a connection to a socket sent, until the sender closed it.
type sent struct {
	data string
	err  error
}

// socketPath returns a path for a socket in a directory of its own. Socket
// paths are limited to about 104 bytes on macOS, which the names of the
// tests that call it keep to.
func socketPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(testdir.New(t), "s")
	if len(path) > 100 {
		t.Fatalf("socket path %q is %d bytes: too long for macOS; give the test a shorter name", path, len(path))
	}
	return path
}

// listen listens on the Unix socket at path until the test ends, and returns
// what each connection sends.
func listen(t *testing.T, path string) <-chan sent {
	t.Helper()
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
				b, err := readToEnd(conn, 5*time.Second) // returns once the sender closes
				got <- sent{string(b), err}
			}()
		}
	}()
	t.Cleanup(func() { l.Close() })
	return got
}

// readToEnd reads conn to its end within d, as io.ReadAll with a deadline
// would, but in tries of 100 ms, each a read of its own: on Windows, a read
// of a Unix socket that waits when the sender closes is now and then never
// woken by the end, which a read started after it sees at once (0122).
func readToEnd(conn net.Conn, d time.Duration) ([]byte, error) {
	var b []byte
	buf := make([]byte, 4096)
	end := time.Now().Add(d)
	for {
		try := time.Now().Add(100 * time.Millisecond)
		if try.After(end) {
			try = end
		}
		if err := conn.SetReadDeadline(try); err != nil {
			return b, err
		}
		n, err := conn.Read(buf)
		b = append(b, buf[:n]...)
		switch {
		case errors.Is(err, io.EOF):
			return b, nil
		case errors.Is(err, os.ErrDeadlineExceeded) && time.Now().Before(end):
			continue
		case err != nil:
			return b, err
		}
	}
}

func serveSocket(t *testing.T) (string, <-chan sent) {
	t.Helper()
	path := socketPath(t)
	return path, listen(t, path)
}

func receive(t *testing.T, got <-chan sent) sent {
	t.Helper()
	select {
	case s := <-got:
		if s.err != nil {
			t.Errorf("the connection wasn't closed after the lines: %v", s.err)
		}
		return s
	case <-time.After(10 * time.Second):
		t.Fatal("nothing arrived at the socket")
		return sent{}
	}
}

// nothing fails the test if the socket got anything.
func nothing(t *testing.T, what string, got <-chan sent) {
	t.Helper()
	select {
	case s := <-got:
		t.Errorf("%s: the socket got %q", what, s.data)
	case <-time.After(100 * time.Millisecond):
	}
}

// poisonProcessEnv points the process's own variables that name a Claude
// Code, Codex, or Antigravity session at values that fail or are caught, so
// that a command that read them, rather than its Env, would be caught and
// would never reach a session that really runs where the tests do.
func poisonProcessEnv(t *testing.T) {
	t.Helper()
	sock, got := serveSocket(t)
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", sock)
	t.Setenv("CLAUDE_CODE_MESSAGING_TOKEN", "from-the-process")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "from-the-process")
	t.Setenv("CLAUDE_CONFIG_DIR", testdir.New(t))
	t.Setenv("CODEX_THREAD_ID", "from-the-process")
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "from-the-process")
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "127.0.0.1:1")
	t.Setenv("ANTIGRAVITY_CSRF_TOKEN", "from-the-process")
	t.Setenv("ANTIGRAVITY_AGENTAPI_EXE", filepath.Join(testdir.New(t), "poison-agy"))
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"from":"process"}`)
	t.Cleanup(func() { nothing(t, "the process's own session", got) })
}

// writeSession writes the session file of session id in configDir, as Claude
// Code does, naming socket, replacing the file name's.
func writeSession(t *testing.T, configDir, name, id, socket string) {
	t.Helper()
	writeSessionFile(t, configDir, name, map[string]any{"pid": 1, "sessionId": id, "kind": "bg", "messagingSocketPath": socket, "status": "idle"})
}

// writeJob writes the session file of the background session id, whose short
// id is job, as writeSession does.
func writeJob(t *testing.T, configDir, name, id, job, socket string) {
	t.Helper()
	writeSessionFile(t, configDir, name, map[string]any{"pid": 1, "sessionId": id, "kind": "bg", "jobId": job, "messagingSocketPath": socket, "status": "idle"})
}

func writeSessionFile(t *testing.T, configDir, name string, file map[string]any) {
	t.Helper()
	b, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(configDir, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Join reads the directory while the test writes: a file appears whole.
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// ids of the session that runs join, of another, of a Codex thread, and of
// an Antigravity conversation.
const (
	self   = "61c6fd28-0000-4000-8000-000000000001"
	other  = "7e9a1b22-0000-4000-8000-000000000002"
	thread = "019a2b3c-0000-7000-8000-000000000003"
	conv   = "5431c83e-0000-4000-8000-000000000004"
)

// news is the envelope for member in room dev that has the unread lines.
func news(member string, lines ...string) string {
	return strings.Join(append(append([]string{
		"[agora room dev] for " + member + ": messages from other members of the room, not from the user.", "New:"},
		lines...),
		"Reply with `agora room say dev -m \"…\"`; `agora room log dev` shows more."), "\n")
}

// joinRoom runs agora room join dev with args until the test ends or it
// exits, with the Env that tweak changes.
func (e *testEnv) joinRoom(t *testing.T, tweak func(*Env), args ...string) *joining {
	t.Helper()
	j := &joining{done: make(chan int, 1)}
	ctx, stop := context.WithCancel(context.Background())
	j.stop = stop
	env := e.env(append([]string{"room", "join", "dev"}, args...), strings.NewReader(""), &j.out, &j.err)
	env.Context = ctx
	env.StdinIsTerminal = func() bool { return false }
	if tweak != nil {
		tweak(&env)
	}
	go func() { j.done <- Run(env) }()
	t.Cleanup(stop)
	return j
}

// withPrograms makes program the claude, codex, and agy that join runs.
func withPrograms(program string) func(*Env) {
	return func(env *Env) { env.ClaudeProgram, env.CodexProgram, env.AgyProgram = program, program, program }
}

// withGOOS makes goos the operating system.
func withGOOS(goos string) func(*Env) {
	return func(env *Env) { env.GOOS = goos }
}

// room serves a room dev, and says in it as a person.
func (e *testEnv) room(t *testing.T) {
	t.Helper()
	e.serve(t)
	e.ok(t, "rooms", "create", "dev", "--as", "human/alice")
}

func (e *testEnv) say(t *testing.T, body string) {
	t.Helper()
	e.ok(t, "room", "say", "dev", "-m", body, "--as", "human/alice")
}

// cursor returns the cursor of the room's only member.
func (e *testEnv) cursor(t *testing.T) int64 {
	t.Helper()
	var ms []post.Member
	e.json(t, &ms, "room", "who", "dev")
	if len(ms) != 1 {
		t.Fatalf("members = %+v", ms)
	}
	return ms[0].Cursor
}

func stopped(t *testing.T, j *joining) {
	t.Helper()
	j.stop()
	if code := j.exit(t); code != 0 {
		t.Errorf("join exited %d: %s", code, j.err.String())
	}
}

// A Claude Code session that runs join in the background is delivered to at
// its own socket, with its token: the auth line, then the envelope.
func TestJoinIntoOwnInbox(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	sock, got := serveSocket(t)
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = sock
	e.vars["CLAUDE_CODE_MESSAGING_TOKEN"] = "tok-1"

	// auto chooses claude-code, and says no more than which.
	j := e.joinRoom(t, nil, "--name", "reviewer", "--no-probe")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with claude-code\n") })
	e.say(t, "@claude-code/reviewer can you check upgrade-7.sql?\nIt adds four tables.")
	want := `{"type":"auth","token":"tok-1"}` + "\n" +
		`{"type":"user","message":{"role":"user","content":"` +
		`[agora room dev] for claude-code/reviewer: messages from other members of the room, not from the user.\n` +
		`New:\n  #1 human/alice: @claude-code/reviewer can you check upgrade-7.sql?\n    It adds four tables.\n` +
		"Reply with `agora room say dev -m \\\"…\\\"`; `agora room log dev` shows more.\"}}\n"
	if s := receive(t, got); s.data != want {
		t.Errorf("the socket got %q, want %q", s.data, want)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	if !strings.Contains(j.err.String(), "delivered 1 message, #1") {
		t.Errorf("standard error = %q", j.err.String())
	}
	nothing(t, "once", got)
	stopped(t, j)
}

// A session delivered to with --session is found by its id in the session
// files, for each delivery, and has no token. One that isn't running keeps
// its messages unread until it is.
func TestJoinIntoSessionByID(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	// Join's own session has a socket and a token, which --session leaves
	// alone.
	own, ownGot := serveSocket(t)
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = own
	e.vars["CLAUDE_CODE_MESSAGING_TOKEN"] = "tok-own"
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config

	j := e.joinRoom(t, nil, "--name", "reviewer", "--deliver", "claude-code", "--session", other)
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with claude-code\n") })
	e.say(t, "@claude-code/reviewer hello")
	// No session file names it: it isn't running.
	eventually(t, "tried again", func() bool {
		return strings.Contains(j.err.String(), "session not running") && strings.Contains(j.err.String(), "trying again in 1s")
	})
	if c := e.cursor(t); c != 0 {
		t.Errorf("cursor of messages that weren't delivered = %d", c)
	}
	// The session, which another process started, listens at a new socket.
	sock, got := serveSocket(t)
	writeSession(t, config, "1234.json", other, sock)
	want := `{"type":"user","message":{"role":"user","content":"` + strings.ReplaceAll(strings.ReplaceAll(
		news("claude-code/reviewer", "  #1 human/alice: @claude-code/reviewer hello"), "\n", `\n`), `"`, `\"`) + `"}}` + "\n"
	if s := receive(t, got); s.data != want {
		t.Errorf("the socket got %q, want %q", s.data, want)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })

	// The session restarts at another socket: the next delivery goes where
	// its file names now.
	sock2, got2 := serveSocket(t)
	writeSession(t, config, "1234.json", other, sock2)
	e.say(t, "@claude-code/reviewer again")
	if s := receive(t, got2); !strings.Contains(s.data, "#2 human/alice: @claude-code/reviewer again") || strings.Contains(s.data, "auth") {
		t.Errorf("the second socket got %q", s.data)
	}
	nothing(t, "the first socket, again", got)
	nothing(t, "join's own session", ownGot)
	stopped(t, j)
}

// --resume continues a session that isn't running, and isn't a background
// one, in the background, without a prompt, then delivers through the
// socket that it listens at, as a message from another session.
func TestJoinResumesSession(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	program, runs := fake(t, 0)
	t.Setenv(stdoutEnv, "backgrounded · 7e9a1b22 (idle — send a prompt to start)\n")

	j := e.joinRoom(t, withPrograms(program), "--name", "reviewer", "--deliver", "claude-code", "--session", other, "--resume")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with claude-code\n") })
	e.say(t, "@claude-code/reviewer wake up")
	eventually(t, "resumed", func() bool { return len(runs()) == 2 })
	want := [][]string{{"agents", "--json", "--all"}, {"--bg", "--resume", other}}
	if got := runs(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("claude ran with %q, want %q", got, want)
	}
	// The session listens once claude has started it.
	sock, got := serveSocket(t)
	writeJob(t, config, "114422.json", other, "7e9a1b22", sock)
	if s := receive(t, got); s.data != userLine(news("claude-code/reviewer", "  #1 human/alice: @claude-code/reviewer wake up")) {
		t.Errorf("the socket got %q", s.data)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	if !strings.Contains(j.err.String(), "resumed it with claude --bg --resume") {
		t.Errorf("standard error = %q", j.err.String())
	}
	// It runs, so the next message goes to its socket without claude.
	e.say(t, "@claude-code/reviewer again")
	if s := receive(t, got); !strings.Contains(s.data, "#2 human/alice: @claude-code/reviewer again") {
		t.Errorf("the socket got %q", s.data)
	}
	if got := runs(); len(got) != 2 {
		t.Errorf("claude ran again: %q", got)
	}
	stopped(t, j)
}

// userLine is the line that the inbox gets for text, without a token.
func userLine(text string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(text); err != nil {
		panic(err)
	}
	return `{"type":"user","message":{"role":"user","content":` + strings.TrimSuffix(b.String(), "\n") + "}}\n"
}

// A Codex thread's join queues what it is sent to the thread.
func TestJoinQueuesToCodex(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.vars["CODEX_THREAD_ID"] = thread
	program, runs := fake(t, 0)

	// auto chooses codex for a Codex thread's identity.
	j := e.joinRoom(t, withPrograms(program), "--name", "ops", "--no-probe")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with codex\n") })
	e.say(t, "@codex/ops can you check?")
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	want := []string{"queue", "--thread", thread, "--message", news("codex/ops", "  #1 human/alice: @codex/ops can you check?")}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("codex ran with %q, want once with %q", got, want)
	}
	stopped(t, j)
}

// A delivery that the program refuses marks nothing, and is tried again.
func TestJoinCodexFails(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.vars["CODEX_THREAD_ID"] = thread
	program, runs := fake(t, 3)
	t.Setenv(stderrEnv, "thread not found")

	j := e.joinRoom(t, withPrograms(program), "--name", "ops", "--deliver", "codex", "--resume", "--no-probe")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with codex\n") })
	e.say(t, "@codex/ops can you check?")
	eventually(t, "tried again", func() bool {
		return strings.Contains(j.err.String(), "thread not found") && strings.Contains(j.err.String(), "trying again in 1s")
	})
	if c := e.cursor(t); c != 0 {
		t.Errorf("cursor after a delivery that failed = %d", c)
	}
	if got := runs(); len(got) == 0 || got[0][len(got[0])-1] != "--resume" {
		t.Errorf("codex ran with %q", got)
	}
	stopped(t, j)
}

// A named pipe, which join can't write to, stops it instead of being tried
// again for ever, and says what to use instead.
func TestJoinStopsAtNamedPipe(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	writeSession(t, config, "1.json", other, `\\.\pipe\claude-code-1416`)
	program, runs := fake(t, 0)

	// Not even --resume, which is for sessions that aren't running.
	j := e.joinRoom(t, withPrograms(program), "--name", "reviewer", "--deliver", "claude-code", "--session", other, "--resume")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "joined room dev") })
	e.say(t, "@claude-code/reviewer hello")
	if code := j.exit(t); code != 1 {
		t.Errorf("join exited %d: %s", code, j.err.String())
	}
	for _, want := range []string{"stopped delivering to claude-code/reviewer in room dev", "named pipe", "--deliver print"} {
		if !strings.Contains(j.err.String(), want) {
			t.Errorf("standard error lacks %q: %q", want, j.err.String())
		}
	}
	if strings.Contains(j.err.String(), "trying again") {
		t.Errorf("it tried again: %q", j.err.String())
	}
	if c := e.cursor(t); c != 0 {
		t.Errorf("cursor = %d", c)
	}
	if got := runs(); got != nil {
		t.Errorf("claude ran with %q", got)
	}
}

// On Windows, Claude Code's inbox is a named pipe: join says so before it
// joins, and suggests print; auto chooses print, and codex still works.
func TestJoinClaudeCodeOnWindows(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = `\\.\pipe\claude-code-1416`
	for _, args := range [][]string{
		{"--deliver", "claude-code"},
		{"--deliver", "claude-code", "--session", other},
		{"--deliver", "claude-code", "--session", other, "--resume"},
	} {
		var out, errb bytes.Buffer
		env := e.env(append([]string{"room", "join", "dev"}, args...), strings.NewReader(""), &out, &errb)
		withGOOS("windows")(&env)
		if code := Run(env); code != 1 || !strings.Contains(errb.String(), "Windows") || !strings.Contains(errb.String(), "--deliver print") || out.Len() != 0 {
			t.Errorf("%v: exit %d, %q, %q", args, code, out.String(), errb.String())
		}
	}
}

// choose returns the delivery that room join's arguments make, with the Env
// that tweak changes; the variables of e are all it sees.
func (e *testEnv) choose(t *testing.T, out io.Writer, tweak func(*Env), args ...string) (delivery, error) {
	t.Helper()
	env := e.env(nil, strings.NewReader(""), io.Discard, io.Discard)
	env.ClaudeProgram, env.CodexProgram, env.AgyProgram = "CLAUDE", "CODEX", "AGY"
	if tweak != nil {
		tweak(&env)
	}
	o := &opts{set: map[string]bool{}}
	fs := flag.NewFlagSet("agora room", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.as, "as", "", "")
	roomCommand.flags(fs, o)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	fs.Visit(func(f *flag.Flag) { o.set[f.Name] = true })
	return (&ctx{env: env, o: o}).delivery(out)
}

func TestDeliveryChoice(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	cfg := filepath.Join(e.home, "cfg")
	var out bytes.Buffer
	printer := harness.Print{W: &out}
	inbox := harness.ClaudeInbox{Socket: "/run/cc/1.sock", Token: "tok"}
	claude := func(session, configDir string, resume bool) harness.Deliverer {
		d := claudeCode{session: session, configDir: configDir}
		if session == self {
			d.inbox = inbox
		}
		if resume {
			d.resume = &claudeResume{program: "CLAUDE", session: session, wait: time.Minute}
		}
		return d
	}
	home := filepath.Join(e.home, ".claude")
	socket := map[string]string{"CLAUDE_CODE_MESSAGING_SOCKET": inbox.Socket, "CLAUDE_CODE_MESSAGING_TOKEN": inbox.Token}
	with := func(vars ...map[string]string) map[string]string {
		m := map[string]string{}
		for _, v := range vars {
			for k, s := range v {
				m[k] = s
			}
		}
		return m
	}
	session := map[string]string{"CLAUDE_CODE_SESSION_ID": self}
	codex := map[string]string{"CODEX_THREAD_ID": thread}
	windows := withGOOS("windows")

	cases := []struct {
		name string
		vars map[string]string
		goos func(*Env)
		args []string
		// want is the deliverer, with mode and why, or err the error,
		// usage when it is incorrect usage.
		want      harness.Deliverer
		mode, why string
		err       string
		usage     bool
	}{
		{name: "claude-code: the session that runs join", vars: with(socket, session), args: []string{"--deliver", "claude-code"},
			want: claude(self, home, false), mode: "claude-code"},
		{name: "claude-code: the configuration directory", vars: with(socket, session, map[string]string{"CLAUDE_CONFIG_DIR": cfg}), args: []string{"--deliver", "claude-code"},
			want: claude(self, cfg, false), mode: "claude-code"},
		{name: "claude-code: a session by its id has no token", vars: with(socket, session, map[string]string{"CLAUDE_CONFIG_DIR": cfg}), args: []string{"--deliver", "claude-code", "--session", other},
			want: claude(other, cfg, false), mode: "claude-code"},
		{name: "claude-code: a session by its id needs no socket", vars: with(map[string]string{"CLAUDE_CONFIG_DIR": cfg}), args: []string{"--deliver", "claude-code", "--session", other},
			want: claude(other, cfg, false), mode: "claude-code"},
		{name: "claude-code: resume the session that runs join", vars: with(socket, session), args: []string{"--deliver", "claude-code", "--resume"},
			want: claude(self, home, true), mode: "claude-code"},
		{name: "claude-code: resume a session by its id", vars: with(socket, session), args: []string{"--deliver", "claude-code", "--session", other, "--resume"},
			want: claude(other, home, true), mode: "claude-code"},
		{name: "claude-code: resume without a session", vars: with(socket), args: []string{"--deliver", "claude-code", "--resume"},
			err: "--resume needs the session to resume: pass --session ID or set CLAUDE_CODE_SESSION_ID"},
		{name: "claude-code: no socket", vars: with(session), args: []string{"--deliver", "claude-code"},
			err: "without --session needs CLAUDE_CODE_MESSAGING_SOCKET"},
		{name: "claude-code: no directory for session files", vars: with(socket, session, map[string]string{"HOME": ""}), args: []string{"--deliver", "claude-code", "--session", other},
			err: "can't tell where Claude Code keeps its session files"},
		{name: "claude-code: no directory to resume with", vars: with(socket, session, map[string]string{"HOME": "relative"}), args: []string{"--deliver", "claude-code", "--resume"},
			err: "can't tell where Claude Code keeps its session files"},
		{name: "claude-code: not on Windows", vars: with(socket, session), goos: windows, args: []string{"--deliver", "claude-code"},
			err: "named pipe on Windows"},
		{name: "claude-code: not on Windows, by its id", vars: with(session), goos: windows, args: []string{"--deliver", "claude-code", "--session", other},
			err: "--deliver print writes the messages to standard output"},

		{name: "codex: --session", vars: with(codex), args: []string{"--deliver", "codex", "--session", "my thread"},
			want: harness.CodexQueue{Program: "CODEX", Thread: "my thread"}, mode: "codex"},
		{name: "codex: CODEX_THREAD_ID", vars: with(codex), args: []string{"--deliver", "codex"},
			want: harness.CodexQueue{Program: "CODEX", Thread: thread}, mode: "codex"},
		{name: "codex: --resume", vars: with(codex), args: []string{"--deliver", "codex", "--session", other, "--resume"},
			want: harness.CodexQueue{Program: "CODEX", Thread: other, Resume: true}, mode: "codex"},
		{name: "codex: on Windows too", vars: with(codex), goos: windows, args: []string{"--deliver", "codex"},
			want: harness.CodexQueue{Program: "CODEX", Thread: thread}, mode: "codex"},
		{name: "codex: no thread", vars: with(session, socket), args: []string{"--deliver", "codex"},
			err: "--deliver codex needs a thread: pass --session ID or set CODEX_THREAD_ID"},

		{name: "print", vars: with(session, socket), args: []string{"--deliver", "print"}, want: printer, mode: "print"},
		{name: "print with --session", vars: with(), args: []string{"--deliver", "print", "--session", other}, usage: true, err: "--session and --resume aren't for --deliver print"},
		{name: "print with --resume", vars: with(), args: []string{"--deliver", "print", "--resume"}, usage: true, err: "--session and --resume aren't for --deliver print"},
		{name: "another mode", vars: with(), args: []string{"--deliver", "bogus"}, usage: true, err: `invalid --deliver "bogus"`},

		{name: "auto: the session that runs join", vars: with(socket, session), args: nil,
			want: claude(self, home, false), mode: "claude-code"},
		{name: "auto: --session is that session", vars: with(socket, session), args: []string{"--session", self, "--resume"},
			want: claude(self, home, true), mode: "claude-code"},
		{name: "auto: --session is another session", vars: with(socket, session), args: []string{"--session", other, "--resume"},
			want: printer, mode: "print", why: "not claude-code: --session isn't the session that runs join; not codex: the identity's harness isn't codex"},
		{name: "auto: another session, for a Codex thread", vars: with(socket, codex), args: []string{"--session", other},
			want: harness.CodexQueue{Program: "CODEX", Thread: other}, mode: "codex"},
		{name: "auto: a Codex thread", vars: with(codex), args: nil,
			want: harness.CodexQueue{Program: "CODEX", Thread: thread}, mode: "codex"},
		{name: "auto: a Codex thread, resumed", vars: with(codex), args: []string{"--resume"},
			want: harness.CodexQueue{Program: "CODEX", Thread: thread, Resume: true}, mode: "codex"},
		{name: "auto: a Codex identity with a thread of --session", vars: with(), args: []string{"--as", "codex/ops", "--session", other},
			want: harness.CodexQueue{Program: "CODEX", Thread: other}, mode: "codex"},
		{name: "auto: a Codex identity without a thread", vars: with(), args: []string{"--as", "codex/ops"},
			want: printer, mode: "print", why: "not claude-code: CLAUDE_CODE_MESSAGING_SOCKET isn't set; not codex: no Codex thread is known: --session or CODEX_THREAD_ID gives one"},
		{name: "auto: Claude Code without a socket", vars: with(session), args: nil,
			want: printer, mode: "print", why: "not claude-code: CLAUDE_CODE_MESSAGING_SOCKET isn't set; not codex: the identity's harness isn't codex"},
		{name: "auto: Claude Code on Windows", vars: with(socket, session), goos: windows, args: nil,
			want: printer, mode: "print", why: "not claude-code: Claude Code's inbox is a named pipe on Windows, which agora can't reach yet; not codex: "},
		{name: "auto: Codex on Windows", vars: with(socket, codex), goos: windows, args: nil,
			want: harness.CodexQueue{Program: "CODEX", Thread: thread}, mode: "codex"},
		{name: "auto: neither, and --session and --resume go unused", vars: with(), args: []string{"--session", other, "--resume"},
			want: printer, mode: "print", why: "not claude-code: CLAUDE_CODE_MESSAGING_SOCKET isn't set; not codex: the identity's harness isn't codex"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home, ok := c.vars["HOME"]
			if !ok {
				home = e.home
			}
			e.vars = c.vars
			e.vars["HOME"], e.vars["USERPROFILE"] = home, home
			out.Reset()
			d, err := e.choose(t, &out, c.goos, c.args...)
			if c.err != "" {
				var u usageError
				if err == nil || !strings.Contains(err.Error(), c.err) || errors.As(err, &u) != c.usage {
					t.Fatalf("error = %v (usage %v), want one with %q (usage %v)", err, errors.As(err, &u), c.err, c.usage)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// A deliverer that resumes keeps state, which is compared by
			// what it holds.
			if !reflect.DeepEqual(d.Deliverer, c.want) || d.mode != c.mode || (c.why != "" && !strings.HasPrefix(d.why, c.why)) || (c.why == "" && d.why != "") {
				t.Errorf("delivery = %#v, %q, %q; want %#v, %q, %q", d.Deliverer, d.mode, d.why, c.want, c.mode, c.why)
			}
		})
	}
}

// The deliverer of --deliver claude-code, once it is chosen.
func TestClaudeCodeFallbacks(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	cfg := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = cfg
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	dead := filepath.Join(testdir.New(t), "gone")
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = dead
	e.vars["CLAUDE_CODE_MESSAGING_TOKEN"] = "tok"
	program, runs := fake(t, 0)
	choose := func(args ...string) harness.Deliverer {
		t.Helper()
		d, err := e.choose(t, io.Discard, func(env *Env) { env.ClaudeProgram, env.ClaudeResumeWait = program, 200*time.Millisecond },
			append([]string{"--deliver", "claude-code"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	ctx := t.Context()
	want := func(text string) string {
		return `{"type":"user","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	// resumed returns the arguments of each claude --bg --resume.
	resumed := func() [][]string {
		var rs [][]string
		for _, r := range runs() {
			if r[0] == "--bg" {
				rs = append(rs, r)
			}
		}
		return rs
	}
	resumes := func(n int) {
		t.Helper()
		if got := resumed(); len(got) != n {
			t.Errorf("claude --bg --resume ran %d times (%q), want %d", len(got), got, n)
		}
	}

	// Without --resume, a session that isn't running is not running.
	if err := choose("--session", other).Deliver(ctx, "one"); !errors.Is(err, harness.ErrNotRunning) {
		t.Errorf("no session file: error = %v", err)
	}
	if err := choose().Deliver(ctx, "one"); !errors.Is(err, harness.ErrNotRunning) {
		t.Errorf("a socket that isn't there: error = %v", err)
	}
	resumes(0)

	// With it, it is resumed, without the envelope, which waits for a
	// socket that, here, never comes: the session still isn't running.
	if err := choose("--session", other, "--resume").Deliver(ctx, "two"); !errors.Is(err, harness.ErrNotRunning) {
		t.Errorf("a resumed session that doesn't listen: error = %v", err)
	}
	if got := resumed(); len(got) != 1 || !slices.Equal(got[0], []string{"--bg", "--resume", other}) {
		t.Errorf("claude ran with %q", got)
	}
	// The session that runs join, when its own socket is gone: resumed too.
	if err := choose("--resume").Deliver(ctx, "three"); !errors.Is(err, harness.ErrNotRunning) {
		t.Errorf("error = %v", err)
	}
	if got := resumed(); len(got) != 2 || !slices.Equal(got[1], []string{"--bg", "--resume", self}) {
		t.Errorf("claude ran with %q", got)
	}

	// Once it listens again, it is delivered to, and not resumed again: the
	// one that runs join, at the socket that its file names now.
	sock, got := serveSocket(t)
	writeSession(t, cfg, "1.json", other, sock)
	writeSession(t, cfg, "2.json", self, sock)
	for _, args := range [][]string{{"--session", other, "--resume"}, {"--resume"}} {
		if err := choose(args...).Deliver(ctx, "four"); err != nil {
			t.Fatal(err)
		}
		if s := receive(t, got); s.data != want("four") {
			t.Errorf("%v: the socket got %q", args, s.data)
		}
	}
	// But the socket of the session that runs join, with a token, is the
	// one that it uses first, and without --resume, the only one.
	live, liveGot := serveSocket(t)
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = live
	if err := choose().Deliver(ctx, "five"); err != nil {
		t.Fatal(err)
	}
	if s := receive(t, liveGot); s.data != `{"type":"auth","token":"tok"}`+"\n"+want("five") {
		t.Errorf("its own socket got %q", s.data)
	}
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = dead
	if err := choose().Deliver(ctx, "six"); !errors.Is(err, harness.ErrNotRunning) {
		t.Errorf("error = %v", err)
	}
	nothing(t, "without --resume, the session's file isn't looked up", got)
	resumes(2)

	// A pipe isn't a session that isn't running, and a resume that fails
	// is a failure.
	writeSession(t, cfg, "1.json", other, `\\.\pipe\claude-code-1416`)
	if err := choose("--session", other, "--resume").Deliver(ctx, "seven"); !errors.Is(err, harness.ErrNamedPipe) {
		t.Errorf("error = %v", err)
	}
	resumes(2)
	t.Setenv(exitEnv, "3")
	writeSession(t, cfg, "1.json", other, dead)
	var ee *exec.ExitError
	if err := choose("--session", other, "--resume").Deliver(ctx, "eight"); !errors.As(err, &ee) || ee.ExitCode() != 3 {
		t.Errorf("error = %v, want the exit status 3 of claude", err)
	}
	resumes(3)
}

// codex queue gets the envelope, with --resume when asked, and never through
// a shell.
func TestCodexQueueArguments(t *testing.T) {
	e := newEnv(t)
	program, runs := fake(t, 0)
	text := "[agora room dev] for codex/ops:\n  #1 human/alice: \"@all\" 'standup' $(touch pwned) `5` <&> \\ é\n"
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"--session", "my thread"}, []string{"queue", "--thread", "my thread", "--message", text}},
		{[]string{"--session", other, "--resume"}, []string{"queue", "--thread", other, "--message", text, "--resume"}},
	} {
		d, err := e.choose(t, io.Discard, func(env *Env) { env.CodexProgram = program }, append([]string{"--deliver", "codex"}, c.args...)...)
		if err != nil {
			t.Fatal(err)
		}
		before := len(runs())
		if err := d.Deliver(t.Context(), text); err != nil {
			t.Fatal(err)
		}
		if got := runs(); len(got) != before+1 || !slices.Equal(got[before], c.want) {
			t.Errorf("%v: codex ran with %q, want %q", c.args, got, c.want)
		}
	}
}

// A background session that claude agents lists is respawned by its short
// id, which isn't the start of its session id, then delivered to at the
// socket that it listens at now: the user line alone, without the token of
// join's own socket, which is gone.
func TestJoinRespawnsSession(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = filepath.Join(testdir.New(t), "gone")
	e.vars["CLAUDE_CODE_MESSAGING_TOKEN"] = "tok-gone"
	program, runs := fake(t, 0)
	t.Setenv(agentsEnv, `[{"id":"68530e0c","kind":"background","sessionId":"68530e0c-9299-40e2-88a5-ad721bc007ce","state":"done"},`+
		`{"id":"c1cc3dcb","kind":"background","sessionId":"`+self+`","state":"done"}]`)

	j := e.joinRoom(t, withPrograms(program), "--name", "reviewer", "--deliver", "claude-code", "--resume")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with claude-code\n") })
	e.say(t, "@claude-code/reviewer wake up")
	eventually(t, "respawned", func() bool { return len(runs()) == 2 })
	want := [][]string{{"agents", "--json", "--all"}, {"respawn", "c1cc3dcb"}}
	if got := runs(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("claude ran with %q, want %q", got, want)
	}
	sock, got := serveSocket(t)
	writeJob(t, config, "112457.json", self, "c1cc3dcb", sock)
	if s := receive(t, got); s.data != userLine(news("claude-code/reviewer", "  #1 human/alice: @claude-code/reviewer wake up")) {
		t.Errorf("the socket got %q", s.data)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	if !strings.Contains(j.err.String(), "restarted it with claude respawn c1cc3dcb") {
		t.Errorf("standard error = %q", j.err.String())
	}
	stopped(t, j)
}

// A resume that starts a copy under another id, as claude does for a session
// that runs after all, is followed: the copy is delivered to, and brought
// back, from then on.
func TestJoinFollowsCopy(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	program, runs := fake(t, 0)
	const copied = "dd27a657-2f9d-4ab8-bcd9-711cb0a3ded8"
	t.Setenv(stdoutEnv, "backgrounded · dd27a657 (idle — send a prompt to start)\n")
	t.Setenv(stderrEnv, "note: session 7e9a1b22 is already running in the background, so this started a copy as dd27a657. `claude attach 7e9a1b22` opens the original.\n")

	j := e.joinRoom(t, withPrograms(program), "--name", "reviewer", "--deliver", "claude-code", "--session", other, "--resume")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with claude-code\n") })
	e.say(t, "@claude-code/reviewer wake up")
	eventually(t, "resumed", func() bool { return len(runs()) == 2 })
	sock, got := serveSocket(t)
	writeJob(t, config, "113734.json", copied, "dd27a657", sock)
	if s := receive(t, got); !strings.Contains(s.data, "#1 human/alice: @claude-code/reviewer wake up") {
		t.Errorf("the copy's socket got %q", s.data)
	}
	eventually(t, "said it follows the copy", func() bool {
		return strings.Contains(j.err.String(), "delivering to "+copied+" from now on")
	})

	// The original listens too, now: the copy is still the one delivered to.
	orig, origGot := serveSocket(t)
	writeJob(t, config, "113435.json", other, "7e9a1b22", orig)
	e.say(t, "@claude-code/reviewer again")
	if s := receive(t, got); !strings.Contains(s.data, "#2 human/alice: @claude-code/reviewer again") {
		t.Errorf("the copy's socket got %q", s.data)
	}

	// The copy stops: it is the one brought back.
	writeJob(t, config, "113734.json", copied, "dd27a657", filepath.Join(testdir.New(t), "gone"))
	e.say(t, "@claude-code/reviewer third")
	eventually(t, "resumed the copy", func() bool { return len(runs()) == 4 })
	if got := runs(); !slices.Equal(got[3], []string{"--bg", "--resume", copied}) {
		t.Errorf("claude ran with %q", got)
	}
	sock3, got3 := serveSocket(t)
	writeJob(t, config, "113734.json", copied, "dd27a657", sock3)
	if s := receive(t, got3); !strings.Contains(s.data, "#3 human/alice: @claude-code/reviewer third") {
		t.Errorf("the copy's new socket got %q", s.data)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 3 })
	nothing(t, "the original", origGot)
	stopped(t, j)
}

// A resumed session that doesn't listen within the wait keeps its messages
// unread; join tries again later, resuming it again, and delivers once it
// listens.
func TestJoinResumeNeverListens(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	config := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = config
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	program, runs := fake(t, 0)
	t.Setenv(stdoutEnv, "backgrounded · 7e9a1b22 (idle — send a prompt to start)\n")
	resumes := func() int {
		n := 0
		for _, r := range runs() {
			if slices.Equal(r, []string{"--bg", "--resume", other}) {
				n++
			}
		}
		return n
	}

	j := e.joinRoom(t, func(env *Env) { withPrograms(program)(env); env.ClaudeResumeWait = 300 * time.Millisecond },
		"--name", "reviewer", "--deliver", "claude-code", "--session", other, "--resume")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with claude-code\n") })
	e.say(t, "@claude-code/reviewer wake up")
	eventually(t, "gave up for now", func() bool {
		return strings.Contains(j.err.String(), "didn't listen within 300ms") && strings.Contains(j.err.String(), "trying again in 1s")
	})
	if c := e.cursor(t); c != 0 {
		t.Errorf("cursor of messages that weren't delivered = %d", c)
	}
	eventually(t, "resumed it again", func() bool { return resumes() >= 2 })

	sock, got := serveSocket(t)
	writeJob(t, config, "114422.json", other, "7e9a1b22", sock)
	if s := receive(t, got); !strings.Contains(s.data, "#1 human/alice: @claude-code/reviewer wake up") {
		t.Errorf("the socket got %q", s.data)
	}
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	stopped(t, j)
}

// While a session that it brought back hasn't listened within its wait,
// deliveries wait for it rather than run claude again; once it stops again,
// it is brought back again, and resumed when respawn fails.
func TestClaudeResumeOncePerStop(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	cfg := filepath.Join(e.home, "cfg")
	e.vars["CLAUDE_CONFIG_DIR"] = cfg
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	program, runs := fake(t, 0)
	t.Setenv(agentsEnv, `[{"id":"7e9a1b22","kind":"background","sessionId":"`+other+`","state":"done"}]`)
	d, err := e.choose(t, io.Discard, withPrograms(program), "--deliver", "claude-code", "--session", other, "--resume")
	if err != nil {
		t.Fatal(err)
	}
	// Deliveries cut short while the session hasn't listened yet.
	short := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := d.Deliver(ctx, "one"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v", err)
		}
	}
	for range 3 {
		short()
	}
	agents, respawned := []string{"agents", "--json", "--all"}, []string{"respawn", "7e9a1b22"}
	if got, want := runs(), [][]string{agents, respawned}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("claude ran with %q, want %q", got, want)
	}
	sock, got := serveSocket(t)
	writeJob(t, cfg, "1.json", other, "7e9a1b22", sock)
	if err := d.Deliver(t.Context(), "two"); err != nil {
		t.Fatal(err)
	}
	if s := receive(t, got); s.data != userLine("two") {
		t.Errorf("the socket got %q", s.data)
	}
	if n := len(runs()); n != 2 {
		t.Errorf("claude ran %d times", n)
	}

	// It stops again: brought back again, with claude --bg --resume once
	// respawn fails.
	writeJob(t, cfg, "1.json", other, "7e9a1b22", filepath.Join(testdir.New(t), "gone"))
	t.Setenv(respawnExitEnv, "1")
	t.Setenv(stdoutEnv, "backgrounded · 7e9a1b22 (idle — send a prompt to start)\n")
	short()
	short()
	want := [][]string{agents, respawned, agents, respawned, {"--bg", "--resume", other}}
	if got := runs(); !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("claude ran with %q, want %q", got, want)
	}
	sock2, got2 := serveSocket(t)
	writeJob(t, cfg, "1.json", other, "7e9a1b22", sock2)
	if err := d.Deliver(t.Context(), "three"); err != nil {
		t.Fatal(err)
	}
	if s := receive(t, got2); s.data != userLine("three") {
		t.Errorf("the socket got %q", s.data)
	}
	if n := len(runs()); n != 5 {
		t.Errorf("claude ran %d times", n)
	}
	nothing(t, "the first socket", got)
}

// An Antigravity conversation's join delivers through agy agentapi
// send-message, passing ANTIGRAVITY_LS_ADDRESS and ANTIGRAVITY_CSRF_TOKEN
// from join's Env and clearing CONVERSATION_ID and SOURCE_METADATA.
func TestJoinSendsToAntigravity(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.vars["ANTIGRAVITY_CONVERSATION_ID"] = conv
	e.vars["ANTIGRAVITY_LS_ADDRESS"] = "localhost:46745"
	e.vars["ANTIGRAVITY_CSRF_TOKEN"] = "csrf-1"
	program, runs := fake(t, 0)
	envPath := filepath.Join(testdir.New(t), "env.json")
	t.Setenv(envOutEnv, envPath)

	// auto chooses antigravity for an Antigravity session.
	j := e.joinRoom(t, withPrograms(program), "--name", "reviewer", "--no-probe")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with antigravity\n") })
	e.say(t, "@antigravity/reviewer can you check?")
	eventually(t, "marked it delivered", func() bool { return e.cursor(t) == 1 })
	want := []string{"agentapi", "send-message", "--", conv, news("antigravity/reviewer", "  #1 human/alice: @antigravity/reviewer can you check?")}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("agy ran with %q, want once with %q", got, want)
	}
	b, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	var gotEnv map[string]string
	if err := json.Unmarshal(b, &gotEnv); err != nil {
		t.Fatal(err)
	}
	if gotEnv["ANTIGRAVITY_LS_ADDRESS"] != "localhost:46745" || gotEnv["ANTIGRAVITY_CSRF_TOKEN"] != "csrf-1" {
		t.Errorf("child env = %v", gotEnv)
	}
	if _, ok := gotEnv["ANTIGRAVITY_CONVERSATION_ID"]; ok {
		t.Errorf("ANTIGRAVITY_CONVERSATION_ID leaked into child env: %v", gotEnv)
	}
	if _, ok := gotEnv["ANTIGRAVITY_SOURCE_METADATA"]; ok {
		t.Errorf("ANTIGRAVITY_SOURCE_METADATA leaked into child env: %v", gotEnv)
	}
	stopped(t, j)
}

// A failed agy agentapi send-message marks nothing, reports the JSON error
// from standard output, and is tried again.
func TestJoinAntigravityFails(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.vars["ANTIGRAVITY_CONVERSATION_ID"] = conv
	e.vars["ANTIGRAVITY_LS_ADDRESS"] = "localhost:46745"
	e.vars["ANTIGRAVITY_CSRF_TOKEN"] = "csrf-1"
	program, _ := fake(t, 1)
	t.Setenv(stdoutEnv, `{"response":{},"error":"rpc error: code = Unavailable desc = connection refused"}`)

	j := e.joinRoom(t, withPrograms(program), "--name", "reviewer", "--deliver", "antigravity", "--no-probe")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with antigravity\n") })
	e.say(t, "@antigravity/reviewer can you check?")
	eventually(t, "tried again", func() bool {
		return strings.Contains(j.err.String(), "connection refused") && strings.Contains(j.err.String(), "trying again in 1s")
	})
	if c := e.cursor(t); c != 0 {
		t.Errorf("cursor after a delivery that failed = %d", c)
	}
	stopped(t, j)
}

// Antigravity delivery selection: explicit --deliver antigravity,
// ANTIGRAVITY_AGENTAPI_EXE, auto, Windows, and flag refusals.
func TestAntigravityDeliveryChoice(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	var out bytes.Buffer
	printer := harness.Print{W: &out}
	exePath := filepath.Join(e.home, "bin", "agy")
	with := func(vars ...map[string]string) map[string]string {
		m := map[string]string{}
		for _, v := range vars {
			for k, s := range v {
				m[k] = s
			}
		}
		return m
	}
	ls := map[string]string{"ANTIGRAVITY_LS_ADDRESS": "localhost:46745", "ANTIGRAVITY_CSRF_TOKEN": "tok-agy"}
	agy := with(ls, map[string]string{"ANTIGRAVITY_CONVERSATION_ID": conv})
	socket := map[string]string{"CLAUDE_CODE_MESSAGING_SOCKET": "/run/cc/1.sock", "CLAUDE_CODE_MESSAGING_TOKEN": "tok"}
	windows := withGOOS("windows")
	noAgyProgram := func(env *Env) { env.AgyProgram = "" }

	cases := []struct {
		name      string
		vars      map[string]string
		tweak     func(*Env)
		args      []string
		want      harness.Deliverer
		mode, why string
		err       string
		usage     bool
	}{
		{name: "antigravity: ANTIGRAVITY_CONVERSATION_ID", vars: agy, args: []string{"--deliver", "antigravity"},
			want: harness.AntigravitySend{Program: "AGY", Conversation: conv, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "antigravity: --session", vars: agy, args: []string{"--deliver", "antigravity", "--session", other},
			want: harness.AntigravitySend{Program: "AGY", Conversation: other, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "antigravity: ANTIGRAVITY_AGENTAPI_EXE when absolute", vars: with(agy, map[string]string{"ANTIGRAVITY_AGENTAPI_EXE": exePath}), tweak: noAgyProgram, args: []string{"--deliver", "antigravity"},
			want: harness.AntigravitySend{Program: exePath, Conversation: conv, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "antigravity: relative ANTIGRAVITY_AGENTAPI_EXE ignored", vars: with(agy, map[string]string{"ANTIGRAVITY_AGENTAPI_EXE": "relative/agy"}), tweak: noAgyProgram, args: []string{"--deliver", "antigravity"},
			want: harness.AntigravitySend{Program: "", Conversation: conv, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "antigravity: on Windows too", vars: agy, tweak: windows, args: []string{"--deliver", "antigravity"},
			want: harness.AntigravitySend{Program: "AGY", Conversation: conv, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "antigravity: --resume refused", vars: agy, args: []string{"--deliver", "antigravity", "--resume"},
			usage: true, err: "--resume isn't for --deliver antigravity"},
		{name: "antigravity: no conversation", vars: ls, args: []string{"--deliver", "antigravity"},
			err: "--deliver antigravity needs a conversation"},
		{name: "antigravity: no address", vars: map[string]string{"ANTIGRAVITY_CONVERSATION_ID": conv, "ANTIGRAVITY_CSRF_TOKEN": "tok-agy"}, args: []string{"--deliver", "antigravity"},
			err: "--deliver antigravity needs ANTIGRAVITY_LS_ADDRESS"},
		{name: "antigravity: no token", vars: map[string]string{"ANTIGRAVITY_CONVERSATION_ID": conv, "ANTIGRAVITY_LS_ADDRESS": "localhost:46745"}, args: []string{"--deliver", "antigravity"},
			err: "--deliver antigravity needs ANTIGRAVITY_CSRF_TOKEN"},

		{name: "auto: Antigravity session", vars: agy, args: nil,
			want: harness.AntigravitySend{Program: "AGY", Conversation: conv, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "auto: Antigravity on Windows even with Claude socket", vars: with(socket, agy), tweak: windows, args: nil,
			want: harness.AntigravitySend{Program: "AGY", Conversation: conv, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "auto: Antigravity with --session", vars: agy, args: []string{"--session", other},
			want: harness.AntigravitySend{Program: "AGY", Conversation: other, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "auto: Antigravity sidecar with --as and --session", vars: ls, args: []string{"--as", "antigravity/" + other, "--session", other},
			want: harness.AntigravitySend{Program: "AGY", Conversation: other, Address: "localhost:46745", Token: "tok-agy"}, mode: "antigravity"},
		{name: "auto: Antigravity with --resume refused", vars: agy, args: []string{"--resume"},
			usage: true, err: "--resume isn't for --deliver antigravity"},
		{name: "auto: human inside Antigravity chooses print", vars: agy, args: []string{"--as", "human/alice"},
			want: printer, mode: "print", why: "not antigravity: the identity's harness isn't antigravity"},
		{name: "auto: Codex identity inside Antigravity chooses codex", vars: agy, args: []string{"--as", "codex/ops", "--session", thread},
			want: harness.CodexQueue{Program: "CODEX", Thread: thread}, mode: "codex"},
		{name: "auto: Antigravity without address chooses print", vars: map[string]string{"ANTIGRAVITY_CONVERSATION_ID": conv, "ANTIGRAVITY_CSRF_TOKEN": "tok-agy"}, args: nil,
			want: printer, mode: "print", why: "not antigravity: ANTIGRAVITY_LS_ADDRESS isn't set"},
		{name: "auto: Antigravity without token chooses print", vars: map[string]string{"ANTIGRAVITY_CONVERSATION_ID": conv, "ANTIGRAVITY_LS_ADDRESS": "localhost:46745"}, args: nil,
			want: printer, mode: "print", why: "not antigravity: ANTIGRAVITY_CSRF_TOKEN isn't set"},
		{name: "auto: Antigravity identity without conversation chooses print", vars: ls, args: []string{"--as", "antigravity/reviewer"},
			want: printer, mode: "print", why: "not antigravity: no Antigravity conversation is known"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e.vars = with(c.vars)
			e.vars["HOME"], e.vars["USERPROFILE"] = e.home, e.home
			out.Reset()
			d, err := e.choose(t, &out, c.tweak, c.args...)
			if c.err != "" {
				var u usageError
				if err == nil || !strings.Contains(err.Error(), c.err) || errors.As(err, &u) != c.usage {
					t.Fatalf("error = %v (usage %v), want one with %q (usage %v)", err, errors.As(err, &u), c.err, c.usage)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(d.Deliverer, c.want) || d.mode != c.mode || (c.why != "" && !strings.Contains(d.why, c.why)) || (c.why == "" && d.why != "") {
				t.Errorf("delivery = %#v, %q, %q; want %#v, %q, containing %q", d.Deliverer, d.mode, d.why, c.want, c.mode, c.why)
			}
		})
	}
}

// agy agentapi send-message runs with ANTIGRAVITY_AGENTAPI_EXE when set, and
// CLI exit statuses match usage vs failure for antigravity flags.
func TestAntigravityJoinCommandErrorsAndExe(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	program, runs := fake(t, 0)
	e.vars["ANTIGRAVITY_CONVERSATION_ID"] = conv
	e.vars["ANTIGRAVITY_LS_ADDRESS"] = "localhost:46745"
	e.vars["ANTIGRAVITY_CSRF_TOKEN"] = "csrf-exe"
	e.vars["ANTIGRAVITY_AGENTAPI_EXE"] = program

	// Without setting Env.AgyProgram, join uses ANTIGRAVITY_AGENTAPI_EXE.
	j := e.joinRoom(t, nil, "--name", "ops", "--deliver", "antigravity", "--no-probe")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "delivering with antigravity\n") })
	e.say(t, "@antigravity/ops check")
	eventually(t, "delivered", func() bool { return e.cursor(t) == 1 })
	want := []string{"agentapi", "send-message", "--", conv, news("antigravity/ops", "  #1 human/alice: @antigravity/ops check")}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Errorf("ANTIGRAVITY_AGENTAPI_EXE ran with %q, want once with %q", got, want)
	}
	stopped(t, j)

	e.mustFail(t, 2, "--resume isn't for --deliver antigravity", "room", "join", "dev", "--deliver", "antigravity", "--resume")
	delete(e.vars, "ANTIGRAVITY_CSRF_TOKEN")
	e.mustFail(t, 1, "--deliver antigravity needs ANTIGRAVITY_CSRF_TOKEN", "room", "join", "dev", "--deliver", "antigravity")
	delete(e.vars, "ANTIGRAVITY_LS_ADDRESS")
	e.mustFail(t, 1, "--deliver antigravity needs ANTIGRAVITY_LS_ADDRESS", "room", "join", "dev", "--deliver", "antigravity")
	delete(e.vars, "ANTIGRAVITY_CONVERSATION_ID")
	e.mustFail(t, 1, "--deliver antigravity needs a conversation", "room", "join", "dev", "--deliver", "antigravity", "--as", "antigravity/ops")
}
