package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/room"
)

// join delivers the probe first, without --resume, and reports it, which
// moves no cursor.
func TestJoinProbe(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	program, runs := fake(t, 0)
	e.vars["CODEX_THREAD_ID"] = thread
	j := e.joinRoom(t, withPrograms(program), "--name", "ops", "--deliver", "codex", "--resume")
	eventually(t, "probed", func() bool { return strings.Contains(j.err.String(), "agora: delivered the probe to codex/ops\n") })
	want := []string{"queue", "--thread", thread, "--message", room.Probe("dev", "codex/ops")}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Fatalf("codex ran with %q, want once with %q", got, want)
	}
	if ms := e.members(t); len(ms) != 1 || ms[0].Cursor != 0 || ms[0].Delivered == "" || ms[0].Undeliverable || ms[0].Failure != nil {
		t.Errorf("members = %+v", ms)
	}
	e.say(t, "@codex/ops hi")
	eventually(t, "delivered", func() bool { return e.cursor(t) == 1 })
	if got := runs(); len(got) != 2 || got[1][len(got[1])-1] != "--resume" {
		t.Errorf("codex ran with %q", got)
	}
	stopped(t, j)
}

// A probe that the harness refuses fails join at once; the member stays,
// undeliverable, and what is said to it tells its author so.
func TestJoinProbeRefused(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	program, runs := fake(t, 1)
	t.Setenv(stderrEnv, "error: thread 019a2b3c is a sub-agent\nof another thread")
	e.vars["CODEX_THREAD_ID"] = thread
	j := e.joinRoom(t, withPrograms(program), "--name", "ops", "--deliver", "codex")
	if code := j.exit(t); code != 1 {
		t.Fatalf("join exited %d: %s", code, j.err.String())
	}
	for _, want := range []string{"the harness refused the probe, the envelope that says that codex/ops joined room dev", "is a sub-agent", "agora room leave dev lets it go"} {
		if !strings.Contains(j.err.String(), want) {
			t.Errorf("standard error lacks %q: %q", want, j.err.String())
		}
	}
	if got := runs(); len(got) != 1 {
		t.Errorf("codex ran %d times", len(got))
	}
	ms := e.members(t)
	if len(ms) != 1 || !ms[0].Undeliverable || ms[0].Failure == nil || !ms[0].Failure.Probe() || !strings.Contains(ms[0].Failure.Error, "is a sub-agent of another thread") {
		t.Fatalf("members = %+v", ms)
	}
	out := e.ok(t, "room", "who", "dev")
	if !strings.Contains(out, "  undeliverable since ") || !strings.Contains(out, "is a sub-agent of another thread") {
		t.Errorf("who = %q", out)
	}
	e.say(t, "@codex/ops are you there?")
	var log []post.Message
	e.json(t, &log, "room", "log", "dev")
	if len(log) != 2 || log[1].Author != "agora/delivery" || log[1].Kind != post.KindDelivery ||
		!strings.HasPrefix(log[1].Body, "human/alice message #1 hasn't been delivered to codex/ops, whose harness refused input when it joined: ") {
		t.Errorf("log = %+v", log)
	}
	// --no-probe joins it again without a probe: it stays undeliverable
	// until a delivery succeeds.
	t.Setenv(exitEnv, "0")
	j = e.joinRoom(t, withPrograms(program), "--name", "ops", "--deliver", "codex", "--no-probe")
	eventually(t, "delivered", func() bool { return e.cursor(t) == 2 })
	if ms := e.members(t); ms[0].Undeliverable || ms[0].Failure == nil {
		t.Errorf("members = %+v", ms)
	}
	stopped(t, j)
}

// A delivery that fails is reported with the answer's upto.
func TestJoinReportsFailure(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	program, _ := fake(t, 1)
	t.Setenv(stderrEnv, "thread busy")
	e.vars["CODEX_THREAD_ID"] = thread
	j := e.joinRoom(t, withPrograms(program), "--name", "ops", "--deliver", "codex", "--no-probe")
	e.waiting(t)
	e.say(t, "@codex/ops check")
	eventually(t, "reported", func() bool {
		ms := e.members(t)
		return len(ms) == 1 && ms[0].Undeliverable && ms[0].Failure != nil && ms[0].Failure.Upto == 1 && strings.Contains(ms[0].Failure.Error, "thread busy")
	})
	stopped(t, j)
}

