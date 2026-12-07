package store

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

// event is what a test checks of a board event.
type event struct {
	post     int64
	version  int64
	mentions string
	first    string
}

// eventsAfter returns the board events of room dev after message after.
func eventsAfter(t *testing.T, s *Store, after int64) []event {
	t.Helper()
	var out []event
	for _, m := range messagesAfter(t, s, "dev", after) {
		if m.Kind != post.KindBoard {
			continue
		}
		if m.Board != "b" || m.Post == nil || m.Version == nil || m.Author != "agora/board" || m.Session != post.KindBoard {
			t.Errorf("event = %+v", m)
			continue
		}
		first, _, _ := strings.Cut(m.Body, "\n")
		out = append(out, event{*m.Post, *m.Version, strings.Join(m.Mentions, " "), first})
	}
	return out
}

func lastID(t *testing.T, s *Store) int64 {
	t.Helper()
	ms := messagesAfter(t, s, "dev", 0)
	if len(ms) == 0 {
		return 0
	}
	return ms[len(ms)-1].ID
}

func edited(t *testing.T, s *Store, who post.Identity, id int64, e post.Edit) {
	t.Helper()
	must[post.Post](t)(s.Edit(context.Background(), who, "b", id, e))
}

func TestBoardEvents(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	if r, _, err := s.CreateRoom(ctx, alice, post.NewRoom{ID: "dev", Board: "b"}); err != nil || r.Board != "b" {
		t.Fatalf("CreateRoom = %+v, %v", r, err)
	}
	join(t, s, alice, "dev", "")    // the creator's member, human/alice
	join(t, s, codex, "dev", "ops") // codex/ops, reader codex/019a2b3c-0000
	join(t, s, claude, "dev", "")   // claude-code/95d3e5c1-1111

	// A new thread: for the creator's member alone, by rule 3.
	plan := newThread(t, s, codex, "Plan for the upgrade of the database schema to version nine", "the plan")
	got := eventsAfter(t, s, 0)
	want := []event{{plan, 1, "human/alice", "@human/alice board b: #1 by codex/019a2b3c, new thread · “Plan for the upgrade of the database schema to version nine”"}}
	if !slices.Equal(got, want) {
		t.Fatalf("events = %+v\nwant %+v", got, want)
	}
	body := messagesAfter(t, s, "dev", 0)[0].Body
	if body != want[0].first+"\nagora show 1 --board b · if it needs an answer: agora reply 1 --board b\n" {
		t.Errorf("body = %q", body)
	}
	// A reply to codex's post, in its thread, mentioning it: one event for
	// it; the creator's member takes no part in the thread.
	n := lastID(t, s)
	r := reply(t, s, claude, plan, "@codex one two three four five six seven eight nine ten eleven twelve thirteen")
	want = []event{{r, 1, "codex/ops", "@codex/ops board b: #2 by claude-code/95d3e5c1, reply to #1 · “@codex one two three four five six seven eight nine ten eleven …”"}}
	if got := eventsAfter(t, s, n); !slices.Equal(got, want) {
		t.Fatalf("events = %+v\nwant %+v", got, want)
	}
	// A mention of a harness: claude's; the creator's member's own thread
	// says nothing to it.
	n = lastID(t, s)
	q := newThread(t, s, alice, "Question", "@claude-code can you look?")
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].mentions != "claude-code/95d3e5c1-1111" || got[0].post != q {
		t.Errorf("events = %+v", got)
	}
	// Its own reply in its thread says nothing to it; the creator's member
	// now has a post in the thread, so its replies are for it.
	n = lastID(t, s)
	r2 := reply(t, s, claude, q, "looking")
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].mentions != "human/alice" || got[0].first != "@human/alice board b: #4 by claude-code/95d3e5c1, reply to #3 · “looking”" {
		t.Errorf("events = %+v", got)
	}
	_ = r2

	// A version of #2: codex/ops has an event about it that waits for it,
	// so nothing; a version that changes only tags says nothing either.
	n = lastID(t, s)
	edited(t, s, claude, r, post.Edit{Body: ptr("@codex better")})
	edited(t, s, claude, r, post.Edit{Tags: &[]string{"x"}})
	if got := eventsAfter(t, s, n); len(got) != 0 {
		t.Errorf("events = %+v", got)
	}
	// Once it was delivered, the next version is for it; the version that
	// changed only tags is one of history's.
	u, _, _ := roomUnreadIDs(t, s, codex, "dev", false)
	seen(t, s, codex, "dev", u.Upto)
	n = lastID(t, s)
	edited(t, s, claude, r, post.Edit{Body: ptr("@codex best")})
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].version != 4 || got[0].mentions != "codex/ops" ||
		got[0].first != "@codex/ops board b: #2 by claude-code/95d3e5c1, version 4 by claude-code/95d3e5c1, new body · “@codex best”" {
		t.Errorf("events = %+v", got)
	}
	// Its own edit says nothing to it, but to the creator's member, which
	// votes on the post, it does, and to claude, which replied to it.
	seen(t, s, alice, "dev", lastID(t, s))
	must[post.Voted](t)(s.Vote(ctx, alice, "b", plan, post.Vote{Vote: post.VoteUp}))
	n = lastID(t, s)
	edited(t, s, codex, plan, post.Edit{Title: ptr("Plan v2"), Body: ptr("a better plan")})
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].mentions != "human/alice claude-code/95d3e5c1-1111" ||
		got[0].first != "@human/alice @claude-code/95d3e5c1-1111 board b: #1 by codex/019a2b3c, version 2 by codex/019a2b3c, new title and body · “Plan v2”" {
		t.Errorf("events = %+v", got)
	}
	// A mark whose value is the post, on a post of the reader's.
	mine := newThread(t, s, claude, "Notes", "notes")
	must[post.Marked](t)(s.Mark(ctx, claude, "b", mine, post.MarkRequest{Marks: []string{"succeed:#" + itoa(q)}}))
	seen(t, s, claude, "dev", lastID(t, s))
	n = lastID(t, s)
	edited(t, s, alice, q, post.Edit{Title: ptr("Question, again")})
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].mentions != "claude-code/95d3e5c1-1111" || !strings.Contains(got[0].first, "version 2 by human/alice, new title · “Question, again”") {
		t.Errorf("events = %+v", got)
	}

	// A request repeated with its nonce says nothing.
	n = lastID(t, s)
	for range 2 {
		if _, _, err := s.Post(ctx, codex, "b", post.NewThread{Title: "Once", Body: "x", Nonce: "k1"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := eventsAfter(t, s, n); len(got) != 1 {
		t.Errorf("events = %+v", got)
	}
	// Unbound, the room hears nothing.
	if _, err := s.BindRoom(ctx, alice, "dev", post.RoomBinding{Board: ptr("")}); err != nil {
		t.Fatal(err)
	}
	n = lastID(t, s)
	newThread(t, s, codex, "Unheard", "x")
	if got := eventsAfter(t, s, n); len(got) != 0 {
		t.Errorf("events after unbinding = %+v", got)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Marking events delivered handles them for the member's reader on their
// board: the post, or version, is seen, with the edits until then.
func TestHandleBoardEvents(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, alice, post.NewRoom{ID: "dev", Board: "b"})))
	join(t, s, codex, "dev", "ops")
	plan := newThread(t, s, codex, "Plan", "the plan")
	r := reply(t, s, claude, plan, "@codex a question")
	toMe := func() []int64 {
		t.Helper()
		u := must[post.Unread](t)(s.Unread(ctx, codex, "b", post.UnreadRequest{ToMe: true, Peek: true}))
		var ids []int64
		for _, p := range append(u.Posts, u.Edited...) {
			ids = append(ids, p.ID)
		}
		return ids
	}
	if got := toMe(); !slices.Equal(got, []int64{r}) {
		t.Fatalf("unread --to-me = %v", got)
	}
	u, _, _ := roomUnreadIDs(t, s, codex, "dev", false)
	seen(t, s, codex, "dev", u.Upto)
	if got := toMe(); len(got) != 0 {
		t.Errorf("unread --to-me after the room delivered it = %v", got)
	}
	// A later edit stays unread, and a later post too.
	edited(t, s, claude, r, post.Edit{Body: ptr("@codex a better question")})
	if got := toMe(); !slices.Equal(got, []int64{r}) {
		t.Errorf("unread --to-me after an edit = %v", got)
	}
	// Delivered, the version is seen too; the reader's cursor didn't move.
	u, _, _ = roomUnreadIDs(t, s, codex, "dev", false)
	seen(t, s, codex, "dev", u.Upto)
	if got := toMe(); len(got) != 0 {
		t.Errorf("unread --to-me after the version was delivered = %v", got)
	}
	var cursor int64
	if err := s.db.QueryRowContext(ctx, "SELECT seen FROM readers WHERE board = 'b' AND reader = ?", "codex/"+codex.Session).Scan(&cursor); err != nil || cursor != plan {
		t.Errorf("reader's cursor = %d, %v", cursor, err)
	}
	// A post that is gone is ignored.
	r3 := reply(t, s, claude, plan, "@codex gone soon")
	must[post.Removed](t)(s.Delete(ctx, claude, "b", r3))
	u, _, _ = roomUnreadIDs(t, s, codex, "dev", false)
	seen(t, s, codex, "dev", u.Upto)
}

// A member's reader is the board's name of its name, else the name that
// its carrier carries, else its carrier.
func TestBoardEventReaders(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, claude, post.NewRoom{ID: "dev", Board: "b"})))
	must[post.Name](t)(firstOf(s.AddName(ctx, alice, "b", post.NewName{Name: "codex/ops"})))
	must[post.Name](t)(s.Claim(ctx, codex, "b", post.ClaimRequest{Name: "ops"}))
	// codex/gpt-a's carrier carries codex/ops on the board.
	join(t, s, codex, "dev", "gpt-a")
	mine := newThread(t, s, codex, "By the name", "x") // codex/ops's
	n := lastID(t, s)
	reply(t, s, alice, mine, "a reply to codex/ops")
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].mentions != "codex/gpt-a" {
		t.Errorf("events = %+v", got)
	}
	// A mention of the name reaches it.
	n = lastID(t, s)
	newThread(t, s, alice, "Ask", "@codex/ops please")
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].mentions != "codex/gpt-a" {
		t.Errorf("events = %+v", got)
	}
	// The creator's member hears of new threads; once another session took
	// it over, nobody does.
	join(t, s, claude, "dev", "lead")
	n = lastID(t, s)
	newThread(t, s, alice, "News", "x")
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].mentions != "claude-code/lead" {
		t.Errorf("events = %+v", got)
	}
	join(t, s, post.Identity{Harness: "claude-code", Session: "77777777-2222", Node: "desk"}, "dev", "lead")
	n = lastID(t, s)
	newThread(t, s, alice, "More news", "x")
	if got := eventsAfter(t, s, n); len(got) != 0 {
		t.Errorf("events after a takeover = %+v", got)
	}
}

