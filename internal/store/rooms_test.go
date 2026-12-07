package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/testdir"
)

// v080Rows fill a database of agora v0.8.0, of testdata/schema-7.sql.
const v080Rows = `
INSERT INTO boards (id, title, created, harness, session, node, last_n) VALUES ('dev', 'Dev', '2026-12-01T10:00:00+01:00', 'human', 'alice', 'laptop', 1);
INSERT INTO posts (pk, board, n, thread, reply_to, harness, session, node, created, title, body, title_fold, body_fold, carrier, model) VALUES
	(1, 'dev', 1, NULL, NULL, 'codex', 'ops', 'gpu', '2026-12-01T10:01:00+01:00', 'Plan', '@claude-code a plan' || char(10), 'plan', '@claude-code a plan' || char(10), '019a2b3c-0000', '');
INSERT INTO mentions (post, pos, harness, session) VALUES (1, 0, 'claude-code', '');
INSERT INTO readers (board, reader, seen) VALUES ('dev', 'human/alice', 1);
`

func TestUpgradeFromV080(t *testing.T) {
	dir := testdir.New(t)
	old, fresh := filepath.Join(dir, "old.db"), filepath.Join(dir, "fresh.db")
	schema, err := os.ReadFile(filepath.Join("testdata", "schema-7.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{string(schema), v080Rows} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%v in\n%s", err, q)
		}
	}
	_ = db.Close()
	c := &clock{t: time.Date(2026, 12, 4, 9, 0, 0, 0, time.FixedZone("CET", 3600))}
	for _, path := range []string{old, fresh} {
		s, err := Open(path, c.now)
		if err != nil {
			t.Fatalf("Open(%s): %v", path, err)
		}
		_ = s.Close()
	}
	got, want := describe(t, old), describe(t, fresh)
	if got != want {
		t.Errorf("upgraded schema:\n%s\nnew schema:\n%s", got, want)
	}
	for _, table := range []string{"rooms", "room_messages", "room_mentions", "room_members"} {
		if !strings.Contains(got, "version 11\n") || !strings.Contains(got, "table "+table+"\n") {
			t.Errorf("the upgraded database lacks %s:\n%s", table, got)
		}
	}

	// It keeps what agora v0.8.0 wrote, has no rooms, and takes them; a
	// room may have a board's id.
	s, err := Open(old, c.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	if bs := must[[]post.Board](t)(s.Boards(ctx)); len(bs) != 1 || bs[0].ID != "dev" || bs[0].Posts != 1 {
		t.Errorf("boards = %+v", bs)
	}
	if p := must[post.Post](t)(s.Get(ctx, "dev", 1)); p.Carrier != "codex/019a2b3c@gpu" || !slices.Equal(p.Mentions, []string{"claude-code"}) {
		t.Errorf("post = %+v", p)
	}
	if rs := must[[]post.Room](t)(s.Rooms(ctx)); len(rs) != 0 {
		t.Errorf("rooms = %+v", rs)
	}
	room(t, s, "dev")
	say(t, s, alice, "dev", "@all hello")
	if rs := must[[]post.Room](t)(s.Rooms(ctx)); len(rs) != 1 || rs[0].Messages != 1 {
		t.Errorf("rooms = %+v", rs)
	}
}

var (
	ops      = post.Identity{Harness: "codex", Session: "019a2b3c-0000", Node: "gpu"}
	ops2     = post.Identity{Harness: "codex", Session: "019b4d5e-2222", Node: "desk"}
	bob      = post.Identity{Harness: "human", Session: "bob", Node: "desk"}
	allBogus = post.Identity{Harness: "all", Session: "x", Node: "n"}
)

func room(t *testing.T, s *Store, id string) post.Room {
	t.Helper()
	r, created, err := s.CreateRoom(context.Background(), alice, post.NewRoom{ID: id})
	if err != nil || !created {
		t.Fatalf("CreateRoom(%s) = %v, created %v", id, err, created)
	}
	return r
}

func say(t *testing.T, s *Store, who post.Identity, roomID, body string) post.Message {
	t.Helper()
	m, created, err := s.Say(context.Background(), who, roomID, post.NewMessage{Body: body})
	if err != nil || !created {
		t.Fatalf("Say(%s, %q) = %v, created %v", who.Reader(), body, err, created)
	}
	return m
}

func join(t *testing.T, s *Store, who post.Identity, roomID, name string) post.Member {
	t.Helper()
	m, _, err := s.Join(context.Background(), who, roomID, post.JoinRequest{Name: name})
	if err != nil {
		t.Fatalf("Join(%s, %q) = %v", who.Reader(), name, err)
	}
	return m
}

func roomUnreadIDs(t *testing.T, s *Store, who post.Identity, roomID string, all bool) (post.RoomUnread, []int64, []int64) {
	t.Helper()
	u, err := s.RoomUnread(context.Background(), who, roomID, post.RoomUnreadRequest{All: all})
	if err != nil {
		t.Fatalf("RoomUnread(%s) = %v", who.Reader(), err)
	}
	return u, messageIDs(u.Messages), messageIDs(u.Earlier)
}