func TestSayAwait(t *testing.T) {
	e := newEnv(t)
	e.room(t)
	ctx := context.Background()
	ops := e.roomClient(post.Identity{Harness: "codex", Session: thread, Node: "testbox"})
	if _, err := ops.Join(ctx, "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	r := e.run("room", "say", "dev", "-m", "@codex/ops check", "--await=1", "--as", "human/alice")
	if r.code != 3 || !strings.HasPrefix(r.out, "said #1 in room dev as human/alice@testbox\n") || !strings.Contains(r.out, "\n  codex/ops pending") ||
		!strings.Contains(r.err, "#1 is still pending for codex/ops") {
		t.Errorf("say --await: %d %q %q", r.code, r.out, r.err)
	}
	if _, err := ops.Failed(ctx, "dev", 1, "boom"); err != nil {
		t.Fatal(err)
	}
	r = e.run("room", "say", "dev", "-m", "@codex/ops again", "--await=1", "--as", "human/alice")
	if r.code != 4 || !strings.Contains(r.out, "\n  codex/ops failed: boom (failing since ") || !strings.Contains(r.out, "delivering up to #1, before this message)\n") {
		t.Errorf("say --await to a failing member: %d %q %q", r.code, r.out, r.err)
	}
	r = e.run("room", "say", "dev", "-m", "nobody's", "--await", "--as", "human/alice")
	if r.code != 0 || r.out != "said #3 in room dev as human/alice@testbox\n  no recipients\n" {
		t.Errorf("say --await without recipients: %d %q %q", r.code, r.out, r.err)
	}
	for _, v := range []string{"--await=0", "--await=601", "--await=x"} {
		if r := e.run("room", "say", "dev", "-m", "x", v, "--as", "human/alice"); r.code != 2 {
			t.Errorf("say %s: %d %q", v, r.code, r.err)
		}
	}
	e.mustFail(t, 2, "--await isn't for agora room log", "room", "log", "dev", "--await")

	// Delivered, as join delivers it, which makes the member deliverable.
	j := e.joinRoom(t, nil, "--name", "ops", "--deliver", "print", "--as", "codex/"+thread)
	eventually(t, "delivered", func() bool { return e.cursor(t) == 3 })
	r = e.run("room", "say", "dev", "-m", "@codex/ops third", "--await=10", "--as", "human/alice", "--json")
	dec := json.NewDecoder(strings.NewReader(r.out))
	var m post.Message
	var rc post.Receipts
	if r.code != 0 || dec.Decode(&m) != nil || dec.Decode(&rc) != nil || m.ID != 4 || rc.ID != 4 || rc.Pending ||
		len(rc.Receipts) != 1 || rc.Receipts[0].State != post.Delivered || rc.Receipts[0].Member != "codex/ops" {
		t.Errorf("say --await --json: %d %q %q", r.code, r.out, r.err)
	}
	out := e.ok(t, "room", "who", "dev")
	if !strings.Contains(out, "  last delivered ") || !strings.Contains(out, "  last failed ") || strings.Contains(out, "undeliverable") {
		t.Errorf("who = %q", out)
	}
	stopped(t, j)
}

// A server that keeps no receipts: the message is said, and --await fails.
func TestSayAwaitOldServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/api/rooms/dev/messages" {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"room": "dev", "id": 7, "author": "human/alice@testbox", "harness": "human", "session": "alice", "node": "testbox", "body": "x\n", "mentions": []}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error": "404 page not found"}`))
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t)
	e.vars["AGORA_SERVER"] = strings.TrimPrefix(srv.URL, "http://")
	r := e.run("room", "say", "dev", "-m", "x", "--await", "--as", "human/alice")
	if r.code != 1 || r.out != "said #7 in room dev as human/alice@testbox\n" || !strings.Contains(r.err, "keeps none") {
		t.Errorf("say --await: %d %q %q", r.code, r.out, r.err)
	}
}

// An answer of the server's messages only is held until none arrived for
// a while, so that what follows goes with it.
func TestJoinHoldsServerMessages(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	ctx := context.Background()
	alice := e.roomClient(post.Identity{Harness: "human", Session: "alice", Node: "testbox"})
	if _, err := alice.CreateRoom(ctx, post.NewRoom{ID: "dev"}); err != nil {
		t.Fatal(err)
	}
	lead := e.roomClient(post.Identity{Harness: "claude-code", Session: self, Node: "testbox"})
	ops := e.roomClient(post.Identity{Harness: "codex", Session: thread, Node: "testbox"})
	m, err := lead.Join(ctx, "dev", post.JoinRequest{Name: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ops.Join(ctx, "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	if _, err := lead.Say(ctx, "dev", post.NewMessage{Body: "@codex/ops check"}); err != nil {
		t.Fatal(err)
	}
	if u, err := lead.RoomUnread(ctx, "dev", post.RoomUnreadRequest{}); err != nil || len(u.Messages) != 0 {
		t.Fatalf("lead's unread = %+v, %v", u, err)
	}
	d := &fakeDeliverer{fail: func(int) bool { return false }, texts: make(chan string, 10)}
	var log syncBuffer
	j := &joiner{cl: lead, room: "dev", member: m.Member, deliver: d, text: room.Envelope, log: &log,
		window: 50 * time.Millisecond, pause: joinPause, quiet: 400 * time.Millisecond, most: 5 * time.Second}
	run, stop := context.WithCancel(ctx)
	defer stop()
	go func() { _ = j.run(run) }()

	// A notice alone arrives once nothing arrived for quiet.
	start := time.Now()
	if _, err := ops.Failed(ctx, "dev", 0, "refused"); err != nil {
		t.Fatal(err)
	}
	first := <-d.texts
	if time.Since(start) < 400*time.Millisecond || !strings.Contains(first, "  #2 agora/delivery: @claude-code/lead message #1 hasn't been delivered to codex/ops") ||
		!strings.HasSuffix(first, "These are agora's own messages: they need no answer in the room; `agora room log dev` shows more.") {
		t.Errorf("after %s, first delivery = %q", time.Since(start), first)
	}
	// A notice and a message that follows it go in one envelope.
	if _, err := ops.Seen(ctx, "dev", 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := alice.Say(ctx, "dev", post.NewMessage{Body: "@claude-code/lead see?"}); err != nil {
		t.Fatal(err)
	}
	second := <-d.texts
	if !strings.Contains(second, "  #3 agora/delivery: @claude-code/lead codex/ops takes deliveries again") || !strings.Contains(second, "  #4 human/alice: @claude-code/lead see?") ||
		!strings.HasPrefix(second, "[agora room dev] for claude-code/lead: messages from other members of the room and from agora, not from the user.") ||
		!strings.HasSuffix(second, "Reply with `agora room say dev -m \"…\"`; `agora room log dev` shows more.") {
		t.Errorf("second delivery = %q", second)
	}
}

