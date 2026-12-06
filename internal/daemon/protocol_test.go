package daemon

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"net"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/testdir"
)

// shortDir returns a directory of its own whose socket's path is short
// enough for macOS, which the names of the tests that call it keep to.
func shortDir(t *testing.T) string {
	t.Helper()
	dir := testdir.New(t)
	if s := SocketIn(dir); len(s) > 100 {
		t.Fatalf("socket path %q is %d bytes: too long for macOS; give the test a shorter name", s, len(s))
	}
	return dir
}

// codexJoin and claudeJoin are handed joins of each mode.
func codexJoin() Handed {
	return Handed{
		Server: "http://127.0.0.1:7777", Room: "dev", Member: "codex/ops",
		Author: "codex/019a2b3c-0000@laptop", Model: "gpt-5.5-codex",
		Deliver: Deliver{Mode: ModeCodex, Thread: "019a2b3c-0000", Resume: true},
	}
}

func claudeJoin() Handed {
	return Handed{
		Server: "http://[::1]:7777", Room: "dev", Member: "claude-code/reviewer",
		Author: "claude-code/reviewer@laptop", Carrier: "claude-code/61c6fd28-0000", All: true,
		Deliver: Deliver{Mode: ModeClaudeCode, Session: "61c6fd28-0000", Socket: "/run/cc/1.sock", Token: "tok", ConfigDir: absDir(), Resume: true},
	}
}

// absDir is an absolute directory on any system.
func absDir() string {
	if runtime.GOOS == "windows" {
		return `C:\Users\me\.claude`
	}
	return "/home/me/.claude"
}