func TestBindRoom(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, codex, post.NewRoom{ID: "dev"})))
	_, _, err := s.CreateRoom(ctx, codex, post.NewRoom{ID: "x", Board: "nope"})
	wantKind(t, "CreateRoom on no board", err, post.NotFound)
	_, _, err = s.CreateRoom(ctx, codex, post.NewRoom{ID: "x", Board: "Bad"})
	wantKind(t, "CreateRoom on an invalid board", err, post.Invalid)
	if rs := must[[]post.Room](t)(s.Rooms(ctx)); len(rs) != 1 {
		t.Errorf("rooms = %+v", rs)
	}
	for _, c := range []struct {
		who  post.Identity
		req  post.RoomBinding
		kind post.Kind
	}{
		{codex, post.RoomBinding{}, post.Invalid},
		{codex, post.RoomBinding{Board: ptr("Bad")}, post.Invalid},
		{codex, post.RoomBinding{Board: ptr("nope")}, post.NotFound},
		{claude, post.RoomBinding{Board: ptr("b")}, post.Forbidden},
	} {
		_, err := s.BindRoom(ctx, c.who, "dev", c.req)
		wantKind(t, "BindRoom", err, c.kind)
	}
	_, err = s.BindRoom(ctx, codex, "nope", post.RoomBinding{Board: ptr("b")})
	wantKind(t, "BindRoom of no room", err, post.NotFound)
	// Its creator on another machine, and people, may.
	if r, err := s.BindRoom(ctx, post.Identity{Harness: codex.Harness, Session: codex.Session, Node: "elsewhere"}, "dev", post.RoomBinding{Board: ptr("b")}); err != nil || r.Board != "b" {
		t.Errorf("BindRoom = %+v, %v", r, err)
	}
	if r, err := s.BindRoom(ctx, alice, "dev", post.RoomBinding{Board: ptr("")}); err != nil || r.Board != "" {
		t.Errorf("BindRoom to none = %+v, %v", r, err)
	}
	// A nonce: the same request creates nothing; another board is another
	// request.
	for range 2 {
		if r, _, err := s.CreateRoom(ctx, codex, post.NewRoom{ID: "r2", Board: "b", Nonce: "n"}); err != nil || r.Board != "b" {
			t.Fatalf("CreateRoom = %+v, %v", r, err)
		}
	}
	must[post.Board](t)(firstOf(s.CreateBoard(ctx, alice, post.NewBoard{ID: "c"})))
	_, _, err = s.CreateRoom(ctx, codex, post.NewRoom{ID: "r2", Board: "c", Nonce: "n"})
	wantKind(t, "CreateRoom again with another board", err, post.Conflict)
}