// A Claude Code subagent can't be delivered to through its session's
// inbox.
func TestJoinRefusesSubagentSeat(t *testing.T) {
	e := newEnv(t)
	e.room(t)
	e.vars["CLAUDE_CODE_SESSION_ID"] = self
	e.vars["CLAUDE_CODE_MESSAGING_SOCKET"] = "/run/cc/1.sock"
	e.mustFail(t, 1, "is a subagent of claude-code session "+self, "room", "join", "dev", "--deliver", "claude-code", "--as", "claude-code/61c6fd28.explorer")
	e.mustFail(t, 1, "--session 61c6fd28.explorer is a subagent's", "room", "join", "dev", "--deliver", "claude-code", "--session", "61c6fd28.explorer")
	if ms := e.members(t); len(ms) != 0 {
		t.Errorf("members = %+v", ms)
	}
}

// The daemon delivers the probe before it keeps a join, and keeps none
// whose probe the harness refused.
func TestDetachProbe(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	e.daemonDir(t)
	program, runs := fake(t, 0)
	e.startDaemon(t, withPrograms(program))
	e.vars["CODEX_THREAD_ID"] = thread
	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach", "--resume")
	want := []string{"queue", "--thread", thread, "--message", room.Probe("dev", "codex/ops")}
	if got := runs(); len(got) != 1 || !slices.Equal(got[0], want) {
		t.Fatalf("codex ran with %q, want once with %q", got, want)
	}
	if joins := e.daemonJoins(t); len(joins) != 1 {
		t.Errorf("joins = %+v", joins)
	}
	if ms := e.members(t); ms[0].Delivered == "" {
		t.Errorf("members = %+v", ms)
	}

	t.Setenv(exitEnv, "1")
	t.Setenv(stderrEnv, "thread is a sub-agent")
	r := e.run("room", "join", "dev", "--name", "ops", "--detach")
	if r.code != 1 || !strings.Contains(r.err, "refused the join, as the harness refused its probe: ") || !strings.Contains(r.err, "thread is a sub-agent") ||
		!strings.Contains(r.err, "codex/ops stays in room dev, undeliverable") || strings.Contains(r.err, "start the daemon again") {
		t.Errorf("join --detach: %d %q", r.code, r.err)
	}
	// It left the join that it ran as it was.
	if joins := e.daemonJoins(t); len(joins) != 1 || !joins[0].Resume {
		t.Errorf("joins = %+v", joins)
	}
	if ms := e.members(t); !ms[0].Undeliverable || !ms[0].Failure.Probe() {
		t.Errorf("members = %+v", ms)
	}
}
