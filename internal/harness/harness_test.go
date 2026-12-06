package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/testdir"
)

// The test binary doubles as the fake claude and codex that the program
// deliverers run, so that the tests need no shell and no other executable,
// and run alike on Linux, macOS, and Windows. A run with fakeEnv set is the
// fake: it records its arguments in the file that argsEnv names, writes
// stdoutEnv to its standard output and stderrEnv to its standard error, and
// exits with the status of exitEnv.
// holdEnv makes it start a process that holds its standard output and error
// for a few seconds after it exits, and blockEnv makes it wait until it is killed.
const (
	fakeEnv   = "AGORA_HARNESS_FAKE"
	argsEnv   = "AGORA_HARNESS_ARGS"
	envOutEnv = "AGORA_HARNESS_ENV"
	stdoutEnv = "AGORA_HARNESS_STDOUT"
	stderrEnv = "AGORA_HARNESS_STDERR"
	exitEnv   = "AGORA_HARNESS_EXIT"
	holdEnv   = "AGORA_HARNESS_HOLD"
	blockEnv  = "AGORA_HARNESS_BLOCK"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeEnv); mode != "" {
		os.Exit(fakeProgram(mode))
	}
	os.Exit(m.Run())
}

func fakeProgram(mode string) int {
	if mode == "hold" {
		time.Sleep(4 * time.Second)
		return 0
	}
	if path := os.Getenv(argsEnv); path != "" {
		b, err := json.Marshal(os.Args[1:])
		if err != nil || os.WriteFile(path, b, 0o644) != nil {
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
	os.Stdout.WriteString(os.Getenv(stdoutEnv))
	os.Stderr.WriteString(os.Getenv(stderrEnv))
	if os.Getenv(holdEnv) != "" {
		self, err := os.Executable()
		if err != nil {
			return 99
		}
		cmd := exec.Command(self)
		cmd.Env = append(os.Environ(), fakeEnv+"=hold")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if cmd.Start() != nil {
			return 99
		}
	}
	if os.Getenv(blockEnv) != "" {
		time.Sleep(time.Minute)
	}
	code, _ := strconv.Atoi(os.Getenv(exitEnv))
	return code
}

// fake makes the test binary the program that deliverers run, which writes
// stderr and exits with status exit. It returns the program and a function
// that returns the arguments of its run, false when it didn't run.
func fake(t *testing.T, stderr string, exit int) (string, func() ([]string, bool)) {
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
	t.Setenv(stderrEnv, stderr)
	t.Setenv(exitEnv, strconv.Itoa(exit))
	return self, func() ([]string, bool) {
		b, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false
		}
		var args []string
		if err != nil || json.Unmarshal(b, &args) != nil {
			t.Fatalf("the fake program's arguments: %q, %v", b, err)
		}
		return args, true
	}
}

// starts makes a Deliverer of what runs a program without the text, so that
// the tests of the programs that deliver cover the programs that bring a
// Claude Code session back too.
type starts func(ctx context.Context) error

func (s starts) Deliver(ctx context.Context, _ string) error { return s(ctx) }

// resume, respawn, and agents run claude to bring a session back, or list
// them, as a Deliverer.
func resume(c ClaudeResume) Deliverer {
	return starts(func(ctx context.Context) error { _, err := c.Start(ctx); return err })
}

func respawn(c ClaudeRespawn) Deliverer { return starts(c.Run) }

func agents(program string) Deliverer {
	return starts(func(ctx context.Context) error { _, err := ClaudeAgents(ctx, program); return err })
}

// Text that a shell would take apart, and that has lines and quotes.
const awkward = "[agora room dev] for codex/ops:\n  #41 human/alice: \"@all\" 'standup' in $(touch pwned) `5` <&> \\ é\n"

func TestProgramsRunWithArguments(t *testing.T) {
	cases := []struct {
		name string
		d    func(program string) Deliverer
		want []string
	}{
		{"claude resume", func(p string) Deliverer {
			return resume(ClaudeResume{Program: p, Session: "61c6fd28-0000-4000-8000-000000000001"})
		},
			[]string{"--bg", "--resume", "61c6fd28-0000-4000-8000-000000000001"}},
		{"claude respawn", func(p string) Deliverer { return respawn(ClaudeRespawn{Program: p, ID: "c1cc3dcb"}) },
			[]string{"respawn", "c1cc3dcb"}},
		{"codex queue", func(p string) Deliverer { return CodexQueue{Program: p, Thread: "019a-thread"} },
			[]string{"queue", "--thread", "019a-thread", "--message", awkward}},
		{"codex queue resume", func(p string) Deliverer { return CodexQueue{Program: p, Thread: "my thread", Resume: true} },
			[]string{"queue", "--thread", "my thread", "--message", awkward, "--resume"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			program, args := fake(t, "", 0)
			if err := c.d(program).Deliver(t.Context(), awkward); err != nil {
				t.Fatal(err)
			}
			if got, ran := args(); !ran || !slices.Equal(got, c.want) {
				t.Errorf("arguments = %q (ran %v), want %q", got, ran, c.want)
			}
		})
	}
}

func TestProgramsFailWithStderr(t *testing.T) {
	for name, d := range map[string]func(string) Deliverer{
		"claude":         func(p string) Deliverer { return resume(ClaudeResume{Program: p, Session: "s1"}) },
		"claude respawn": func(p string) Deliverer { return respawn(ClaudeRespawn{Program: p, ID: "s1"}) },
		"claude agents":  agents,
		"codex":          func(p string) Deliverer { return CodexQueue{Program: p, Thread: "t1"} },
	} {
		t.Run(name, func(t *testing.T) {
			program, _ := fake(t, "  thread t1 not found\nin the daemon\n\n", 3)
			err := d(program).Deliver(t.Context(), "hello")
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 3 {
				t.Fatalf("error = %v, want the program's exit status 3", err)
			}
			if !strings.HasSuffix(err.Error(), ": thread t1 not found\nin the daemon") || !strings.Contains(err.Error(), "exit status 3") {
				t.Errorf("error = %q, want the status and the trimmed stderr", err)
			}
			if errors.Is(err, ErrNotRunning) {
				t.Errorf("a program's failure is not ErrNotRunning: %v", err)
			}

			program, _ = fake(t, "", 1)
			if err := d(program).Deliver(t.Context(), "hello"); err == nil || strings.HasSuffix(err.Error(), ": ") || !strings.Contains(err.Error(), "exit status 1") {
				t.Errorf("error without stderr = %q", err)
			}
		})
	}
}

func TestProgramsDefaultNames(t *testing.T) {
	t.Setenv("PATH", testdir.New(t)) // holds neither claude nor codex
	for name, d := range map[string]Deliverer{
		"claude": resume(ClaudeResume{Session: "s1"}),
		"codex":  CodexQueue{Thread: "t1"},
	} {
		if err := d.Deliver(t.Context(), "hello"); err == nil || !strings.Contains(err.Error(), `"`+name+`"`) {
			t.Errorf("%s by default: error = %v, want one that names the program", name, err)
		}
	}
}

func TestProgramsRefuseWhatTheyCantSay(t *testing.T) {
	program, args := fake(t, "", 0)
	cases := map[string]Deliverer{
		"option-like session, claude": resume(ClaudeResume{Program: program, Session: "--dangerously-skip-permissions"}),
		"option-like id, respawn":     respawn(ClaudeRespawn{Program: program, ID: "--dangerously-skip-permissions"}),
		"option-like text, codex":     CodexQueue{Program: program, Thread: "t1"},
	}
	for name, d := range cases {
		if err := d.Deliver(t.Context(), "--dangerously-skip-permissions"); err == nil || !strings.Contains(err.Error(), "option") {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	for name, d := range map[string]Deliverer{
		"no session":            resume(ClaudeResume{Program: program}),
		"no session to respawn": respawn(ClaudeRespawn{Program: program}),
		"no thread":             CodexQueue{Program: program},
	} {
		if err := d.Deliver(t.Context(), "hello"); err == nil {
			t.Errorf("%s: delivered", name)
		}
	}
	if got, ran := args(); ran {
		t.Errorf("the program ran with %q", got)
	}
}

func TestProgramsHonourContext(t *testing.T) {
	program, _ := fake(t, "", 0)
	t.Setenv(blockEnv, "1")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := CodexQueue{Program: program, Thread: "t1"}.Deliver(ctx, "hello")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second {
		t.Errorf("a program that runs on: error %v after %v", err, time.Since(start))
	}
}

// A program that starts a background session may leave it holding the
// standard error that the deliverer reads; the delivery is done anyway.
func TestProgramsDontWaitForWhatTheyStarted(t *testing.T) {
	program, _ := fake(t, "", 0)
	t.Setenv(holdEnv, "1")
	old := waitDelay
	waitDelay = 100 * time.Millisecond
	t.Cleanup(func() { waitDelay = old })
	start := time.Now()
	if _, err := (ClaudeResume{Program: program, Session: "s1"}).Start(t.Context()); err != nil {
		t.Error(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("delivery took %v, waiting for the process it left", d)
	}
}

// countWrites counts the writes it gets.
type countWrites struct {
	buf bytes.Buffer
	n   int
}

func (c *countWrites) Write(p []byte) (int, error) {
	c.n++
	return c.buf.Write(p)
}

func TestPrint(t *testing.T) {
	var w countWrites
	p := Print{W: &w}
	for _, text := range []string{"one\ntwo", "three\n", ""} {
		if err := p.Deliver(t.Context(), text); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.buf.String(); got != "one\ntwo\nthree\n\n\n" || w.n != 3 {
		t.Errorf("printed %q in %d writes", got, w.n)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestPrintReportsWriteErrors(t *testing.T) {
	if err := (Print{W: failingWriter{}}).Deliver(t.Context(), "x"); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("error = %v", err)
	}
}

// What a connection to the socket sent, until the sender closed it.
type sent struct {
	data string
	err  error
}

// serve listens on a Unix socket in a directory of its own and returns its
// path and what each connection sends. Socket paths are limited to about 104
// bytes on macOS, which the names of the tests that call it keep to.
func serve(t *testing.T) (string, <-chan sent) {
	t.Helper()
	path := filepath.Join(testdir.New(t), "s")
	if len(path) > 100 {
		t.Fatalf("socket path %q is %d bytes: too long for macOS; give the test a shorter name", path, len(path))
	}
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
	return path, got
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

func receive(t *testing.T, got <-chan sent) sent {
	t.Helper()
	select {
	case s := <-got:
		return s
	case <-time.After(10 * time.Second):
		t.Fatal("nothing arrived at the socket")
		return sent{}
	}
}

func TestInbox(t *testing.T) {
	const token = "tok-123"
	cases := []struct{ name, token, text, want string }{
		{"token", token, "hello",
			`{"type":"auth","token":"tok-123"}` + "\n" + `{"type":"user","message":{"role":"user","content":"hello"}}` + "\n"},
		{"no token", "", "hello",
			`{"type":"user","message":{"role":"user","content":"hello"}}` + "\n"},
		{"lines and quotes", token, awkward,
			`{"type":"auth","token":"tok-123"}` + "\n" +
				`{"type":"user","message":{"role":"user","content":"[agora room dev] for codex/ops:\n  #41 human/alice: \"@all\" 'standup' in $(touch pwned) ` + "`5`" + ` <&> \\ é\n"}}` + "\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sock, got := serve(t)
			if err := (ClaudeInbox{Socket: sock, Token: c.token}).Deliver(t.Context(), c.text); err != nil {
				t.Fatal(err)
			}
			s := receive(t, got)
			if s.err != nil {
				t.Errorf("the connection wasn't closed after the lines: %v", s.err)
			}
			if s.data != c.want {
				t.Errorf("received %q, want %q", s.data, c.want)
			}
			// However the text reads, the line of it is one, and decodes to it.
			lines := strings.Split(strings.TrimSuffix(s.data, "\n"), "\n")
			var u struct{ Message struct{ Content string } }
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &u); err != nil || u.Message.Content != c.text {
				t.Errorf("last line %q decodes to %q, %v; want %q", lines[len(lines)-1], u.Message.Content, err, c.text)
			}
			if want := 1 + btoi(c.token != ""); len(lines) != want {
				t.Errorf("%d lines, want %d", len(lines), want)
			}
		})
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestInboxConnectsOncePerDelivery(t *testing.T) {
	sock, got := serve(t)
	d := ClaudeInbox{Socket: sock}
	for _, text := range []string{"one", "two"} {
		if err := d.Deliver(t.Context(), text); err != nil {
			t.Fatal(err)
		}
		if s := receive(t, got); !strings.Contains(s.data, `"content":"`+text+`"`) || strings.Count(s.data, "\n") != 1 {
			t.Errorf("delivery of %q sent %q", text, s.data)
		}
	}
}

// The socket needn't exist when the deliverer does: it is dialed in Deliver.
func TestInboxDialsWhenDelivering(t *testing.T) {
	path := filepath.Join(testdir.New(t), "s")
	d := ClaudeInbox{Socket: path}
	if err := d.Deliver(t.Context(), "early"); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("before the session listens: error = %v", err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan []byte, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			done <- nil
			return
		}
		defer conn.Close()
		b, _ := readToEnd(conn, 5*time.Second)
		done <- b
	}()
	if err := d.Deliver(t.Context(), "late"); err != nil {
		t.Fatal(err)
	}
	if b := <-done; !strings.Contains(string(b), `"content":"late"`) {
		t.Errorf("received %q", b)
	}
}

func TestInboxNotRunning(t *testing.T) {
	dir := testdir.New(t)
	gone := filepath.Join(dir, "gone")
	stale := filepath.Join(dir, "s")
	l, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false) // leaves the file, as a session that was killed does
	l.Close()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("not a socket"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, sock := range map[string]string{"no file": gone, "stale socket": stale, "not a socket": file} {
		err := ClaudeInbox{Socket: sock, Token: "t"}.Deliver(t.Context(), "hello")
		if !errors.Is(err, ErrNotRunning) {
			t.Errorf("%s: error = %v, want ErrNotRunning", name, err)
		}
	}
}

func TestInboxNamedPipe(t *testing.T) {
	for _, pipe := range []string{`\\.\pipe\claude-code-1416`, `//./pipe/claude-code-1416`, `\\.\PIPE\x`} {
		err := ClaudeInbox{Socket: pipe}.Deliver(t.Context(), "hello")
		if !errors.Is(err, ErrNamedPipe) || errors.Is(err, ErrNotRunning) || !strings.Contains(err.Error(), "can't be reached on Windows yet") {
			t.Errorf("%s: error = %v", pipe, err)
		}
	}
	if err := (ClaudeInbox{}).Deliver(t.Context(), "hello"); err == nil || errors.Is(err, ErrNotRunning) || errors.Is(err, ErrNamedPipe) {
		t.Errorf("without a socket: error = %v", err)
	}
}

func TestInboxCancelled(t *testing.T) {
	sock, got := serve(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start := time.Now()
	err := ClaudeInbox{Socket: sock}.Deliver(ctx, "hello")
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrNotRunning) || time.Since(start) > 2*time.Second {
		t.Errorf("error = %v after %v, want context.Canceled at once", err, time.Since(start))
	}
	select {
	case s := <-got:
		t.Errorf("a cancelled delivery sent %q", s.data)
	case <-time.After(100 * time.Millisecond):
	}
}

// A session that connects but doesn't read gives up when the context does.
// A connection from net.Pipe takes a write only as it is read, which a Unix
// socket does only once its buffers are full, and Windows' not at all.
func TestInboxDeadline(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close() // never read
	old := dial
	dial = func(context.Context, string) (net.Conn, error) { return client, nil }
	t.Cleanup(func() { dial = old })
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := ClaudeInbox{Socket: "unused"}.Deliver(ctx, "hello")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("error = %v after %v, want context.DeadlineExceeded", err, time.Since(start))
	}
}

func writeSession(t *testing.T, dir, name string, mtime time.Time, v any) {
	t.Helper()
	b, ok := v.([]byte)
	if !ok {
		var err error
		if b, err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "sessions", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

type sessionFile struct {
	PID                 int    `json:"pid"`
	SessionID           string `json:"sessionId"`
	Kind                string `json:"kind"`
	MessagingSocketPath string `json:"messagingSocketPath,omitempty"`
	Status              string `json:"status"`
}

func TestFindClaudeSocket(t *testing.T) {
	dir := testdir.New(t)
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	const a, b, c, d = "aaaaaaaa-0000-4000-8000-000000000001", "bbbbbbbb-0000-4000-8000-000000000002",
		"cccccccc-0000-4000-8000-000000000003", "dddddddd-0000-4000-8000-000000000004"
	// a runs twice: the file that was written last counts, not the last name.
	writeSession(t, dir, "100.json", base.Add(time.Hour), sessionFile{100, a, "bg", "/cc/100.sock", "idle"})
	writeSession(t, dir, "200.json", base, sessionFile{200, a, "interactive", "/cc/200.sock", "busy"})
	writeSession(t, dir, "300.json", base, sessionFile{300, b, "bg", "/cc/300.sock", "idle"})
	// c has a socket in an older file and none in the newer: the newer counts.
	writeSession(t, dir, "400.json", base, sessionFile{400, c, "bg", "/cc/400.sock", "idle"})
	writeSession(t, dir, "500.json", base.Add(time.Minute), sessionFile{PID: 500, SessionID: c})
	// Files that are skipped: broken, not an object, a key, and others'.
	writeSession(t, dir, "600.json", base.Add(5*time.Hour), []byte(`{"sessionId": "`+b+`", "messagingSocketPath": `))
	writeSession(t, dir, "700.json", base.Add(5*time.Hour), []byte(`["`+b+`"]`))
	writeSession(t, dir, "800.json", base.Add(5*time.Hour), []byte(`{"sessionId": 7, "messagingSocketPath": "/cc/800.sock"}`))
	writeSession(t, dir, "100.key", base.Add(5*time.Hour), sessionFile{100, b, "bg", "/cc/key.sock", "idle"})
	writeSession(t, dir, "notes.txt", base.Add(5*time.Hour), sessionFile{100, b, "bg", "/cc/notes.sock", "idle"})
	if err := os.Mkdir(filepath.Join(dir, "sessions", "dir.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id, want string
		missing  bool
	}{
		{a, "/cc/100.sock", false},
		{b, "/cc/300.sock", false},
		{c, "", true},
		{d, "", true},
	} {
		got, err := FindClaudeSocket(dir, tc.id)
		if tc.missing {
			if !errors.Is(err, ErrNotRunning) || got != "" {
				t.Errorf("session %s: %q, %v; want ErrNotRunning", tc.id[:1], got, err)
			}
		} else if err != nil || got != tc.want {
			t.Errorf("session %s: %q, %v; want %q", tc.id[:1], got, err, tc.want)
		}
	}
}

func TestFindClaudeSocketWithoutFiles(t *testing.T) {
	dir := testdir.New(t)
	if _, err := FindClaudeSocket(dir, "s1"); !errors.Is(err, ErrNotRunning) {
		t.Errorf("no sessions directory: error = %v", err)
	}
	writeSession(t, dir, "1.json", time.Now(), sessionFile{1, "s1", "bg", "/cc/1.sock", "idle"})
	if _, err := FindClaudeSocket("", "s1"); err == nil || errors.Is(err, ErrNotRunning) {
		t.Errorf("no configuration directory: error = %v", err)
	}
	if _, err := FindClaudeSocket(dir, ""); err == nil || errors.Is(err, ErrNotRunning) {
		t.Errorf("no session id: error = %v", err)
	}
}

// A session found by its id is delivered to at the socket that its file names.
func TestFindThenDeliver(t *testing.T) {
	sock, got := serve(t)
	dir := testdir.New(t)
	writeSession(t, dir, "1.json", time.Now(), sessionFile{1, "s1", "bg", sock, "idle"})
	found, err := FindClaudeSocket(dir, "s1")
	if err != nil || found != sock {
		t.Fatalf("found %q, %v; want %q", found, err, sock)
	}
	if err := (ClaudeInbox{Socket: found}).Deliver(t.Context(), "hi"); err != nil {
		t.Fatal(err)
	}
	if s := receive(t, got); s.data != `{"type":"user","message":{"role":"user","content":"hi"}}`+"\n" {
		t.Errorf("received %q", s.data)
	}
}

// claude --bg --resume names the session that it started: on standard
// output, and, for a copy of a session that runs, on standard error too, as
// Claude Code 2.1.337 does.
func TestClaudeResumeNamesWhatItStarted(t *testing.T) {
	for _, c := range []struct {
		name, stdout, stderr, want string
	}{
		{"stopped background session",
			"backgrounded · 68530e0c · agora-spike-1\n  claude agents             list sessions\n  claude attach 68530e0c    open in this terminal\n",
			"note: woke session 68530e0c with its saved options (-n, --model).\n", "68530e0c"},
		{"idle, without a prompt", "backgrounded · eaf8adf1 (idle — send a prompt to start)\n", "", "eaf8adf1"},
		{"a copy",
			"backgrounded · dd27a657 (idle — send a prompt to start)\n  claude stop dd27a657      stop this session\n",
			"note: session 68530e0c is already running in the background, so this started a copy as dd27a657. `claude attach 68530e0c` opens the original.\n",
			"dd27a657"},
		{"a copy, said only on standard error", "", "note: session 68530e0c is already running in the background, so this started a copy as dd27a657. `claude attach 68530e0c` opens the original.\n", "dd27a657"},
		{"nothing named", "done\n", "", ""},
		{"not an id", "backgrounded · (idle)\n", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			program, args := fake(t, c.stderr, 0)
			t.Setenv(stdoutEnv, c.stdout)
			got, err := ClaudeResume{Program: program, Session: "68530e0c-9299-40e2-88a5-ad721bc007ce"}.Start(t.Context())
			if err != nil || got != c.want {
				t.Errorf("started %q, %v; want %q", got, err, c.want)
			}
			if a, _ := args(); !slices.Equal(a, []string{"--bg", "--resume", "68530e0c-9299-40e2-88a5-ad721bc007ce"}) {
				t.Errorf("arguments = %q", a)
			}
		})
	}
}

// claude agents lists background sessions with the short ids that respawn
// takes, which aren't always the start of their session ids.
func TestClaudeAgents(t *testing.T) {
	program, args := fake(t, "", 0)
	t.Setenv(stdoutEnv, `[{"id":"c1cc3dcb","cwd":"/home/u/dev","kind":"background","startedAt":1796424583932,`+
		`"sessionId":"61c6fd28-4672-4e59-85fb-d1c37b8305ac","name":"x","status":"busy","state":"working","pid":1416},`+
		`{"id":"68530e0c","kind":"background","sessionId":"68530e0c-9299-40e2-88a5-ad721bc007ce","state":"done"}]`+"\n")
	got, err := ClaudeAgents(t.Context(), program)
	want := []ClaudeAgent{
		{ID: "c1cc3dcb", SessionID: "61c6fd28-4672-4e59-85fb-d1c37b8305ac", Kind: "background"},
		{ID: "68530e0c", SessionID: "68530e0c-9299-40e2-88a5-ad721bc007ce", Kind: "background"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("agents = %+v, %v; want %+v", got, err, want)
	}
	if a, _ := args(); !slices.Equal(a, []string{"agents", "--json", "--all"}) {
		t.Errorf("arguments = %q", a)
	}

	t.Setenv(stdoutEnv, "No background sessions.\n")
	if _, err := ClaudeAgents(t.Context(), program); err == nil || !strings.Contains(err.Error(), "claude agents") {
		t.Errorf("a list that isn't JSON: error = %v", err)
	}
}

// A session is found by what its file says: its id, or its job's.
func TestFindClaudeSession(t *testing.T) {
	dir := testdir.New(t)
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	const a, b = "68530e0c-9299-40e2-88a5-ad721bc007ce", "dd27a657-2f9d-4ab8-bcd9-711cb0a3ded8"
	writeSession(t, dir, "1417.json", base, []byte(`{"pid":1417,"sessionId":"`+a+`","kind":"bg","jobId":"68530e0c","messagingSocketPath":"/cc/1417.sock"}`))
	writeSession(t, dir, "112457.json", base.Add(time.Hour), []byte(`{"pid":112457,"sessionId":"`+a+`","kind":"bg","jobId":"68530e0c","messagingSocketPath":"/cc/112457.sock"}`))
	writeSession(t, dir, "113734.json", base, []byte(`{"pid":113734,"sessionId":"`+b+`","kind":"bg","jobId":"dd27a657","messagingSocketPath":"/cc/113734.sock"}`))
	writeSession(t, dir, "2.json", base.Add(2*time.Hour), []byte(`{"pid":2,"sessionId":"s2","kind":"interactive"}`))

	for _, c := range []struct {
		name  string
		match func(ClaudeSession) bool
		want  ClaudeSession
	}{
		{"by job, the newest file", func(s ClaudeSession) bool { return s.JobID == "68530e0c" }, ClaudeSession{a, "68530e0c", "/cc/112457.sock"}},
		{"a copy, by job", func(s ClaudeSession) bool { return s.JobID == "dd27a657" }, ClaudeSession{b, "dd27a657", "/cc/113734.sock"}},
		{"by id", func(s ClaudeSession) bool { return s.SessionID == b }, ClaudeSession{b, "dd27a657", "/cc/113734.sock"}},
	} {
		if got, err := FindClaudeSession(dir, c.match); err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
	for name, match := range map[string]func(ClaudeSession) bool{
		"no such job":    func(s ClaudeSession) bool { return s.JobID == "8ad731df" },
		"no socket":      func(s ClaudeSession) bool { return s.SessionID == "s2" },
		"nothing at all": func(ClaudeSession) bool { return false },
	} {
		if got, err := FindClaudeSession(dir, match); !errors.Is(err, ErrNotRunning) || got != (ClaudeSession{}) {
			t.Errorf("%s: %+v, %v; want ErrNotRunning", name, got, err)
		}
	}
	if _, err := FindClaudeSession("", func(ClaudeSession) bool { return true }); err == nil || errors.Is(err, ErrNotRunning) {
		t.Errorf("no configuration directory: error = %v", err)
	}
}

func TestAntigravitySendArgumentsAndEnv(t *testing.T) {
	// Poison the process's own Antigravity variables so the test proves
	// AntigravitySend passes Address and Token from its fields and clears
	// CONVERSATION_ID and SOURCE_METADATA.
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "localhost:1")
	t.Setenv("ANTIGRAVITY_CSRF_TOKEN", "process-token")
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "process-conv")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"tool":{"stepIndex":1}}`)

	program, args := fake(t, "", 0)
	envPath := filepath.Join(testdir.New(t), "env.json")
	t.Setenv(envOutEnv, envPath)

	cases := []struct {
		name, conv, text string
	}{
		{"awkward envelope", "5431c83e-0000-4000-8000-000000000001", awkward},
		{"option-like id and text", "--as-user", "-not-a-flag\nsecond line"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := AntigravitySend{
				Program:      program,
				Conversation: c.conv,
				Address:      "localhost:46745",
				Token:        "csrf-secret",
			}
			if err := d.Deliver(t.Context(), c.text); err != nil {
				t.Fatal(err)
			}
			wantArgs := []string{"agentapi", "send-message", "--", c.conv, c.text}
			if got, ran := args(); !ran || !slices.Equal(got, wantArgs) {
				t.Errorf("arguments = %q (ran %v), want %q", got, ran, wantArgs)
			}
			b, err := os.ReadFile(envPath)
			if err != nil {
				t.Fatal(err)
			}
			var gotEnv map[string]string
			if err := json.Unmarshal(b, &gotEnv); err != nil {
				t.Fatal(err)
			}
			if gotEnv["ANTIGRAVITY_LS_ADDRESS"] != "localhost:46745" || gotEnv["ANTIGRAVITY_CSRF_TOKEN"] != "csrf-secret" {
				t.Errorf("child env = %v, want Address and Token from struct", gotEnv)
			}
			if _, ok := gotEnv["ANTIGRAVITY_CONVERSATION_ID"]; ok {
				t.Errorf("ANTIGRAVITY_CONVERSATION_ID leaked into child env: %v", gotEnv)
			}
			if _, ok := gotEnv["ANTIGRAVITY_SOURCE_METADATA"]; ok {
				t.Errorf("ANTIGRAVITY_SOURCE_METADATA leaked into child env: %v", gotEnv)
			}
		})
	}
}

func TestAntigravitySendErrors(t *testing.T) {
	cases := []struct {
		name, stdout, stderr string
		exit                 int
		wantSuffix           string
		noTrailingColon      bool
	}{
		{
			name:       "json error on stdout",
			stdout:     `{"response":{},"error":"rpc error: code = Unavailable desc = connection refused"}` + "\n",
			exit:       1,
			wantSuffix: ": rpc error: code = Unavailable desc = connection refused",
		},
		{
			name:       "json error without response object",
			stdout:     "{\n  \"error\": \"ANTIGRAVITY_LS_ADDRESS is not set\"\n}\n",
			exit:       1,
			wantSuffix: ": ANTIGRAVITY_LS_ADDRESS is not set",
		},
		{
			name:       "json error wins over flag usage on stderr",
			stdout:     `{"response":{},"error":"failed to parse args: flag provided but not defined: -x"}`,
			stderr:     "flag provided but not defined: -x\nUsage of send-message:\n",
			exit:       1,
			wantSuffix: ": failed to parse args: flag provided but not defined: -x",
		},
		{
			name:       "stderr when stdout is empty",
			stderr:     "  ls unreachable\n\n",
			exit:       3,
			wantSuffix: ": ls unreachable",
		},
		{
			name:       "plain stdout when stderr is empty",
			stdout:     "  unexpected failure\n",
			exit:       2,
			wantSuffix: ": unexpected failure",
		},
		{
			name:            "empty output",
			exit:            1,
			noTrailingColon: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			program, _ := fake(t, c.stderr, c.exit)
			t.Setenv(stdoutEnv, c.stdout)
			err := AntigravitySend{Program: program, Conversation: "c1", Address: "localhost:1", Token: "t1"}.Deliver(t.Context(), "hello")
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != c.exit {
				t.Fatalf("error = %v, want exit status %d", err, c.exit)
			}
			if errors.Is(err, ErrNotRunning) {
				t.Errorf("a program's failure is not ErrNotRunning: %v", err)
			}
			if strings.Count(err.Error(), "agy agentapi send-message") != 1 {
				t.Errorf("error = %q, want label once", err)
			}
			if c.wantSuffix != "" && !strings.HasSuffix(err.Error(), c.wantSuffix) {
				t.Errorf("error = %q, want suffix %q", err, c.wantSuffix)
			}
			if c.noTrailingColon && strings.HasSuffix(err.Error(), ": ") {
				t.Errorf("error without output = %q", err)
			}
		})
	}
}

func TestAntigravitySendDefaultNameAndValidation(t *testing.T) {
	t.Setenv("PATH", testdir.New(t))
	err := AntigravitySend{Conversation: "c1", Address: "localhost:1", Token: "t1"}.Deliver(t.Context(), "hello")
	if err == nil || !strings.Contains(err.Error(), `"agy"`) {
		t.Errorf("agy by default: error = %v, want one that names agy", err)
	}

	program, args := fake(t, "", 0)
	for name, d := range map[string]AntigravitySend{
		"no conversation": {Program: program, Address: "localhost:1", Token: "t1"},
		"no address":      {Program: program, Conversation: "c1", Token: "t1"},
		"no token":        {Program: program, Conversation: "c1", Address: "localhost:1"},
	} {
		if err := d.Deliver(t.Context(), "hello"); err == nil {
			t.Errorf("%s: delivered", name)
		}
	}
	if got, ran := args(); ran {
		t.Errorf("the program ran with %q", got)
	}
}

func TestAntigravitySendHonoursContext(t *testing.T) {
	program, _ := fake(t, "", 0)
	t.Setenv(blockEnv, "1")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := AntigravitySend{Program: program, Conversation: "c1", Address: "localhost:1", Token: "t1"}.Deliver(ctx, "hello")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 10*time.Second {
		t.Errorf("a program that runs on: error %v after %v", err, time.Since(start))
	}
}