func TestRequestRoundTrip(t *testing.T) {
	codex, claude := codexJoin(), claudeJoin()
	// A member that joined without --name is its whole session.
	session := codexJoin()
	session.Member = "codex/019a2b3c-aaaa-7000-8000-000000000005"
	for _, r := range []request{{Daemon: 1, Op: OpHello}, {Daemon: 1, Op: OpStatus}, {Daemon: 1, Op: OpJoin, Join: &codex}, {Daemon: 1, Op: OpJoin, Join: &claude}, {Daemon: 1, Op: OpJoin, Join: &session}} {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseRequest(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if got.Op != r.Op || (got.Join == nil) != (r.Join == nil) || (got.Join != nil && *got.Join != *r.Join) {
			t.Errorf("%s: parsed %+v", line, got)
		}
	}
	// Each mode's deliver has its own keys, as api/daemon.md shows them.
	for _, c := range []struct {
		d    Deliver
		want string
	}{
		{codex.Deliver, `{"mode":"codex","thread":"019a2b3c-0000","resume":true}`},
		{claude.Deliver, `{"mode":"claude-code","session":"61c6fd28-0000","socket":"/run/cc/1.sock","token":"tok","config_dir":` + jsonString(absDir()) + `,"resume":true}`},
	} {
		if b, err := json.Marshal(c.d); err != nil || string(b) != c.want {
			t.Errorf("deliver = %s, %v; want %s", b, err, c.want)
		}
	}
	line, _ := json.Marshal(request{Daemon: 1, Op: OpHello})
	if string(line) != `{"daemon":1,"op":"hello"}` {
		t.Errorf("hello = %s", line)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// joinLine returns a join request of the codex join, with change applied to
// its JSON object, and that of its deliver.
func joinLine(t *testing.T, change func(join, deliver map[string]any)) string {
	t.Helper()
	var join map[string]any
	b, _ := json.Marshal(codexJoin())
	if err := json.Unmarshal(b, &join); err != nil {
		t.Fatal(err)
	}
	change(join, join["deliver"].(map[string]any))
	b, err := json.Marshal(map[string]any{"daemon": 1, "op": "join", "join": join})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRequestRefusals(t *testing.T) {
	claude := func(join, deliver map[string]any) {
		join["deliver"] = map[string]any{"mode": "claude-code", "session": "s", "socket": "/s", "token": "t", "config_dir": absDir(), "resume": false}
	}
	with := func(fs ...func(join, deliver map[string]any)) func(join, deliver map[string]any) {
		return func(join, deliver map[string]any) {
			for _, f := range fs {
				f(join, join["deliver"].(map[string]any))
			}
		}
	}
	set := func(key string, v any) func(join, deliver map[string]any) {
		return func(join, deliver map[string]any) {
			if v == nil {
				delete(join, key)
			} else {
				join[key] = v
			}
		}
	}
	setDeliver := func(key string, v any) func(join, deliver map[string]any) {
		return func(join, deliver map[string]any) {
			if v == nil {
				delete(deliver, key)
			} else {
				deliver[key] = v
			}
		}
	}
	valid := joinLine(t, func(join, deliver map[string]any) {})
	cases := []struct{ line, want string }{
		{`not json`, "isn't a JSON object"},
		{`[{"daemon":1,"op":"hello"}]`, "isn't a JSON object"},
		{`"hello"`, "isn't a JSON object"},
		{``, "isn't a JSON object"},
		{`{"daemon":1,"op":"hello"`, "isn't JSON"},
		{`{"daemon":1,"op":"hello"} {}`, "isn't JSON"},
		{`{"daemon":1,"op":"hello","op":"status"}`, "isn't JSON: duplicate"},
		{`{"op":"hello"}`, `no "daemon"`},
		{`{"daemon":2,"op":"hello"}`, "version 2 of the daemon's protocol"},
		{`{"daemon":"1","op":"hello"}`, `version "1" of the daemon's protocol`},
		{`{"daemon":1.5,"op":"hello"}`, "version 1.5"},
		{`{"Daemon":1,"op":"hello"}`, `no "daemon"`},
		{`{"daemon":1}`, "no op"},
		{`{"daemon":1,"op":"bye"}`, `no op "bye"`},
		{`{"daemon":1,"op":"HELLO"}`, `no op "HELLO"`},
		{`{"daemon":1,"op":"hello","since":"now"}`, `unknown key "since"`},
		{`{"daemon":1,"op":"hello","Op":"hello"}`, `unknown key "Op"`},
		{strings.Replace(valid, `"op":"join"`, `"op":"status"`, 1), "takes no join"},
		{`{"daemon":1,"op":"join"}`, "needs a join"},
		{joinLine(t, set("pid", 4242)), `unknown key "pid" in /join`},
		{joinLine(t, setDeliver("pid", 4242)), `unknown key "pid" in /join/deliver`},
		{joinLine(t, setDeliver("mode", "print")), `no delivery mode "print"`},
		{joinLine(t, setDeliver("mode", nil)), "deliver has no mode"},
		{joinLine(t, setDeliver("thread", "")), "codex delivery needs a thread"},
		{joinLine(t, setDeliver("socket", "/s")), "codex delivery takes a thread and resume"},
		{joinLine(t, setDeliver("resume", "yes")), "/join/deliver/resume isn't one that it takes"},
		{joinLine(t, with(claude, setDeliver("socket", ""), setDeliver("session", ""), setDeliver("token", ""))), "needs a socket or a session"},
		{joinLine(t, with(claude, setDeliver("config_dir", ""))), "needs config_dir"},
		{joinLine(t, with(claude, setDeliver("config_dir", "rel/dir"))), "isn't an absolute path"},
		{joinLine(t, with(claude, setDeliver("session", ""), setDeliver("resume", true))), "with resume needs the session"},
		{joinLine(t, with(claude, setDeliver("socket", ""))), "with a token needs its socket"},
		{joinLine(t, with(claude, setDeliver("thread", "x"))), "takes no thread"},
		{joinLine(t, set("server", nil)), `server "" isn't`},
		{joinLine(t, set("server", "127.0.0.1:7777")), "isn't a server's address"},
		{joinLine(t, set("server", "http://127.0.0.1:7777/x")), "isn't a server's address"},
		{joinLine(t, set("server", "https://127.0.0.1:7777")), "isn't a server's address"},
		{joinLine(t, set("room", "Dev")), `room "Dev" isn't`},
		{joinLine(t, set("member", "ops")), `member "ops" isn't`},
		{joinLine(t, set("member", "codex/"+strings.Repeat("a", 129))), "isn't a member"},
		{joinLine(t, set("author", "")), "author is empty"},
		{joinLine(t, set("author", "codex/019a2b3c")), "isn't an identity"},
		{joinLine(t, set("carrier", "nope")), `carrier "nope" isn't`},
		{joinLine(t, set("model", "two words")), "invalid model"},
		{joinLine(t, set("all", "yes")), "/join/all isn't one that it takes"},
	}
	for _, c := range cases {
		_, err := ParseRequest([]byte(c.line))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want one with %q", c.line, err, c.want)
		}
	}
	if _, err := ParseRequest([]byte(valid)); err != nil {
		t.Errorf("the valid join: %v", err)
	}
}

// answering listens at path and answers each connection's request with
// what reply returns for it, closing the connection without an answer for
// nil, and holding it until the test ends for "hold".
func answering(t *testing.T, path string, reply func(req string) []byte) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { close(done); l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				req, err := bufio.NewReader(conn).ReadString('\n')
				if err != nil {
					return
				}
				a := reply(req)
				if string(a) == "hold" {
					<-done
					return
				}
				if a != nil {
					conn.Write(a)
				}
			}()
		}
	}()
}

