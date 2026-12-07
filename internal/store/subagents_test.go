package store

import (
	"context"
	"slices"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

var (
	coordinator = post.Identity{Harness: "claude-code", Session: "1a2b3c4d-0000-4000-8000-000000000009", Node: "laptop"}
	haikuA      = post.Identity{Harness: "claude-code", Session: coordinator.Session + ".haiku-a", Node: "laptop"}
	haikuB      = post.Identity{Harness: "claude-code", Session: coordinator.Session + ".haiku-b", Node: "laptop"}
)

// TestStartsSQL checks the conditions of starts.go against
// post.StartsSession.
func TestStartsSQL(t *testing.T) {
	s, _ := open(t)
	sessions := []string{haikuA.Session, haikuB.Session, coordinator.Session, coordinator.Session + ".a.haiku-a", "e2e.haiku-a", "e2e", "v1.2"}
	prefixes := append([]string{"1a2b3c4d.haiku-a", "1a2b.haiku-a", "1a2b3c4d.haiku", "1a2b3c4d", ".haiku-a", "e2e.haiku-a", "e2e", "1a2b3c4d.a.haiku-a",
		"1a2b3c4d-0000-4000-8000-000000000009.haiku-a", "1a2b3c4d-0000-4000-8000-000000000009.haiku-a-x", "v1.2", "v1.3"}, sessions...)
	for _, session := range sessions {
		for _, prefix := range prefixes {
			want := post.StartsSession(prefix, session)
			starts, startsArgs := startsSQL("s", prefix)
			started, startedArgs := startedSQL("p", session)
			var a, b bool
			if err := s.db.QueryRow("SELECT "+starts+" FROM (SELECT ? AS s)", append(startsArgs, session)...).Scan(&a); err != nil {
				t.Fatal(err)
			}
			if err := s.db.QueryRow("SELECT "+started+" FROM (SELECT ? AS p)", append(startedArgs, prefix)...).Scan(&b); err != nil {
				t.Fatal(err)
			}
			if a != want || b != want {
				t.Errorf("start %q of %q: startsSQL %v, startedSQL %v, want %v", prefix, session, a, b, want)
			}
		}
	}
}

func TestSubagentAuthorFilter(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	byParent := newThread(t, s, coordinator, "Plan", "x")
	byA := newThread(t, s, haikuA, "A", "x")
	byB := newThread(t, s, haikuB, "B", "x")
	ts := must[[]post.Thread](t)(s.List(ctx, "b", post.Filter{Limit: 10}))
	var authors []string
	for _, th := range ts {
		authors = append(authors, th.Author)
	}
	if want := []string{"claude-code/1a2b3c4d.haiku-b@laptop", "claude-code/1a2b3c4d.haiku-a@laptop", "claude-code/1a2b3c4d@laptop"}; !slices.Equal(authors, want) {
		t.Errorf("authors = %v, want %v", authors, want)
	}
	for author, want := range map[string][]int64{
		"claude-code/1a2b3c4d.haiku-a": {byA},
		"claude-code/1a2b.haiku-b":     {byB},
		"claude-code/1a2b3c4d":         {byB, byA, byParent},
		"claude-code/1a2b3c4d.haiku":   nil,
	} {
		if got := listIDs(t, s, author); !slices.Equal(got, want) {
			t.Errorf("List(--author %s) = %v, want %v", author, got, want)
		}
	}
	// A name that adopted the subagent, given as it is displayed.
	n, _, err := s.AddName(ctx, alice, "b", post.NewName{Name: "claude-code/ops", Adopt: []string{"claude-code/1a2b3c4d.haiku-b"}})
	if err != nil || !slices.Equal(n.Adopted, []string{"claude-code/" + haikuB.Session}) {
		t.Fatalf("AddName --adopt claude-code/1a2b3c4d.haiku-b = %+v, %v", n, err)
	}
	if got := listIDs(t, s, "claude-code/1a2b3c4d.haiku-b"); !slices.Equal(got, []int64{byB}) {
		t.Errorf("List(--author claude-code/1a2b3c4d.haiku-b) after adopting = %v", got)
	}
}

func listIDs(t *testing.T, s *Store, author string) []int64 {
	t.Helper()
	ts := must[[]post.Thread](t)(s.List(context.Background(), "b", post.Filter{Author: author, Limit: 10}))
	var out []int64
	for _, th := range ts {
		out = append(out, th.ID)
	}
	return out
}

func TestSubagentMentions(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	newThread(t, s, haikuA, "A's", "x")
	// Readers start at the board's newest post.
	unreadIDs(t, s, ctx, haikuB, post.UnreadRequest{})
	unreadIDs(t, s, ctx, coordinator, post.UnreadRequest{})
	toA := newThread(t, s, alice, "For A", "@claude-code/1a2b3c4d.haiku-a check it")
	toB := newThread(t, s, alice, "For B", "@claude-code/1a2b3c4d.haiku-b check it")
	toAll := newThread(t, s, alice, "For all of them", "@claude-code/1a2b3c4d check it")
	for _, c := range []struct {
		who  post.Identity
		want []int64
	}{
		{haikuA, []int64{toA, toAll}},
		{haikuB, []int64{toB, toAll}},
		{coordinator, []int64{toAll}},
	} {
		if got := unreadIDs(t, s, ctx, c.who, post.UnreadRequest{ToMe: true, Peek: true}); !slices.Equal(got, c.want) {
			t.Errorf("posts to %s = %v, want %v", c.who.Author(), got, c.want)
		}
	}
	// A name that adopts the subagent gets what was for it.
	n, _, err := s.AddName(ctx, alice, "b", post.NewName{Name: "claude-code/ops", Adopt: []string{"1a2b3c4d.haiku-a"}})
	if err != nil || !slices.Equal(n.Pending, []int64{toA, toAll}) {
		t.Errorf("AddName --adopt 1a2b3c4d.haiku-a = %+v, %v", n, err)
	}
}

func TestSubagentRoomMembers(t *testing.T) {
	s, _ := open(t)
	room(t, s, "dev")
	a := join(t, s, haikuA, "dev", "")
	b := join(t, s, haikuB, "dev", "")
	p := join(t, s, coordinator, "dev", "")
	if a.Member != "claude-code/1a2b3c4d.haiku-a" || b.Member != "claude-code/1a2b3c4d.haiku-b" || p.Member != "claude-code/1a2b3c4d" {
		t.Errorf("members = %s, %s, %s", a.Member, b.Member, p.Member)
	}
	m := say(t, s, haikuA, "dev", "@claude-code/1a2b3c4d.haiku-b over to you")
	if m.Author != "claude-code/1a2b3c4d.haiku-a@laptop" {
		t.Errorf("message's author = %s", m.Author)
	}
	if _, got, _ := roomUnreadIDs(t, s, haikuB, "dev", false); !slices.Equal(got, []int64{m.ID}) {
		t.Errorf("unread of claude-code/1a2b3c4d.haiku-b = %v", got)
	}
	if _, got, _ := roomUnreadIDs(t, s, coordinator, "dev", false); len(got) != 0 {
		t.Errorf("unread of claude-code/1a2b3c4d = %v", got)
	}
}

// TestAdoptSubagentsParent adopts a session whose subagents wrote and read on
// the board, by its session as it is displayed and in full, though both
// start the subagents' sessions too.
func TestAdoptSubagentsParent(t *testing.T) {
	ctx := context.Background()
	for _, adopt := range []string{"claude-code/1a2b3c4d", "claude-code/" + coordinator.Session, coordinator.Session} {
		s, _ := open(t)
		newThread(t, s, coordinator, "Plan", "x")
		newThread(t, s, haikuA, "A", "x")
		unreadIDs(t, s, ctx, haikuB, post.UnreadRequest{})
		n, _, err := s.AddName(ctx, alice, "b", post.NewName{Name: "claude-code/lead", Adopt: []string{adopt}})
		if err != nil || !slices.Equal(n.Adopted, []string{"claude-code/" + coordinator.Session}) {
			t.Errorf("AddName --adopt %s = %+v, %v", adopt, n, err)
		}
	}
	// Two sessions displayed alike are still several.
	s, _ := open(t)
	newThread(t, s, coordinator, "Plan", "x")
	newThread(t, s, post.Identity{Harness: "claude-code", Session: "1a2b3c4d-1111-4000-8000-000000000001", Node: "laptop"}, "Other", "x")
	if n, _, err := s.AddName(ctx, alice, "b", post.NewName{Name: "claude-code/lead", Adopt: []string{"claude-code/1a2b3c4d"}}); err == nil {
		t.Errorf("AddName --adopt claude-code/1a2b3c4d of two = %+v", n)
	}
}
