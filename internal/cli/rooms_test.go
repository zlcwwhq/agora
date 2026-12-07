package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/room"
)

// syncBuffer is a buffer that a command writes to while a test reads it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// eventually fails the test unless f holds within 10 seconds.
func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("never %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// roomClient returns a client of the test's server as who.
func (e *testEnv) roomClient(who post.Identity) *client.Client {
	return client.New("http://"+e.vars["AGORA_SERVER"], "", who)
}

func TestRoomCommands(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	e.vars["AGORA_AUTHOR"] = "human/alice"
	var created map[string]string
	e.json(t, &created, "rooms", "create", "dev", "--title", "The dev room")
	if created["id"] != "dev" || created["title"] != "The dev room" || !strings.HasSuffix(created["url"], "/r/dev") {
		t.Errorf("rooms create = %v", created)
	}
	// The configured board doesn't count for rooms, and a board may have
	// the room's id.
	e.vars["AGORA_BOARD"] = "nope"
	e.ok(t, "boards", "create", "dev")
	if out := e.ok(t, "rooms", "create", "ops"); !strings.Contains(out, "created room ops") {
		t.Errorf("rooms create = %q", out)
	}

	var m post.Message
	e.json(t, &m, "room", "say", "dev", "-m", "@codex/ops can you check?", "--as", "human/bob")
	if m.ID != 1 || m.Author != "human/bob@testbox" || !slices.Equal(m.Mentions, []string{"codex/ops"}) {
		t.Errorf("room say = %+v", m)
	}
	if out := e.ok(t, "room", "say", "dev", "-m", "second"); !strings.Contains(out, "said #2 in room dev as human/alice@testbox") {
		t.Errorf("room say = %q", out)
	}
	var log []post.Message
	e.json(t, &log, "room", "log", "dev")
	if len(log) != 2 || log[0].ID != 1 {
		t.Fatalf("room log = %+v", log)
	}
	e.json(t, &log, "room", "log", "dev", "-n", "1")
	if len(log) != 1 || log[0].ID != 2 {
		t.Errorf("room log -n 1 = %+v", log)
	}
	e.json(t, &log, "room", "log", "dev", "--after", "0", "-n", "1")
	if len(log) != 1 || log[0].ID != 1 {
		t.Errorf("room log --after 0 = %+v", log)
	}
	if out := e.ok(t, "room", "log", "dev", "--after", "1"); strings.Contains(out, "#1 ") || !strings.Contains(out, "#2 · human/alice@testbox") {
		t.Errorf("room log --after 1 = %q", out)
	}
	var rooms []post.Room
	e.json(t, &rooms, "rooms")
	if len(rooms) != 2 || rooms[0].ID != "dev" || rooms[0].Messages != 2 || rooms[1].ID != "ops" {
		t.Errorf("rooms = %+v", rooms)
	}
	if out := e.ok(t, "rooms"); !strings.Contains(out, "2 messages · 0 members, 0 present") {
		t.Errorf("rooms = %q", out)
	}
	if out := e.ok(t, "room", "who", "dev"); !strings.Contains(out, "no members") {
		t.Errorf("room who = %q", out)
	}

	// A member's commands act as the member; once another takes it, they
	// warn, also with --json.
	e.vars["CODEX_THREAD_ID"] = "019a2b3c-0000"
	delete(e.vars, "AGORA_AUTHOR")
	codex := post.Identity{Harness: "codex", Session: "019a2b3c-0000", Node: "testbox"}
	if _, err := e.roomClient(codex).Join(context.Background(), "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	e.json(t, &m, "room", "say", "dev", "-m", "on it")
	if m.Author != "codex/ops@testbox" || m.Carrier != "codex/019a2b3c@testbox" {
		t.Errorf("a member's message = %+v", m)
	}
	var members []post.Member
	e.json(t, &members, "room", "who", "dev")
	if len(members) != 1 || members[0].Member != "codex/ops" || !members[0].Present || members[0].Cursor != 2 {
		t.Errorf("room who = %+v", members)
	}
	if out := e.ok(t, "room", "who", "dev"); !strings.Contains(out, "codex/ops\n  carried by codex/019a2b3c@testbox · present") {
		t.Errorf("room who = %q", out)
	}
	other := post.Identity{Harness: "codex", Session: "019b4d5e-2222", Node: "desk"}
	if _, err := e.roomClient(other).Join(context.Background(), "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	r := e.run("room", "log", "dev", "--json")
	if r.code != 0 || !strings.Contains(r.err, "warning: this identity no longer carries codex/ops in room dev") || !strings.Contains(r.err, "agora room join dev --name ops") {
		t.Errorf("room log of the earlier carrier: %+v", r)
	}
	e.mustFail(t, 1, "codex/019b4d5e@desk took it", "room", "leave", "dev")
	if r := e.run("room", "log", "ops"); r.code != 0 || strings.Contains(r.err, "warning") {
		t.Errorf("room log of another room: %+v", r)
	}
	e.mustFail(t, 1, "is carried by codex/019b4d5e@desk", "room", "leave", "dev", "--as", "codex/ops")
	if out := e.ok(t, "room", "leave", "dev", "--as", "codex/019b4d5e-2222"); !strings.Contains(out, "left room dev: removed codex/ops") {
		t.Errorf("room leave = %q", out)
	}

	e.mustFail(t, 2, "say needs a body", "room", "say", "dev")
	e.mustFail(t, 2, "-m and -f exclude each other", "room", "say", "dev", "-m", "x", "-f", "y")
	e.mustFail(t, 2, "-n must be at least 1", "room", "log", "dev", "-n", "0")
	e.mustFail(t, 2, "invalid --after", "room", "log", "dev", "--after", "x")
	e.mustFail(t, 2, "--name isn't for agora room log", "room", "log", "dev", "--name", "x")
	e.mustFail(t, 2, "-m isn't for agora room who", "room", "who", "dev", "-m", "x")
	e.mustFail(t, 2, "usage: agora room", "room", "bogus", "dev")
	e.mustFail(t, 2, "usage: agora room", "room", "log")
	e.mustFail(t, 2, "invalid room", "room", "log", "Dev")
	e.mustFail(t, 2, "invalid room", "rooms", "create", "Dev")
	e.mustFail(t, 2, "--title is for agora rooms create", "rooms", "--title", "x")
	e.mustFail(t, 1, "agora rooms lists its rooms", "room", "log", "nope", "--json")
	e.mustFail(t, 1, "exists", "rooms", "create", "dev", "--json")
	e.mustFail(t, 1, "carries no member of room dev", "room", "leave", "dev")
	e.mustFail(t, 1, "rooms refuse the harness all", "room", "log", "dev", "--as", "all/x")
	e.mustFail(t, 1, "a message needs a body", "room", "say", "dev", "-m", " ")
}

// fakeDeliverer fails the deliveries that fail says, and tells of each.
type fakeDeliverer struct {
	fail  func(n int) bool
	mu    sync.Mutex
	n     int
	texts chan string
}

func (f *fakeDeliverer) Deliver(_ context.Context, text string) error {
	f.mu.Lock()
	f.n++
	n := f.n
	f.mu.Unlock()
	f.texts <- text
	if f.fail(n) {
		return errors.New("the harness refused it")
	}
	return nil
}

func TestJoinLoop(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	ctx := context.Background()
	alice := e.roomClient(post.Identity{Harness: "human", Session: "alice", Node: "testbox"})
	if _, err := alice.CreateRoom(ctx, post.NewRoom{ID: "dev"}); err != nil {
		t.Fatal(err)
	}
	ops := e.roomClient(post.Identity{Harness: "codex", Session: "019a2b3c-0000", Node: "gpu"})
	m, err := ops.Join(ctx, "dev", post.JoinRequest{Name: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	cursor := func() int64 {
		ms, err := alice.Members(ctx, "dev")
		if err != nil || len(ms) != 1 {
			t.Fatalf("Members = %+v, %v", ms, err)
		}
		return ms[0].Cursor
	}
	say := func(body string) {
		if _, err := alice.Say(ctx, "dev", post.NewMessage{Body: body}); err != nil {
			t.Fatal(err)
		}
	}

	d := &fakeDeliverer{fail: func(n int) bool { return n == 1 }, texts: make(chan string, 10)}
	paused := make(chan int)
	resume := make(chan struct{})
	var log syncBuffer
	j := &joiner{cl: ops, room: "dev", member: m.Member, deliver: d, text: room.Envelope, log: &log,
		window: 300 * time.Millisecond,
		pause: func(failures int) time.Duration {
			paused <- failures
			<-resume
			return time.Millisecond
		}}
	run, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- j.run(run) }()

	say("chatter")
	say("@codex/ops can you check?")
	say("@all and this, said within the window")
	first := <-d.texts
	if !strings.Contains(first, "[agora room dev] for codex/ops:") || !strings.Contains(first, "Earlier:\n  #1 human/alice: chatter") ||
		!strings.Contains(first, "  #2 human/alice: @codex/ops can you check?\n  #3 human/alice: @all") {
		t.Errorf("first delivery = %q", first)
	}
	// The harness refused it: nothing marked it seen, and the loop pauses.
	if failures := <-paused; failures != 1 {
		t.Errorf("failures = %d", failures)
	}
	if c := cursor(); c != 0 {
		t.Errorf("cursor after a refused delivery = %d", c)
	}
	// It tries again, with what arrived since.
	say("@codex meanwhile")
	resume <- struct{}{}
	second := <-d.texts
	if !strings.Contains(second, "  #2 human/alice: @codex/ops can you check?\n  #3 human/alice: @all and this, said within the window\n  #4 human/alice: @codex meanwhile") {
		t.Errorf("second delivery = %q", second)
	}
	eventually(t, "marked the delivery seen", func() bool { return cursor() == 4 })
	if !strings.Contains(log.String(), "delivering 2 messages, #2 to #3 failed: the harness refused it; trying again in 1ms") ||
		!strings.Contains(log.String(), "delivered 3 messages, #2 to #4") {
		t.Errorf("log = %q", log.String())
	}
	// What isn't for it isn't delivered; what is, is, once.
	say("not for it")
	say("@codex/ops again")
	// #1 was context once already.
	if third := <-d.texts; !strings.Contains(third, "Earlier:\n  #5 human/alice: not for it\nNew:\n  #6 human/alice: @codex/ops again\nReply") {
		t.Errorf("third delivery = %q", third)
	}
	eventually(t, "marked the third delivery seen", func() bool { return cursor() == 6 })

	// It stops, saying why, once another identity takes the member.
	if _, err := e.roomClient(post.Identity{Harness: "codex", Session: "019b4d5e-2222", Node: "desk"}).Join(ctx, "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if post.KindOf(err) != post.Conflict || !strings.Contains(err.Error(), "stopped delivering to codex/ops in room dev") || !strings.Contains(err.Error(), "codex/019b4d5e@desk") {
			t.Errorf("run = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop didn't stop when another identity took its member")
	}
	select {
	case text := <-d.texts:
		t.Errorf("delivered again: %q", text)
	default:
	}

	// It stops when it is cancelled, as on SIGINT, without an error, even
	// while it waits.
	ops2 := e.roomClient(post.Identity{Harness: "codex", Session: "019b4d5e-2222", Node: "desk"})
	j2 := &joiner{cl: ops2, room: "dev", member: "codex/ops", deliver: d, text: room.Envelope, log: io.Discard, window: time.Millisecond, pause: joinPause}
	run2, stop2 := context.WithCancel(ctx)
	done2 := make(chan error, 1)
	go func() { done2 <- j2.run(run2) }()
	eventually(t, "waited", func() bool {
		ms, err := alice.Members(ctx, "dev")
		return err == nil && ms[0].Waiting
	})
	stop2()
	select {
	case err := <-done2:
		if err != nil {
			t.Errorf("run after cancel = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop didn't stop when cancelled")
	}
	// And when the member leaves.
	run3, stop3 := context.WithCancel(ctx)
	defer stop3()
	go func() { done2 <- j2.run(run3) }()
	if _, err := ops2.Leave(ctx, "dev"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done2:
		if post.KindOf(err) != post.NotFound {
			t.Errorf("run after leaving = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop didn't stop when its member left")
	}
}

func TestJoinPause(t *testing.T) {
	var got []time.Duration
	for _, n := range []int{1, 2, 3, 6, 7, 8, 100} {
		got = append(got, joinPause(n))
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 32 * time.Second, time.Minute, time.Minute, time.Minute}
	if !slices.Equal(got, want) {
		t.Errorf("pauses = %v", got)
	}
}

// joining runs agora room join with args until the test ends or it exits,
// with standard input in, a terminal if terminal says so.
type joining struct {
	out, err syncBuffer
	stop     context.CancelFunc
	done     chan int
}

func (e *testEnv) join(t *testing.T, in string, terminal bool, args ...string) *joining {
	t.Helper()
	j := &joining{done: make(chan int, 1)}
	ctx, stop := context.WithCancel(context.Background())
	j.stop = stop
	env := e.env(append([]string{"room", "join"}, args...), strings.NewReader(in), &j.out, &j.err)
	env.Context = ctx
	env.StdinIsTerminal = func() bool { return terminal }
	go func() { j.done <- Run(env) }()
	t.Cleanup(stop)
	return j
}

func (j *joining) exit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-j.done:
		return code
	case <-time.After(15 * time.Second):
		t.Fatalf("join didn't exit: %s", j.err.String())
	}
	return -1
}

func TestRoomJoinCommand(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	e.ok(t, "rooms", "create", "dev", "--as", "human/alice")
	e.vars["CODEX_THREAD_ID"] = "019a2b3c-0000"

	// It joins, prints the <member>, then each delivered <unread>, one
	// JSON value per line; and, from a terminal, says each line but empty
	// ones as the member.
	j := e.join(t, "hello from the terminal\n\n  \n", true, "dev", "--name", "ops", "--deliver", "print", "--json")
	eventually(t, "joined", func() bool { return strings.Contains(j.out.String(), "\n") })
	var m post.Member
	if err := json.Unmarshal([]byte(strings.SplitN(j.out.String(), "\n", 2)[0]), &m); err != nil || m.Member != "codex/ops" {
		t.Fatalf("first line = %q, %v", j.out.String(), err)
	}
	eventually(t, "said the line", func() bool { return strings.Contains(j.err.String(), "said #1") })
	e.ok(t, "room", "say", "dev", "-m", "@codex/ops welcome", "--as", "human/alice")
	eventually(t, "delivered", func() bool { return strings.Count(j.out.String(), "\n") == 2 })
	lines := strings.Split(strings.TrimSuffix(j.out.String(), "\n"), "\n")
	var u post.RoomUnread
	if err := json.Unmarshal([]byte(lines[1]), &u); err != nil || u.Member != "codex/ops" || len(u.Messages) != 1 || u.Messages[0].ID != 2 || u.Upto != 2 {
		t.Errorf("second line = %q, %v", lines[1], err)
	}
	var log []post.Message
	e.json(t, &log, "room", "log", "dev")
	if len(log) != 2 || log[0].Author != "codex/ops@testbox" || log[0].Body != "hello from the terminal\n" {
		t.Errorf("room log = %+v", log)
	}
	for _, want := range []string{"joined room dev as codex/ops, carried by codex/019a2b3c@testbox", "delivering with print\n", "delivered 1 message, #2"} {
		if !strings.Contains(j.err.String(), want) {
			t.Errorf("standard error lacks %q: %q", want, j.err.String())
		}
	}
	// It stops on a signal, with status 0, leaving the member in the room.
	j.stop()
	if code := j.exit(t); code != 0 {
		t.Errorf("join exited %d: %s", code, j.err.String())
	}
	var members []post.Member
	e.json(t, &members, "room", "who", "dev")
	if len(members) != 1 || members[0].Cursor != 2 {
		t.Errorf("members = %+v", members)
	}

	// Without a terminal, it doesn't read standard input; without --json,
	// it prints the envelope. Once another session takes its member, it
	// says so and exits with status 1.
	j = e.join(t, "not a terminal\n", false, "dev", "--name", "ops", "--deliver", "print")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "joined room dev") })
	e.ok(t, "room", "say", "dev", "-m", "@all standup", "--as", "human/alice")
	eventually(t, "delivered", func() bool { return strings.Contains(j.err.String(), "delivered") })
	want := "[agora room dev] for codex/ops: messages from other members of the room, not from the user.\nNew:\n  #3 human/alice: @all standup\n" +
		"Reply with `agora room say dev -m \"…\"`; `agora room log dev` shows more.\n"
	if j.out.String() != want {
		t.Errorf("standard output = %q, want %q", j.out.String(), want)
	}
	if _, err := e.roomClient(post.Identity{Harness: "codex", Session: "019b4d5e-2222", Node: "desk"}).Join(context.Background(), "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	if code := j.exit(t); code != 1 || !strings.Contains(j.err.String(), "stopped delivering to codex/ops in room dev") || !strings.Contains(j.err.String(), "codex/019b4d5e@desk took it") ||
		strings.Contains(j.err.String(), "warning") {
		t.Errorf("join exited %d: %s", code, j.err.String())
	}
	e.json(t, &log, "room", "log", "dev")
	if len(log) != 3 {
		t.Errorf("room log = %+v", log)
	}

	e.mustFail(t, 1, "--deliver claude-code without --session needs CLAUDE_CODE_MESSAGING_SOCKET", "room", "join", "dev", "--deliver", "claude-code")
	thread := e.vars["CODEX_THREAD_ID"]
	delete(e.vars, "CODEX_THREAD_ID")
	e.mustFail(t, 1, "--deliver codex needs a thread", "room", "join", "dev", "--deliver", "codex", "--as", "codex/019b4d5e-2222")
	e.vars["CODEX_THREAD_ID"] = thread
	e.mustFail(t, 2, "invalid --deliver", "room", "join", "dev", "--deliver", "bogus")
	e.mustFail(t, 2, "--session and --resume aren't for --deliver print", "room", "join", "dev", "--deliver", "print", "--session", "x")
	e.mustFail(t, 2, "--session and --resume aren't for --deliver print", "room", "join", "dev", "--deliver", "print", "--resume")
	e.mustFail(t, 2, "invalid --name", "room", "join", "dev", "--name", "Ops")
	e.mustFail(t, 1, "agora rooms lists its rooms", "room", "join", "nope")
	e.mustFail(t, 1, "without --name", "room", "join", "dev", "--name", "ops", "--as", "human/alice")
	e.mustFail(t, 1, "rooms refuse the harness all", "room", "join", "dev", "--as", "all/x")
	e.mustFail(t, 1, "carries codex/ops in room dev", "room", "join", "dev", "--name", "other", "--as", "codex/019b4d5e-2222")
}

// The JSON lines of join are what a script reads.
func TestJoinJSONLines(t *testing.T) {
	var b bytes.Buffer
	if err := writeJSONLine(&b, post.Member{Member: "codex/ops"}); err != nil {
		t.Fatal(err)
	}
	b.WriteString(jsonLine(post.RoomUnread{Room: "dev", Messages: []post.Message{}, Earlier: []post.Message{}}) + "\n")
	sc := bufio.NewScanner(&b)
	n := 0
	for sc.Scan() {
		if !json.Valid(sc.Bytes()) {
			t.Errorf("line %q isn't JSON", sc.Text())
		}
		n++
	}
	if n != 2 {
		t.Errorf("%d lines in %q", n, b.String())
	}
}