// Commands ignore what they don't know in answers, and refuse an answer of
// another version, one that isn't JSON, and a refusal, which they report
// with the daemon's message.
func TestAnswers(t *testing.T) {
	sock := SocketIn(shortDir(t))
	var answer atomic.Pointer[string]
	answering(t, sock, func(req string) []byte {
		a := *answer.Load()
		switch a {
		case "":
			return nil
		case "hold":
			return []byte(a)
		}
		return []byte(a + "\n")
	})
	say := func(a string) { answer.Store(&a) }
	ctx := t.Context()

	say(`{"daemon":1,"agora":"v9.9.9","later":{"x":[1,2]}}`)
	if v, err := Hello(ctx, sock); err != nil || v != "v9.9.9" {
		t.Errorf("hello = %q, %v", v, err)
	}
	say(`{"daemon":1,"agora":"v9","joins":[{"server":"http://h:1","room":"dev","member":"codex/ops","deliver":"codex","upto":3,"later":true}],"later":1}`)
	if js, err := Status(ctx, sock); err != nil || len(js) != 1 || js[0].Member != "codex/ops" || js[0].Upto != 3 {
		t.Errorf("status = %+v, %v", js, err)
	}
	say(`{"daemon":1,"agora":"v9","join":{"server":"http://h:1","room":"dev","member":"codex/ops","since":"2026-12-06T10:00:00+01:00","later":"x"}}`)
	if j, err := Hand(ctx, sock, codexJoin()); err != nil || j.Since != "2026-12-06T10:00:00+01:00" {
		t.Errorf("join = %+v, %v", j, err)
	}

	for _, c := range []struct{ answer, want string }{
		{`{"daemon":2,"agora":"v9"}`, "the daemon at " + sock + ", of agora v9, answered with what this agora can't read: it is of version 2"},
		{`{"agora":"v9"}`, `no "daemon"`},
		{`{"daemon":1,"agora":"v9","error":"agora v9's daemon doesn't take this request: no op \"hello\""}`, `refused the request: agora v9's daemon doesn't take this request: no op "hello"`},
		{`not json`, "answered with what isn't a JSON object"},
		{`{"daemon":1,"agora":"v9","joins":"none"}`, "can't read: the value at /joins"},
	} {
		say(c.answer)
		_, err := Status(ctx, sock)
		var r *RefusedError
		if !errors.As(err, &r) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want a refusal with %q", c.answer, err, c.want)
		}
	}
	say(`{"daemon":1,"agora":"v9"}`)
	if _, err := Hand(ctx, sock, codexJoin()); err == nil || !strings.Contains(err.Error(), "answered the join without it") {
		t.Errorf("a join answered without the join: %v", err)
	}

	// No answer, as a daemon that closes the connection, one that doesn't
	// answer in time, and no daemon at all, can't be reached.
	say("")
	var u *UnreachableError
	if _, err := Hello(ctx, sock); !errors.As(err, &u) || !strings.Contains(err.Error(), "no daemon answers at "+sock) || !strings.Contains(err.Error(), "without an answer") {
		t.Errorf("closed without an answer: %v", err)
	}
	say("hold")
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Hello(short, sock); !errors.As(err, &u) || time.Since(start) > 5*time.Second {
		t.Errorf("an answer that doesn't come: %v after %s", err, time.Since(start))
	}
	if _, err := Hello(ctx, SocketIn(shortDir(t))); !errors.As(err, &u) {
		t.Errorf("no daemon: %v", err)
	}
	if Timeout != 10*time.Second || MaxRequest != 1<<20 {
		t.Errorf("the limits are %s and %d bytes", Timeout, MaxRequest)
	}
}

