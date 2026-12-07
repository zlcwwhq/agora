package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// A room's roster is set when it is created, replaced or removed with
// BindRoom, and part of what a repeated request repeats.
func TestRoster(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	r, _, err := s.CreateRoom(ctx, lead, post.NewRoom{ID: "dev", Roster: []string{"codex/gpt-a", "claude-code/rev"}, Nonce: "n1"})
	if err != nil || !slices.Equal(r.Roster, []string{"codex/gpt-a", "claude-code/rev"}) || r.Closed != nil {
		t.Fatalf("CreateRoom = %+v, %v", r, err)
	}
	if _, created, err := s.CreateRoom(ctx, lead, post.NewRoom{ID: "dev", Roster: []string{"codex/gpt-a", "claude-code/rev"}, Nonce: "n1"}); err != nil || created {
		t.Errorf("the repeated request = %v, created %v", err, created)
	}
	_, _, err = s.CreateRoom(ctx, lead, post.NewRoom{ID: "dev", Roster: []string{"codex/gpt-a"}, Nonce: "n1"})
	wantKind(t, "another roster with the nonce", err, post.Conflict)
	for _, roster := range [][]string{{"codex"}, {"codex/Bad"}, {"all/x"}, {"codex/a", "codex/a"}, {"codex/a/b"}} {
		_, _, err := s.CreateRoom(ctx, lead, post.NewRoom{ID: "other", Roster: roster})
		wantKind(t, "CreateRoom with roster "+slices.Concat(roster)[0], err, post.Invalid)
	}
	if r := room(t, s, "plain"); r.Roster == nil || len(r.Roster) != 0 {
		t.Errorf("a room without a roster has %#v, want an empty one", r.Roster)
	}

	roster := []string{"codex/ops"}
	r, err = s.BindRoom(ctx, lead, "dev", post.RoomBinding{Roster: &roster})
	if err != nil || !slices.Equal(r.Roster, roster) || r.Board != "" {
		t.Errorf("BindRoom(roster) = %+v, %v", r, err)
	}
	// The same roster again succeeds; a person may set it too.
	if r, err = s.BindRoom(ctx, bob, "dev", post.RoomBinding{Roster: &roster}); err != nil || !slices.Equal(r.Roster, roster) {
		t.Errorf("BindRoom(same roster) = %+v, %v", r, err)
	}
	_, err = s.BindRoom(ctx, ops, "dev", post.RoomBinding{Roster: &roster})
	wantKind(t, "BindRoom by another", err, post.Forbidden)
	_, err = s.BindRoom(ctx, lead, "dev", post.RoomBinding{})
	wantKind(t, "BindRoom with nothing", err, post.Invalid)
	bad := []string{"codex/ops", "codex/ops"}
	_, err = s.BindRoom(ctx, lead, "dev", post.RoomBinding{Roster: &bad})
	wantKind(t, "BindRoom with a member twice", err, post.Invalid)
	none, board := []string{}, "b"
	if r, err = s.BindRoom(ctx, lead, "dev", post.RoomBinding{Roster: &none, Board: &board}); err != nil || len(r.Roster) != 0 || r.Board != "b" {
		t.Errorf("BindRoom(no roster, board) = %+v, %v", r, err)
	}
}