func messageIDs(ms []post.Message) []int64 {
	out := []int64{}
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

func wantKind(t *testing.T, what string, err error, kind post.Kind) {
	t.Helper()
	if post.KindOf(err) != kind {
		t.Errorf("%s = %v, want an error of kind %d", what, err, kind)
	}
}

func TestRooms(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	// A board's id doesn't count.
	r := room(t, s, "b")
	if r.ID != "b" || r.Title != "b" || r.Creator != "human/alice@laptop" || r.Created == "" || r.Messages+r.Members+r.Present != 0 || r.LastActivity != "" {
		t.Errorf("room = %+v", r)
	}
	r2, created, err := s.CreateRoom(ctx, codex, post.NewRoom{ID: "dev", Title: "  The dev room ", Nonce: "n1"})
	if err != nil || !created || r2.Title != "The dev room" || r2.Creator != "codex/019a2b3c@gpu" {
		t.Errorf("CreateRoom = %+v, %v, %v", r2, created, err)
	}
	// The request that created it, sent again, creates nothing; others
	// conflict.
	if again, created, err := s.CreateRoom(ctx, codex, post.NewRoom{ID: "dev", Title: "The dev room", Nonce: "n1"}); err != nil || created || again.ID != "dev" {
		t.Errorf("CreateRoom again = %+v, %v, %v", again, created, err)
	}
	for _, req := range []post.NewRoom{{ID: "dev", Title: "The dev room", Nonce: "n2"}, {ID: "dev"}} {
		_, _, err := s.CreateRoom(ctx, codex, req)
		wantKind(t, "CreateRoom of a taken id", err, post.Conflict)
	}
	for _, req := range []post.NewRoom{{ID: "Dev"}, {ID: "x", Title: "two\nlines"}, {ID: "x", Nonce: "no spaces"}} {
		_, _, err := s.CreateRoom(ctx, codex, req)
		wantKind(t, "CreateRoom "+req.ID, err, post.Invalid)
	}
	_, _, err = s.CreateRoom(ctx, allBogus, post.NewRoom{ID: "x"})
	wantKind(t, "CreateRoom as all", err, post.Invalid)

	// Rooms with messages come first, newest first, then the others by id.
	room(t, s, "a")
	say(t, s, alice, "dev", "one")
	say(t, s, alice, "b", "two")
	rs := must[[]post.Room](t)(s.Rooms(ctx))
	var got []string
	for _, r := range rs {
		got = append(got, r.ID)
	}
	if !slices.Equal(got, []string{"b", "dev", "a"}) || rs[0].Messages != 1 || rs[0].LastActivity == "" {
		t.Errorf("rooms = %+v", rs)
	}
	// Rooms share nothing with boards.
	if bs := must[[]post.Board](t)(s.Boards(ctx)); len(bs) != 1 || bs[0].Posts != 0 {
		t.Errorf("boards = %+v", bs)
	}
}

func TestRoomMessages(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	room(t, s, "dev")
	// Anyone says, member or not.
	m := say(t, s, alice, "dev", "@all standup in 5\r\nand @codex/ops, `@claude-code` @all")
	if m.Room != "dev" || m.ID != 1 || m.Author != "human/alice@laptop" || m.Harness != "human" || m.Session != "alice" || m.Node != "laptop" ||
		m.Carrier != "" || m.Body != "@all standup in 5\nand @codex/ops, `@claude-code` @all\n" || !slices.Equal(m.Mentions, []string{"all", "codex/ops"}) || m.Created == "" {
		t.Errorf("message = %+v", m)
	}
	// A member's carrier says as the member, with the model that writes.
	join(t, s, ops, "dev", "ops")
	m = must[post.Message](t)(firstOf(s.Say(post.WithVia(ctx, post.Via{Model: "gpt-5.5-codex"}), ops, "dev", post.NewMessage{Body: "on it"})))
	if m.ID != 2 || m.Author != "codex/ops@gpu" || m.Carrier != "codex/019a2b3c@gpu" || m.Model != "gpt-5.5-codex" {
		t.Errorf("a member's message = %+v", m)
	}
	// So does a request that names the member from its carrier's session;
	// from another, it may only read.
	asOps := post.Identity{Harness: "codex", Session: "ops", Node: "gpu"}
	m = must[post.Message](t)(firstOf(s.Say(post.WithVia(ctx, post.Via{Carrier: ops.Session}), asOps, "dev", post.NewMessage{Body: "via --as"})))
	if m.Author != "codex/ops@gpu" || m.Carrier != "codex/019a2b3c@gpu" {
		t.Errorf("a message as the member = %+v", m)
	}
	for _, c := range []context.Context{ctx, post.WithVia(ctx, post.Via{Carrier: ops2.Session})} {
		_, _, err := s.Say(c, asOps, "dev", post.NewMessage{Body: "not its carrier"})
		wantKind(t, "Say as a member that another carries", err, post.Forbidden)
	}
	// A member without a name says as itself, without a carrier.
	join(t, s, claude, "dev", "")
	if m := say(t, s, claude, "dev", "me"); m.Author != "claude-code/95d3e5c1@laptop" || m.Carrier != "" {
		t.Errorf("message = %+v", m)
	}

	// A nonce makes saying idempotent, for the same identity and body.
	req := post.NewMessage{Body: "once", Nonce: "k1"}
	first, created, err := s.Say(ctx, bob, "dev", req)
	if err != nil || !created {
		t.Fatal(err)
	}
	if again, created, err := s.Say(ctx, bob, "dev", req); err != nil || created || again.ID != first.ID {
		t.Errorf("Say again = %+v, %v, %v", again, created, err)
	}
	if other, created, err := s.Say(ctx, bob, "dev", post.NewMessage{Body: "twice", Nonce: "k1"}); err != nil || !created || other.ID == first.ID {
		t.Errorf("Say with the same nonce and another body = %+v, %v, %v", other, created, err)
	}
	for _, body := range []string{"", " \n\t"} {
		_, _, err := s.Say(ctx, bob, "dev", post.NewMessage{Body: body})
		wantKind(t, "Say without a body", err, post.Invalid)
	}
	_, _, err = s.Say(ctx, bob, "dev", post.NewMessage{Body: "x", Nonce: "a b"})
	wantKind(t, "Say with an invalid nonce", err, post.Invalid)
	_, _, err = s.Say(ctx, bob, "nope", post.NewMessage{Body: "x"})
	wantKind(t, "Say in a room that doesn't exist", err, post.NotFound)
	_, _, err = s.Say(ctx, allBogus, "dev", post.NewMessage{Body: "x"})
	wantKind(t, "Say as all", err, post.Invalid)

	// The log: the last n, or the first n after one, oldest first.
	for i := range 3 {
		say(t, s, bob, "dev", strings.Repeat("x", i+1))
	}
	n := int64(9)
	if ms := must[[]post.Message](t)(s.Messages(ctx, "dev", post.LogQuery{N: 3})); !slices.Equal(messageIDs(ms), []int64{n - 2, n - 1, n}) {
		t.Errorf("last 3 = %v", messageIDs(ms))
	}
	zero, four, last := int64(0), int64(4), n
	if ms := must[[]post.Message](t)(s.Messages(ctx, "dev", post.LogQuery{N: 2, After: &zero})); !slices.Equal(messageIDs(ms), []int64{1, 2}) ||
		!slices.Equal(ms[0].Mentions, []string{"all", "codex/ops"}) {
		t.Errorf("first 2 = %+v", ms)
	}
	if ms := must[[]post.Message](t)(s.Messages(ctx, "dev", post.LogQuery{N: 20, After: &four})); !slices.Equal(messageIDs(ms), []int64{5, 6, 7, 8, 9}) {
		t.Errorf("after 4 = %v", messageIDs(ms))
	}
	if ms := must[[]post.Message](t)(s.Messages(ctx, "dev", post.LogQuery{N: 20, After: &last})); ms == nil || len(ms) != 0 {
		t.Errorf("after the last = %v", ms)
	}
	minus := int64(-1)
	for _, q := range []post.LogQuery{{N: 0}, {N: 1, After: &minus}} {
		_, err := s.Messages(ctx, "dev", q)
		wantKind(t, "Messages with an invalid query", err, post.Invalid)
	}
	_, err = s.Messages(ctx, "nope", post.LogQuery{N: 1})
	wantKind(t, "Messages of a room that doesn't exist", err, post.NotFound)
}

func firstOf[T any](v T, _ bool, err error) (T, error) { return v, err }

func TestRoomMembers(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	room(t, s, "dev")
	say(t, s, alice, "dev", "before")

	// A join starts the cursor at the room's newest message.
	m, created, err := s.Join(ctx, ops, "dev", post.JoinRequest{Name: "ops"})
	if err != nil || !created || m.Room != "dev" || m.Member != "codex/ops" || m.Harness != "codex" || m.Name != "ops" ||
		m.Carrier != "codex/019a2b3c@gpu" || m.Session != ops.Session || m.Node != "gpu" || m.Cursor != 1 ||
		m.Joined == "" || m.LastActive == "" || !m.Present || m.Waiting {
		t.Fatalf("Join = %+v, %v, %v", m, created, err)
	}
	// Joining as the member that it carries changes nothing; as another,
	// it fails.
	if again, created, err := s.Join(ctx, ops, "dev", post.JoinRequest{Name: "ops"}); err != nil || created || again.Joined != m.Joined || again.Cursor != 1 {
		t.Errorf("Join again = %+v, %v, %v", again, created, err)
	}
	for _, req := range []post.JoinRequest{{Name: "other"}, {}} {
		_, _, err := s.Join(ctx, ops, "dev", req)
		wantKind(t, "Join as another member", err, post.Invalid)
	}
	for _, c := range []struct {
		who  post.Identity
		name string
		kind post.Kind
	}{{alice, "alice2", post.Invalid}, {ops2, "Ops", post.Invalid}, {allBogus, "", post.Invalid}} {
		_, _, err := s.Join(ctx, c.who, "dev", post.JoinRequest{Name: c.name})
		wantKind(t, "Join "+c.who.Reader()+" "+c.name, err, c.kind)
	}
	_, _, err = s.Join(ctx, ops2, "nope", post.JoinRequest{})
	wantKind(t, "Join a room that doesn't exist", err, post.NotFound)
	join(t, s, alice, "dev", "")
	join(t, s, claude, "dev", "reviewer")

	// Seen moves the cursor, never back.
	say(t, s, alice, "dev", "@codex/ops one")
	say(t, s, alice, "dev", "@codex/ops two")
	upto := func(n int64) post.SeenRequest { return post.SeenRequest{Upto: &n} }
	if m := must[post.Member](t)(s.Seen(ctx, ops, "dev", upto(3))); m.Cursor != 3 {
		t.Errorf("Seen = %+v", m)
	}
	if m := must[post.Member](t)(s.Seen(ctx, ops, "dev", upto(2))); m.Cursor != 3 {
		t.Errorf("Seen back = %+v", m)
	}
	for _, req := range []post.SeenRequest{{}, upto(-1), upto(4)} {
		_, err := s.Seen(ctx, ops, "dev", req)
		wantKind(t, "Seen with an invalid upto", err, post.Invalid)
	}

	// A join of a member that another identity carries takes it over,
	// keeping its cursor; the earlier carrier acts as itself again, and is
	// told so.
	took, created, err := s.Join(ctx, ops2, "dev", post.JoinRequest{Name: "ops"})
	if err != nil || created || took.Carrier != "codex/019b4d5e@desk" || took.Cursor != 3 || took.Joined != m.Joined {
		t.Fatalf("takeover = %+v, %v, %v", took, created, err)
	}
	if a := must[post.RoomActor](t)(s.ResolveRoom(ctx, "dev", ops)); a.Member || a.Displaced != "codex/ops" || a.TakenBy != "codex/019b4d5e@desk" {
		t.Errorf("ResolveRoom of the earlier carrier = %+v", a)
	}
	_, err = s.RoomUnread(ctx, ops, "dev", post.RoomUnreadRequest{})
	wantKind(t, "RoomUnread of the earlier carrier", err, post.Conflict)
	if err == nil || !strings.Contains(err.Error(), "codex/019b4d5e@desk") || !strings.Contains(err.Error(), "agora room join dev --name ops") {
		t.Errorf("the conflict says %v", err)
	}
	_, err = s.Seen(ctx, ops, "dev", upto(3))
	wantKind(t, "Seen of the earlier carrier", err, post.Conflict)
	_, err = s.Leave(ctx, ops, "dev")
	wantKind(t, "Leave of the earlier carrier", err, post.Conflict)
	// It says as itself.
	if m := say(t, s, ops, "dev", "me again"); m.Author != "codex/019a2b3c@gpu" {
		t.Errorf("the earlier carrier says as %s", m.Author)
	}
	// Once a third takes it, the first is told nothing more.
	claude3 := post.Identity{Harness: "codex", Session: "019c3333-0000", Node: "gpu"}
	join(t, s, claude3, "dev", "ops")
	if a := must[post.RoomActor](t)(s.ResolveRoom(ctx, "dev", ops)); a.Displaced != "" {
		t.Errorf("ResolveRoom of the first carrier = %+v", a)
	}
	_, err = s.RoomUnread(ctx, ops, "dev", post.RoomUnreadRequest{})
	wantKind(t, "RoomUnread of the first carrier", err, post.NotFound)
	if a := must[post.RoomActor](t)(s.ResolveRoom(ctx, "dev", ops2)); a.Displaced != "codex/ops" {
		t.Errorf("ResolveRoom of the second carrier = %+v", a)
	}
	// Joining again, as anything, ends it.
	join(t, s, ops2, "dev", "")
	if a := must[post.RoomActor](t)(s.ResolveRoom(ctx, "dev", ops2)); a.Displaced != "" || !a.Member {
		t.Errorf("ResolveRoom after joining again = %+v", a)
	}

	// Members, in the order in which they joined.
	ms := must[[]post.Member](t)(s.Members(ctx, "dev"))
	var got []string
	for _, m := range ms {
		got = append(got, m.Member)
	}
	if !slices.Equal(got, []string{"codex/ops", "human/alice", "claude-code/reviewer", "codex/019b4d5e"}) || ms[0].Carrier != "codex/019c3333@gpu" {
		t.Errorf("members = %+v", ms)
	}
	if rs := must[[]post.Room](t)(s.Rooms(ctx)); rs[0].Members != 4 || rs[0].Present != 4 {
		t.Errorf("rooms = %+v", rs)
	}

	// Leaving removes the member and its cursor: a later join starts anew.
	left := must[post.Member](t)(s.Leave(ctx, claude3, "dev"))
	if left.Member != "codex/ops" || left.Cursor != 3 {
		t.Errorf("Leave = %+v", left)
	}
	_, err = s.Leave(ctx, claude3, "dev")
	wantKind(t, "Leave again", err, post.NotFound)
	_, err = s.RoomUnread(ctx, claude3, "dev", post.RoomUnreadRequest{})
	wantKind(t, "RoomUnread after leaving", err, post.NotFound)
	_, err = s.RoomUnread(ctx, bob, "dev", post.RoomUnreadRequest{})
	wantKind(t, "RoomUnread of a stranger", err, post.NotFound)
	if m, created, err := s.Join(ctx, claude3, "dev", post.JoinRequest{Name: "ops"}); err != nil || !created || m.Cursor != 4 || m.Joined == left.Joined {
		t.Errorf("Join after leaving = %+v, %v, %v", m, created, err)
	}
	// A request that names the member from another session may not leave
	// as it; from its carrier's, it may.
	asOps := post.Identity{Harness: "codex", Session: "ops", Node: "gpu"}
	_, err = s.Leave(ctx, asOps, "dev")
	wantKind(t, "Leave as a member that another carries", err, post.Forbidden)
	if m, err := s.Leave(post.WithVia(ctx, post.Via{Carrier: claude3.Session}), asOps, "dev"); err != nil || m.Member != "codex/ops" {
		t.Errorf("Leave as the member from its carrier = %+v, %v", m, err)
	}
}

func TestRoomUnread(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	room(t, s, "dev")
	say(t, s, alice, "dev", "@codex/ops before it joined")
	join(t, s, ops, "dev", "ops")
	join(t, s, ops2, "dev", "")
	join(t, s, claude, "dev", "reviewer")
	join(t, s, alice, "dev", "")

	say(t, s, bob, "dev", "chatter 2")                     // 2
	say(t, s, alice, "dev", "@codex/ops can you check?")   // 3
	say(t, s, ops, "dev", "@all on it")                    // 4, its own
	say(t, s, bob, "dev", "@claude-code look")             // 5
	say(t, s, bob, "dev", "@all standup")                  // 6
	say(t, s, alice, "dev", "@codex/019b the other codex") // 7
	say(t, s, alice, "dev", "@codex/o every codex/o… ")    // 8: the room has no codex/o: prefixes
	u, got, earlier := roomUnreadIDs(t, s, ops, "dev", false)
	if u.Room != "dev" || u.Member != "codex/ops" || u.Cursor != 1 || u.Upto != 8 || !slices.Equal(got, []int64{3, 6, 8}) || !slices.Equal(earlier, []int64{2}) {
		t.Errorf("unread of codex/ops = %+v, %v, earlier %v", u, got, earlier)
	}
	// The earlier messages are those before the first that are neither for
	// it nor its own, whatever the cursor; none with all.
	if _, got, earlier := roomUnreadIDs(t, s, claude, "dev", false); !slices.Equal(got, []int64{4, 5, 6}) || !slices.Equal(earlier, []int64{1, 2, 3}) {
		t.Errorf("unread of claude-code/reviewer = %v, earlier %v", got, earlier)
	}
	if _, got, earlier := roomUnreadIDs(t, s, ops2, "dev", false); !slices.Equal(got, []int64{4, 6, 7}) || !slices.Equal(earlier, []int64{1, 2, 3}) {
		t.Errorf("unread of codex/019b4d5e = %v, earlier %v", got, earlier)
	}
	if _, got, earlier := roomUnreadIDs(t, s, ops, "dev", true); !slices.Equal(got, []int64{2, 3, 5, 6, 7, 8}) || len(earlier) != 0 {
		t.Errorf("unread of codex/ops with all = %v, earlier %v", got, earlier)
	}
	// Asking marks nothing.
	if _, got, _ := roomUnreadIDs(t, s, ops, "dev", false); !slices.Equal(got, []int64{3, 6, 8}) {
		t.Errorf("unread again = %v", got)
	}
	// Mentions reach the members as they are when the message is read: once
	// the room has codex/o, @codex/o reaches it alone.
	join(t, s, post.Identity{Harness: "codex", Session: "0000-o", Node: "gpu"}, "dev", "o")
	if _, got, earlier := roomUnreadIDs(t, s, ops, "dev", false); !slices.Equal(got, []int64{3, 6}) || !slices.Equal(earlier, []int64{2}) {
		t.Errorf("unread of codex/ops once the room has codex/o = %v, earlier %v", got, earlier)
	}
	// Seen moves the cursor to upto, past what isn't for it, too.
	upto := u.Upto
	must[post.Member](t)(s.Seen(ctx, ops, "dev", post.SeenRequest{Upto: &upto}))
	if u, got, earlier := roomUnreadIDs(t, s, ops, "dev", false); len(got) != 0 || len(earlier) != 0 || u.Upto != 8 || u.Cursor != 8 {
		t.Errorf("unread after seen = %+v", u)
	}
	// An answer holds at most 100, the oldest, and upto is the last of them.
	for i := range 105 {
		body := "noise"
		if i%2 == 0 {
			body = "@codex/ops #" + strings.Repeat("x", i%3+1)
		}
		say(t, s, alice, "dev", body)
	}
	u, got, earlier = roomUnreadIDs(t, s, ops, "dev", true)
	if len(got) != post.MaxRoomUnread || got[0] != 9 || u.Upto != got[99] || u.Upto != 108 || len(earlier) != 0 {
		t.Errorf("a long answer: %d messages, from %d, upto %d, earlier %v", len(got), got[0], u.Upto, earlier)
	}
	u, got, earlier = roomUnreadIDs(t, s, ops, "dev", false)
	// The context is after the cursor: what is before it was shown, or
	// passed, already.
	if len(got) != 53 || u.Upto != 113 || len(earlier) != 0 {
		t.Errorf("a long answer without all: %d messages, upto %d, earlier %v", len(got), u.Upto, earlier)
	}
	// Up to 5 earlier ones.
	upto = 113
	must[post.Member](t)(s.Seen(ctx, ops, "dev", post.SeenRequest{Upto: &upto}))
	say(t, s, alice, "dev", "@codex/ops last")
	if _, got, earlier := roomUnreadIDs(t, s, ops, "dev", false); !slices.Equal(got, []int64{114}) || len(earlier) != 0 {
		t.Errorf("unread = %v, earlier %v", got, earlier)
	}
	_, err := s.RoomUnread(ctx, ops, "dev", post.RoomUnreadRequest{Wait: 601})
	wantKind(t, "RoomUnread with wait 601", err, post.Invalid)
	_, err = s.RoomUnread(ctx, ops, "nope", post.RoomUnreadRequest{})
	wantKind(t, "RoomUnread of a room that doesn't exist", err, post.NotFound)
}

func TestRoomWait(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	type result struct {
		u   post.RoomUnread
		err error
	}
	wait := func(ctx context.Context, who post.Identity, secs int64) <-chan result {
		got := make(chan result, 1)
		go func() {
			u, err := s.RoomUnread(ctx, who, "dev", post.RoomUnreadRequest{Wait: secs})
			got <- result{u, err}
		}()
		return got
	}
	waiting := func() bool {
		ms := must[[]post.Member](t)(s.Members(ctx, "dev"))
		return ms[0].Waiting && ms[0].Present
	}
	until := func(what string, f func() bool) {
		t.Helper()
		for range 1000 {
			if f() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("never %s", what)
	}

	// A message for the member wakes its request; others don't.
	got := wait(ctx, ops, 30)
	until("waiting", waiting)
	say(t, s, alice, "dev", "not for it")
	say(t, s, alice, "dev", "@codex for it")
	select {
	case r := <-got:
		if r.err != nil || !slices.Equal(messageIDs(r.u.Messages), []int64{2}) || !slices.Equal(messageIDs(r.u.Earlier), []int64{1}) {
			t.Errorf("held = %+v, %v", r.u, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held request didn't answer")
	}
	until("not waiting", func() bool { return !waiting() })

	// It answers with nothing when its time is up, or when its request is
	// gone.
	upto := int64(2)
	must[post.Member](t)(s.Seen(ctx, ops, "dev", post.SeenRequest{Upto: &upto}))
	start := time.Now()
	if r := <-wait(ctx, ops, 1); r.err != nil || len(r.u.Messages) != 0 || r.u.Messages == nil || time.Since(start) < time.Second {
		t.Errorf("held until its time = %+v, %v", r.u, r.err)
	}
	gone, cancel := context.WithCancel(ctx)
	got = wait(gone, ops, 600)
	until("waiting", waiting)
	say(t, s, alice, "dev", "still not for it")
	cancel()
	select {
	case r := <-got:
		if r.err != nil || len(r.u.Messages) != 0 {
			t.Errorf("held until gone = %+v, %v", r.u, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held request outlived its request")
	}

	// A takeover answers the earlier carrier's request that it lost the
	// member.
	got = wait(ctx, ops, 600)
	until("waiting", waiting)
	join(t, s, ops2, "dev", "ops")
	select {
	case r := <-got:
		wantKind(t, "the held request of the earlier carrier", r.err, post.Conflict)
	case <-time.After(10 * time.Second):
		t.Fatal("the held request of the earlier carrier didn't answer")
	}
	// So does leaving.
	got = wait(ctx, ops2, 600)
	until("waiting", waiting)
	must[post.Member](t)(s.Leave(ctx, ops2, "dev"))
	select {
	case r := <-got:
		wantKind(t, "the held request of a member that left", r.err, post.NotFound)
	case <-time.After(10 * time.Second):
		t.Fatal("the held request of a member that left didn't answer")
	}
}

func TestRoomWaitGoneWhileBusy(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	empty := func(what string, u post.RoomUnread, err error) {
		t.Helper()
		if err != nil || len(u.Messages) != 0 || u.Messages == nil {
			t.Errorf("%s = %+v, %v", what, u, err)
		}
	}

	// A request that is gone before it reads answers with nothing.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	u, err := s.RoomUnread(gone, ops, "dev", post.RoomUnreadRequest{Wait: 30})
	empty("held request already gone", u, err)

	// So does one that goes while it renews its member, its time up.
	gone, cancel = context.WithCancel(ctx)
	defer cancel()
	type result struct {
		u   post.RoomUnread
		err error
	}
	got := make(chan result, 1)
	go func() {
		u, err := s.RoomUnread(gone, ops, "dev", post.RoomUnreadRequest{Wait: 2})
		got <- result{u, err}
	}()
	for i := 0; ; i++ {
		if waiting, _ := s.presence.state(memberCarrierKey("dev", ops.Harness, ops.Session), s.clock()); waiting {
			break
		}
		if i == 1000 {
			t.Fatal("never waiting")
		}
		time.Sleep(5 * time.Millisecond)
	}
	queued := s.db.Stats().WaitCount
	release := takeConn(t, s)
	untilQueued(t, s, queued)
	cancel()
	select {
	case r := <-got:
		empty("held request gone while renewing", r.u, r.err)
	case <-time.After(10 * time.Second):
		t.Fatal("the held request outlived its request")
	}
	release()
}

func TestWaitMessages(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	s.presenceNow = func() time.Time { return now }
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	say(t, s, alice, "dev", "one")
	type result struct {
		ms  []post.Message
		err error
	}
	wait := func(ctx context.Context, after int64, n int, d time.Duration) <-chan result {
		got := make(chan result, 1)
		go func() {
			ms, err := s.WaitMessages(ctx, "dev", after, n, d)
			got <- result{ms, err}
		}()
		return got
	}

	// Messages that are there are answered at once, at most n.
	say(t, s, alice, "dev", "two")
	say(t, s, alice, "dev", "three")
	if r := <-wait(ctx, 0, 2, time.Minute); r.err != nil || !slices.Equal(messageIDs(r.ms), []int64{1, 2}) {
		t.Errorf("after 0 = %v, %v", messageIDs(r.ms), r.err)
	}

	// While there are none, it holds, and reads the room again only when
	// something is said: with the store's one connection taken, nothing
	// waits for it.
	release := takeConn(t, s)
	queued := s.db.Stats().WaitCount
	got := wait(ctx, 3, 100, time.Minute)
	untilQueued(t, s, queued)
	release()
	// Its first read had the connection before this asks for it.
	release = takeConn(t, s)
	queued = s.db.Stats().WaitCount
	time.Sleep(700 * time.Millisecond)
	if n := s.db.Stats().WaitCount - queued; n != 0 {
		t.Errorf("a held wait read the room %d times while nothing was said", n)
	}
	release()
	said := time.Now()
	say(t, s, claude, "dev", "four")
	select {
	case r := <-got:
		if r.err != nil || !slices.Equal(messageIDs(r.ms), []int64{4}) || time.Since(said) > 3*time.Second {
			t.Errorf("woken = %v, %v, after %v", messageIDs(r.ms), r.err, time.Since(said))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held wait wasn't woken by a message")
	}

	// It answers with nothing once its time is up, or its request is gone.
	start := time.Now()
	if r := <-wait(ctx, 4, 100, 300*time.Millisecond); r.err != nil || r.ms == nil || len(r.ms) != 0 || time.Since(start) < 300*time.Millisecond {
		t.Errorf("held until the time is up = %v, %v", r.ms, r.err)
	}
	gone, cancel := context.WithCancel(ctx)
	got = wait(gone, 4, 100, time.Minute)
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case r := <-got:
		if r.err != nil || len(r.ms) != 0 {
			t.Errorf("held until gone = %v, %v", r.ms, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held wait outlived its request")
	}
	cancel()
	if r := <-wait(gone, 4, 100, time.Minute); r.err != nil || len(r.ms) != 0 {
		t.Errorf("a wait already gone = %v, %v", r.ms, r.err)
	}

	// A room that doesn't exist fails at once.
	start = time.Now()
	_, err := s.WaitMessages(ctx, "nope", 0, 100, time.Minute)
	wantKind(t, "WaitMessages of a room that doesn't exist", err, post.NotFound)
	if time.Since(start) > 5*time.Second {
		t.Errorf("a room that doesn't exist was held for %v", time.Since(start))
	}

	// It only reads: no member is made present, nor has its cursor or its
	// last activity moved.
	now = now.Add(time.Hour)
	before := must[[]post.Member](t)(s.Members(ctx, "dev"))
	got = wait(ctx, 4, 100, time.Minute)
	time.Sleep(50 * time.Millisecond)
	say(t, s, alice, "dev", "five")
	<-got
	if after := must[[]post.Member](t)(s.Members(ctx, "dev")); len(after) != 1 || after[0] != before[0] || after[0].Present {
		t.Errorf("the member after waits = %+v, before %+v", after, before)
	}
}

func TestRemoveMember(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	room(t, s, "dev")
	join(t, s, ops, "dev", "opsbot")
	join(t, s, claude, "dev", "")
	say(t, s, alice, "dev", "@all one")
	opsKey := post.MemberKey{Harness: "codex", Name: "opsbot"}
	members := func() []string {
		var out []string
		for _, m := range must[[]post.Member](t)(s.Members(ctx, "dev")) {
			out = append(out, m.Member)
		}
		return out
	}

	// Only people may, whatever the member; they get 404 for a member, or a
	// room, that doesn't exist.
	_, err := s.RemoveMember(ctx, claude, "dev", opsKey)
	wantKind(t, "RemoveMember by an agent", err, post.Forbidden)
	_, err = s.RemoveMember(ctx, ops, "dev", opsKey)
	wantKind(t, "RemoveMember by the member's own carrier", err, post.Forbidden)
	_, err = s.RemoveMember(ctx, claude, "dev", post.MemberKey{Harness: "codex", Name: "nope"})
	wantKind(t, "RemoveMember by an agent of a member that doesn't exist", err, post.Forbidden)
	_, err = s.RemoveMember(ctx, bob, "dev", post.MemberKey{Harness: "codex", Name: "nope"})
	wantKind(t, "RemoveMember of a member that doesn't exist", err, post.NotFound)
	_, err = s.RemoveMember(ctx, bob, "dev", post.MemberKey{Harness: "codex", Name: "opsb"})
	wantKind(t, "RemoveMember of the start of a member", err, post.NotFound)
	_, err = s.RemoveMember(ctx, bob, "nope", opsKey)
	wantKind(t, "RemoveMember in a room that doesn't exist", err, post.NotFound)
	_, err = s.RemoveMember(ctx, allBogus, "dev", opsKey)
	wantKind(t, "RemoveMember by the harness all", err, post.Invalid)
	if got := members(); !slices.Equal(got, []string{"codex/opsbot", "claude-code/95d3e5c1"}) {
		t.Fatalf("members after refusals = %v", got)
	}

	// A person removes it, whoever carries it, and the request that waits
	// for its messages answers at once that it carries none.
	type result struct {
		u   post.RoomUnread
		err error
	}
	upto := int64(1)
	must[post.Member](t)(s.Seen(ctx, ops, "dev", post.SeenRequest{Upto: &upto}))
	held := make(chan result, 1)
	go func() {
		u, err := s.RoomUnread(ctx, ops, "dev", post.RoomUnreadRequest{Wait: 600})
		held <- result{u, err}
	}()
	for i := 0; ; i++ {
		if ms := must[[]post.Member](t)(s.Members(ctx, "dev")); ms[0].Waiting {
			break
		}
		if i == 1000 {
			t.Fatal("never waiting")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m, err := s.RemoveMember(ctx, bob, "dev", opsKey)
	if err != nil || m.Member != "codex/opsbot" || m.Carrier != "codex/019a2b3c@gpu" || m.Cursor != 1 {
		t.Errorf("RemoveMember = %+v, %v", m, err)
	}
	select {
	case r := <-held:
		wantKind(t, "the held request of a removed member", r.err, post.NotFound)
	case <-time.After(10 * time.Second):
		t.Fatal("the held request of a removed member didn't answer")
	}
	if got := members(); !slices.Equal(got, []string{"claude-code/95d3e5c1"}) {
		t.Errorf("members after removing = %v", got)
	}
	_, err = s.RoomUnread(ctx, ops, "dev", post.RoomUnreadRequest{})
	wantKind(t, "RoomUnread of a removed member", err, post.NotFound)
	_, err = s.Seen(ctx, ops, "dev", post.SeenRequest{Upto: &upto})
	wantKind(t, "Seen of a removed member", err, post.NotFound)
	_, err = s.RemoveMember(ctx, bob, "dev", opsKey)
	wantKind(t, "RemoveMember again", err, post.NotFound)
	// Its carrier acts as itself again, displaced by no one.
	if a := must[post.RoomActor](t)(s.ResolveRoom(ctx, "dev", ops)); a.Member || a.Displaced != "" || a.Identity != ops {
		t.Errorf("the carrier of a removed member resolves as %+v", a)
	}

	// @all no longer reaches it; joining again starts anew, past what was
	// said meanwhile.
	said := say(t, s, alice, "dev", "@all two")
	if _, got, _ := roomUnreadIDs(t, s, claude, "dev", false); !slices.Equal(got, []int64{1, said.ID}) {
		t.Errorf("unread of the member that stays = %v", got)
	}
	if again := join(t, s, ops, "dev", "opsbot"); again.Cursor != said.ID {
		t.Errorf("the member joined again = %+v", again)
	}
	if _, got, _ := roomUnreadIDs(t, s, ops, "dev", false); len(got) != 0 {
		t.Errorf("unread of the member joined again = %v", got)
	}
	// A person removes its own member, too.
	join(t, s, bob, "dev", "")
	if m, err := s.RemoveMember(ctx, bob, "dev", post.MemberKey{Harness: "human", Name: "bob"}); err != nil || m.Member != "human/bob" {
		t.Errorf("RemoveMember of the person's own = %+v, %v", m, err)
	}
}

func TestRoomPresence(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	s.presenceNow = func() time.Time { return now }
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	join(t, s, claude, "dev", "")
	present := func() []bool {
		var out []bool
		for _, m := range must[[]post.Member](t)(s.Members(ctx, "dev")) {
			out = append(out, m.Present)
		}
		return out
	}
	if got := present(); !slices.Equal(got, []bool{true, true}) {
		t.Errorf("present after joining = %v", got)
	}
	// A minute after its carrier's latest request, a member is away; a
	// request to the room makes it present again, and renews its last
	// activity.
	now = now.Add(time.Minute)
	if got := present(); !slices.Equal(got, []bool{false, false}) {
		t.Errorf("present a minute later = %v", got)
	}
	before := must[[]post.Member](t)(s.Members(ctx, "dev"))[0].LastActive
	must[post.RoomActor](t)(s.ResolveRoom(ctx, "dev", ops))
	ms := must[[]post.Member](t)(s.Members(ctx, "dev"))
	if !ms[0].Present || ms[1].Present || ms[0].LastActive == before {
		t.Errorf("members after a request = %+v", ms)
	}
	if rs := must[[]post.Room](t)(s.Rooms(ctx)); rs[0].Present != 1 || rs[0].Members != 2 {
		t.Errorf("rooms = %+v", rs)
	}
	// A request of another identity, or one that names the member from
	// another session, renews nothing.
	now = now.Add(2 * time.Minute)
	for _, who := range []post.Identity{bob, {Harness: "codex", Session: "ops", Node: "gpu"}} {
		must[post.RoomActor](t)(s.ResolveRoom(ctx, "dev", who))
	}
	if got := present(); !slices.Equal(got, []bool{false, false}) {
		t.Errorf("present after others' requests = %v", got)
	}
	// Presence is kept in memory only.
	path := filepath.Join(s.dir, "board.db")
	_ = s.Close()
	s2, err := Open(path, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	now = now.Add(-3 * time.Minute)
	s2.presenceNow = func() time.Time { return now }
	for _, m := range must[[]post.Member](t)(s2.Members(ctx, "dev")) {
		if m.Present || m.Waiting {
			t.Errorf("after a restart, %+v", m)
		}
	}
	// A room that doesn't exist resolves the identity as itself.
	if a := must[post.RoomActor](t)(s2.ResolveRoom(ctx, "nope", ops)); a.Identity != ops || a.Member {
		t.Errorf("ResolveRoom in no room = %+v", a)
	}
}