// A socket's path longer than the system allows fails at once, suggesting
// a shorter AGORA_DAEMON_DIR.
func TestSocketPathTooLong(t *testing.T) {
	long := SocketIn("/" + strings.Repeat("d", 120))
	for _, err := range []error{CheckPath(long), func() error { _, err := Hello(t.Context(), long); return err }()} {
		if err == nil || !strings.Contains(err.Error(), "AGORA_DAEMON_DIR") || !strings.Contains(err.Error(), "longer than") {
			t.Errorf("error = %v", err)
		}
	}
	if err := CheckPath(SocketIn("/" + strings.Repeat("d", 80))); err != nil {
		t.Errorf("a path of about 90 bytes: %v", err)
	}
}

// agyJoin is a handed join that delivers into an Antigravity conversation.
func agyJoin() Handed {
	return Handed{
		Server: "http://127.0.0.1:7777", Room: "dev", Member: "antigravity/reviewer",
		Author: "antigravity/5431c83e-0000@laptop", Model: "gemini-4-hydrogen-low",
		Deliver: Deliver{Mode: ModeAntigravity, Session: "5431c83e-0000", Address: "localhost:46745", Token: "csrf"},
	}
}

// A join that delivers into Antigravity has the conversation and the
// language server's address and token, and nothing else.
func TestAntigravityDeliver(t *testing.T) {
	agy := agyJoin()
	line, err := json.Marshal(request{Daemon: 1, Op: OpJoin, Join: &agy})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ParseRequest(line); err != nil || got.Join == nil || *got.Join != agy {
		t.Fatalf("%s: parsed %+v, %v", line, got, err)
	}
	want := `{"mode":"antigravity","session":"5431c83e-0000","address":"localhost:46745","token":"csrf"}`
	if b, err := json.Marshal(agy.Deliver); err != nil || string(b) != want {
		t.Errorf("deliver = %s, %v; want %s", b, err, want)
	}
	if got := agy.Deliver.Target(); got != "5431c83e-0000" {
		t.Errorf("target = %q", got)
	}
	for _, c := range []struct {
		change func(*Deliver)
		want   string
	}{
		{func(d *Deliver) { d.Session = "" }, "antigravity delivery needs the conversation"},
		{func(d *Deliver) { d.Address = "" }, "antigravity delivery needs the language server's address"},
		{func(d *Deliver) { d.Token = "" }, "antigravity delivery needs the language server's token"},
		{func(d *Deliver) { d.Address = "localhost" }, `address "localhost" isn't a language server's, HOST:PORT`},
		{func(d *Deliver) { d.Address = "localhost:" }, `address "localhost:" isn't a language server's`},
		{func(d *Deliver) { d.Address = ":46745" }, `address ":46745" isn't a language server's`},
		{func(d *Deliver) { d.Address = "http://localhost:46745" }, "isn't a language server's"},
		{func(d *Deliver) { d.Thread = "t" }, "antigravity delivery takes a session, an address, and a token"},
		{func(d *Deliver) { d.Socket = "/s" }, "antigravity delivery takes a session, an address, and a token"},
		{func(d *Deliver) { d.ConfigDir = absDir() }, "antigravity delivery takes a session, an address, and a token"},
		{func(d *Deliver) { d.Resume = true }, "antigravity delivery takes no resume"},
	} {
		h := agyJoin()
		c.change(&h.Deliver)
		if err := h.Check(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: error = %v, want one with %q", h.Deliver, err, c.want)
		}
	}
	// The other modes take no address.
	for _, h := range []Handed{codexJoin(), claudeJoin()} {
		h.Deliver.Address = "localhost:46745"
		if err := h.Check(); err == nil || !strings.Contains(err.Error(), "address") {
			t.Errorf("%s with an address: error = %v", h.Deliver.Mode, err)
		}
	}
}