// Closing a room removes its members, ends what waits for its messages,
// and refuses what writes to it until it is reopened.
func TestCloseRoom(t *testing.T) {
	s, _ := openStopped(t)
	ctx := context.Background()
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, lead, post.NewRoom{ID: "dev", Roster: []string{"codex/ops"}})))
	join(t, s, ops, "dev", "ops")
	join(t, s, bob, "dev", "")
	say(t, s, bob, "dev", "@codex/ops hello")

	waited := make(chan error, 1)
	go func() {
		_, err := s.RoomUnread(ctx, bob, "dev", post.RoomUnreadRequest{Wait: 30})
		waited <- err
	}()
	time.Sleep(50 * time.Millisecond)
	closed := true
	r, err := s.BindRoom(ctx, lead, "dev", post.RoomBinding{Closed: &closed})
	if err != nil || r.Closed == nil || r.Members != 0 || !slices.Equal(r.Roster, []string{"codex/ops"}) {
		t.Fatalf("closing = %+v, %v", r, err)
	}
	select {
	case err := <-waited:
		wantKind(t, "the request that waited", err, post.Gone)
	case <-time.After(10 * time.Second):
		t.Fatal("the request that waited for the room's messages still waits")
	}
	_, _, err = s.Say(ctx, bob, "dev", post.NewMessage{Body: "x"})
	wantKind(t, "Say", err, post.Gone)
	_, _, err = s.Join(ctx, ops, "dev", post.JoinRequest{Name: "ops"})
	wantKind(t, "Join", err, post.Gone)
	_, err = s.RoomUnread(ctx, ops, "dev", post.RoomUnreadRequest{})
	wantKind(t, "RoomUnread", err, post.Gone)
	one := int64(1)
	_, err = s.Seen(ctx, ops, "dev", post.SeenRequest{Upto: &one})
	wantKind(t, "Seen", err, post.Gone)
	_, err = s.Failed(ctx, ops, "dev", post.FailedRequest{Upto: &one, Error: "x"})
	wantKind(t, "Failed", err, post.Gone)
	_, err = s.Leave(ctx, ops, "dev")
	wantKind(t, "Leave", err, post.Gone)
	// It is read as before.
	if ms := messagesAfter(t, s, "dev", 0); len(ms) != 1 {
		t.Errorf("messages = %+v", ms)
	}
	if ms := must[[]post.Member](t)(s.Members(ctx, "dev")); len(ms) != 0 {
		t.Errorf("members = %+v", ms)
	}
	if cs := must[[]post.Check](t)(s.Check(ctx, "dev")); len(cs) != 1 || cs[0].Joined {
		t.Errorf("checks = %+v", cs)
	}
	// Closing again changes nothing; others may not reopen it.
	if again, err := s.BindRoom(ctx, bob, "dev", post.RoomBinding{Closed: &closed}); err != nil || *again.Closed != *r.Closed {
		t.Errorf("closing again = %+v, %v", again, err)
	}
	reopen := false
	_, err = s.BindRoom(ctx, ops, "dev", post.RoomBinding{Closed: &reopen})
	wantKind(t, "reopening by another", err, post.Forbidden)
	if r, err = s.BindRoom(ctx, lead, "dev", post.RoomBinding{Closed: &reopen}); err != nil || r.Closed != nil || r.Members != 0 {
		t.Errorf("reopening = %+v, %v", r, err)
	}
	join(t, s, ops, "dev", "ops")
	say(t, s, bob, "dev", "@codex/ops again")
}

// The room's creator may remove its members, as people may; others may not.
func TestCreatorRemovesMember(t *testing.T) {
	s, _ := openStopped(t)
	ctx := context.Background()
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, lead, post.NewRoom{ID: "dev"})))
	join(t, s, ops, "dev", "ops")
	join(t, s, ops2, "dev", "gpt-b")
	_, err := s.RemoveMember(ctx, ops2, "dev", post.MemberKey{Harness: "codex", Name: "ops"})
	wantKind(t, "RemoveMember by a member", err, post.Forbidden)
	if m, err := s.RemoveMember(ctx, lead, "dev", post.MemberKey{Harness: "codex", Name: "ops"}); err != nil || m.Member != "codex/ops" {
		t.Errorf("RemoveMember by the creator = %+v, %v", m, err)
	}
	if _, err := s.RemoveMember(ctx, bob, "dev", post.MemberKey{Harness: "codex", Name: "gpt-b"}); err != nil {
		t.Errorf("RemoveMember by a person = %v", err)
	}
}

// Check reports the roster's members, in its order, then the others.
func TestCheck(t *testing.T) {
	s, _ := openStopped(t)
	ctx := context.Background()
	must[post.Board](t)(firstOf(s.CreateBoard(ctx, alice, post.NewBoard{ID: "b"})))
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, lead, post.NewRoom{ID: "dev", Board: "b", Roster: []string{"codex/ops", "codex/gpt-b", "claude-code/rev"}})))
	must[post.Name](t)(firstOf(s.AddName(ctx, alice, "b", post.NewName{Name: "codex/ops"})))
	must[post.Name](t)(s.Claim(ctx, ops, "b", post.ClaimRequest{Name: "ops"}))
	join(t, s, ops, "dev", "ops")
	join(t, s, ops2, "dev", "gpt-b")
	sub := post.Identity{Harness: "claude-code", Session: "95d3e5c1-1111.haiku-a", Node: "laptop"}
	join(t, s, sub, "dev", "")
	m := say(t, s, alice, "dev", "@codex/ops hi")
	seen(t, s, ops, "dev", m.ID)
	failed(t, s, ops2, "dev", 0, "codex queue exited with status 1: direct app-server input is not allowed for multi-agent v2 sub-agents")

	cs := must[[]post.Check](t)(s.Check(ctx, "dev"))
	type want struct {
		member                       string
		rostered, joined, top, ready bool
		delivery, claimed            string
	}
	got := []want{}
	for _, c := range cs {
		got = append(got, want{c.Member, c.Rostered, c.Joined, c.TopLevel, c.Ready, c.Delivery, c.Claimed})
	}
	if w := []want{
		{"codex/ops", true, true, true, true, post.CheckDelivered, post.ClaimedCarrier},
		{"codex/gpt-b", true, true, false, false, post.CheckUndeliverable, ""},
		{"claude-code/rev", true, false, true, false, "", ""},
		{sub.Harness + "/" + sub.Session, false, true, false, false, post.CheckUntested, ""},
	}; !slices.Equal(got, w) {
		t.Errorf("checks =\n%+v\nwant\n%+v", got, w)
	}
	if cs[0].Carrier == "" || cs[0].Delivered == "" || !cs[0].Present || cs[2].Carrier != "" || cs[1].Failure == nil {
		t.Errorf("checks = %+v", cs)
	}

	// Another session that takes the name makes the member not ready.
	must[post.Name](t)(s.Claim(ctx, ops2, "b", post.ClaimRequest{Name: "ops", Take: true}))
	if c := must[[]post.Check](t)(s.Check(ctx, "dev"))[0]; c.Claimed != post.ClaimedOther || c.Ready {
		t.Errorf("check after the take = %+v", c)
	}
	_, err := s.Check(ctx, "nope")
	wantKind(t, "Check of no room", err, post.NotFound)
}

// A member for which a message waited unread for a day is removed, and the
// room's creator's member is told.
func TestExpire(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, lead, post.NewRoom{ID: "dev"})))
	must[post.Room](t)(firstOf(s.CreateRoom(ctx, alice, post.NewRoom{ID: "solo"})))
	join(t, s, lead, "dev", "lead")
	join(t, s, ops, "dev", "ops")
	join(t, s, ops2, "dev", "gpt-b")
	join(t, s, ops, "solo", "ops")
	say(t, s, bob, "dev", "@codex/ops hi")
	m := say(t, s, bob, "dev", "@codex/gpt-b hi")
	seen(t, s, ops2, "dev", m.ID)
	say(t, s, bob, "solo", "@codex/ops hi")
	c.advance(Expiry - time.Minute)
	if err := s.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if ms := must[[]post.Member](t)(s.Members(ctx, "dev")); len(ms) != 3 {
		t.Fatalf("members before a day = %+v", ms)
	}
	c.advance(2 * time.Minute)
	if err := s.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range must[[]post.Member](t)(s.Members(ctx, "dev")) {
		names = append(names, m.Member)
	}
	if !slices.Equal(names, []string{"claude-code/lead", "codex/gpt-b"}) {
		t.Errorf("members after a day = %v", names)
	}
	if got, want := notices(messagesAfter(t, s, "dev", m.ID)), []notice{
		{"agora/delivery/delivery", "@claude-code/lead codex/ops left the room: nothing was delivered to it for 24 hours\n", []string{"claude-code/lead"}},
	}; !sameNotices(got, want) {
		t.Errorf("notices = %+v, want %+v", got, want)
	}
	// Without the creator's member, the notice mentions no one.
	if got := notices(messagesAfter(t, s, "solo", 1)); len(got) != 1 || len(got[0].mentions) != 0 || got[0].body != "codex/ops left the room: nothing was delivered to it for 24 hours\n" {
		t.Errorf("notices in solo = %+v", got)
	}
	if ms := must[[]post.Member](t)(s.Members(ctx, "solo")); len(ms) != 0 {
		t.Errorf("members of solo = %+v", ms)
	}
}

// RunExpire removes the members that expired at once, then as time passes,
// until it is stopped.
func TestRunExpire(t *testing.T) {
	s, c := openStopped(t)
	ctx, stop := context.WithCancel(context.Background())
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	say(t, s, bob, "dev", "@codex/ops hi")
	c.advance(Expiry + time.Minute)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.RunExpire(ctx, t.Errorf)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for len(must[[]post.Member](t)(s.Members(context.Background(), "dev"))) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the member that expired is still there")
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	<-done
}
