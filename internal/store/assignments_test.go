package store

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

func marked(t *testing.T, s *Store, who post.Identity, id int64, marks ...string) post.Marked {
	t.Helper()
	return must[post.Marked](t)(s.Mark(context.Background(), who, "b", id, post.MarkRequest{Marks: marks}))
}

// words returns the marks of key, as agora mark takes them.
func words(ms []post.Mark, key string) string {
	var out []string
	for _, m := range ms {
		if m.Key == key {
			out = append(out, m.Mark)
		}
	}
	return strings.Join(out, " ")
}

// An assignee is kept as a mention writes it, without @; a due's time as an
// RFC 3339 time in the server's offset, at most one per post.
func TestAssignmentMarks(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	must[post.Board](t)(firstOf(s.CreateBoard(ctx, alice, post.NewBoard{ID: "b"})))
	p := newThread(t, s, alice, "Audit", "x")
	m := marked(t, s, alice, p, "assignee:@codex/ops", "assignee:claude-code/95d3e5c1", "due:+25m")
	if got := words(m.Marks, post.KeyAssignee); got != "assignee:codex/ops assignee:claude-code/95d3e5c1" {
		t.Errorf("assignees = %q", got)
	}
	if got := words(m.Marks, post.KeyDue); got != "due:2026-12-04T10:25:00+01:00" {
		t.Errorf("due = %q", got)
	}
	// Another due replaces it, kept in the server's offset; a past one is
	// allowed.
	c.advance(time.Hour)
	m = marked(t, s, alice, p, "due:2026-12-04T08:30:00Z")
	if got := words(m.Marks, post.KeyDue); got != "due:2026-12-04T09:30:00+01:00" {
		t.Errorf("due = %q", got)
	}
	m = must[post.Marked](t)(s.Mark(ctx, alice, "b", p, post.MarkRequest{Marks: []string{"due:2026-12-04T09:30:00+01:00"}, Undo: true}))
	if got := words(m.Marks, post.KeyDue); got != "" {
		t.Errorf("due taken back = %q", got)
	}
	for _, bad := range []string{"assignee:codex", "assignee:@codex", "assignee:codex/ops.", "assignee:Codex/ops", "due:tomorrow", "due:+5", "due:2026-12-04"} {
		_, err := s.Mark(ctx, alice, "b", p, post.MarkRequest{Marks: []string{bad}})
		wantKind(t, bad, err, post.Invalid)
	}
	_, err := s.Mark(ctx, alice, "b", p, post.MarkRequest{Marks: []string{"due:+1h", "due:+2h"}})
	wantKind(t, "two dues", err, post.Invalid)
}

// boardRoom binds a room dev to board b, created by creator, which members
// join, each with the name after it, in order.
func boardRoom(t *testing.T, s *Store, creator post.Identity, members ...any) {
	t.Helper()
	must[post.Room](t)(firstOf(s.CreateRoom(context.Background(), creator, post.NewRoom{ID: "dev", Board: "b"})))
	for i := 0; i < len(members); i += 2 {
		join(t, s, members[i].(post.Identity), "dev", members[i+1].(string))
	}
}

// Rule 4: a new assignee mark that names a member's reader, given by
// another, says an assignment; a reply to the post and a version of it
// reach the assignee, by rules 1 and 2.
func TestAssignmentEvents(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	boardRoom(t, s, claude, codex, "ops", alice, "")
	p := newThread(t, s, alice, "Audit the citations of section 3", "the work")
	n := lastID(t, s)
	marked(t, s, alice, p, "assignee:codex/019a", "status:active")
	want := []event{{p, 1, "codex/ops", "@codex/ops board b: #1 by human/alice, assigned to codex/019a by human/alice · “Audit the citations of section 3”"}}
	if got := eventsAfter(t, s, n); !slices.Equal(got, want) {
		t.Fatalf("events = %+v\nwant %+v", got, want)
	}
	if body := messagesAfter(t, s, "dev", n)[0].Body; !strings.HasSuffix(body, "\nagora show 1 --board b · if it needs an answer: agora reply 1 --board b\n") {
		t.Errorf("body = %q", body)
	}
	// Giving it again gives nothing new; giving it oneself, or one that
	// names nobody in the room, says nothing; imports and undo neither.
	n = lastID(t, s)
	marked(t, s, alice, p, "assignee:@codex/019a")
	marked(t, s, codex, p, "assignee:codex/019a2b3c-0000")
	marked(t, s, alice, p, "assignee:codex/gpt-b")
	x := newThread(t, s, alice, "Other", "x")
	doc := post.NewDocument()
	doc.Agora = post.DocumentKind
	doc.Marks = []post.DocMark{{Post: x, Mark: "assignee:codex/019a"}}
	imported := must[post.Imported](t)(s.Import(ctx, alice, "b", post.ImportRequest{Document: doc}))
	must[post.Undone](t)(s.Undo(ctx, alice, "b", imported.Change.ID))
	if got := eventsAfter(t, s, n); len(got) != 0 {
		t.Errorf("events = %+v", got)
	}
	// A reply to the assigned post is for its assignee, as for its author;
	// a version of it concerns it.
	r := reply(t, s, claude, p, "a question about the work")
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].post != r || got[0].mentions != "codex/ops human/alice" {
		t.Errorf("events of a reply = %+v", got)
	}
	u, _, _ := roomUnreadIDs(t, s, codex, "dev", false)
	seen(t, s, codex, "dev", u.Upto)
	n = lastID(t, s)
	edited(t, s, alice, p, post.Edit{Body: ptr("the work, better said")})
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].post != p || got[0].version != 2 || got[0].mentions != "codex/ops" {
		t.Errorf("events of a version = %+v", got)
	}
	// An assignment says the post's latest version.
	seen(t, s, codex, "dev", lastID(t, s))
	q := newThread(t, s, alice, "Second", "x")
	edited(t, s, alice, q, post.Edit{Body: ptr("y")})
	n = lastID(t, s)
	marked(t, s, alice, q, "assignee:codex/019a")
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].version != 2 {
		t.Errorf("events = %+v", got)
	}
}

// An assignee of a name names the name, and of a prefix the sessions that
// start with it, but not one that a name adopted, which its name is.
func TestAssigneeReaders(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	must[post.Name](t)(firstOf(s.AddName(ctx, alice, "b", post.NewName{Name: "codex/ops"})))
	must[post.Name](t)(s.Claim(ctx, codex, "b", post.ClaimRequest{Name: "ops"}))
	boardRoom(t, s, alice, codex, "gpt-a", claude, "")
	p := newThread(t, s, alice, "Work", "x")
	for _, c := range []struct{ assignee, mentions string }{
		{"codex/ops", "codex/gpt-a"},
		{"codex/op", ""},
		{"claude-code/95d3", "claude-code/95d3e5c1-1111"},
		// Each mark says its own, whatever waits for the reader.
		{"claude-code/95d3e5c1-1111", "claude-code/95d3e5c1-1111"},
	} {
		n := lastID(t, s)
		marked(t, s, alice, p, "assignee:"+c.assignee)
		var got []string
		for _, e := range eventsAfter(t, s, n) {
			got = append(got, e.mentions)
		}
		if strings.Join(got, " ") != c.mentions {
			t.Errorf("assignee:%s says to %q, want %q", c.assignee, got, c.mentions)
		}
	}
	// --mine: the reader's posts, a name's for its carrier.
	st := must[[]post.Status](t)(s.Status(ctx, codex, "b", post.StatusRequest{Mine: true}))
	if len(st) != 1 || st[0].ID != p {
		t.Errorf("codex's status = %+v", st)
	}
	st = must[[]post.Status](t)(s.Status(ctx, post.Identity{Harness: "codex", Session: "019f0000", Node: "x"}, "b", post.StatusRequest{Mine: true}))
	if len(st) != 0 {
		t.Errorf("another codex's status = %+v", st)
	}
}

// Rule 5: at a due's time, unfinished work says overdue work to its
// assignees and whoever set the due, once.
func TestOverdueWork(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	must[post.Board](t)(firstOf(s.CreateBoard(ctx, alice, post.NewBoard{ID: "b"})))
	boardRoom(t, s, lead, codex, "ops", claude, "", lead, "lead", alice, "")
	p := newThread(t, s, lead, "Audit the citations of section 3", "the work")
	marked(t, s, lead, p, "assignee:codex/019a", "assignee:codex/gpt-b")
	marked(t, s, alice, p, "due:+40m")
	c.advance(20 * time.Minute)
	r := reply(t, s, codex, p, "half done")
	done := newThread(t, s, lead, "Done work", "x")
	marked(t, s, lead, done, "assignee:codex/019a", "due:+30m", "status:done")
	late := newThread(t, s, lead, "Late", "x")
	marked(t, s, lead, late, "assignee:codex/019a", "due:2026-12-04T09:00:00+01:00")
	ended := newThread(t, s, lead, "Taken back", "x")
	marked(t, s, lead, ended, "assignee:codex/019a", "due:+10m")
	must[post.Marked](t)(s.Mark(ctx, lead, "b", ended, post.MarkRequest{Marks: []string{"due"}, Undo: true}))
	cet := time.FixedZone("CET", 3600)
	n := lastID(t, s)
	next := must[time.Time](t)(s.SayDue(ctx))
	if got := eventsAfter(t, s, n); len(got) != 0 || !next.Equal(time.Date(2026, 12, 4, 10, 40, 0, 0, cet)) {
		t.Errorf("before its time: events %+v, next %v", got, next)
	}
	c.advance(25 * time.Minute)
	next = must[time.Time](t)(s.SayDue(ctx))
	got := eventsAfter(t, s, n)
	want := []event{{p, 1, "codex/ops human/alice", "@codex/ops @human/alice board b: #1 by claude-code/5f3e9a10, overdue since 10:40 · “Audit the citations of section 3”"}}
	if !slices.Equal(got, want) || !next.Equal(time.Date(2026, 12, 4, 10, 50, 0, 0, cet)) {
		t.Fatalf("events = %+v, next %v\nwant %+v", got, next, want)
	}
	lines := strings.Split(messagesAfter(t, s, "dev", n)[0].Body, "\n")
	if len(lines) != 4 || lines[1] != "assignees: codex/019a replied #"+itoa(r)+" at 10:20, active 10:20; codex/gpt-b no reply, inactive" ||
		lines[2] != "agora status 1 --board b · if it needs an answer: agora reply 1 --board b" {
		t.Errorf("body = %q", lines)
	}
	// Once.
	n = lastID(t, s)
	must[time.Time](t)(s.SayDue(ctx))
	if got := eventsAfter(t, s, n); len(got) != 0 {
		t.Errorf("again: %+v", got)
	}
	// A due given at its time is said at once, the next time.
	marked(t, s, lead, done, "status:active")
	marked(t, s, lead, done, "due:+0s")
	must[time.Time](t)(s.SayDue(ctx))
	if got := eventsAfter(t, s, n); len(got) != 1 || got[0].post != done || got[0].mentions != "codex/ops claude-code/lead" {
		t.Errorf("events = %+v", got)
	}
}

// The due set by a member whose reader isn't an assignee, and work
// finished by its thread's resolution.
func TestOverdueResolved(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	must[post.Board](t)(firstOf(s.CreateBoard(ctx, alice, post.NewBoard{ID: "b"})))
	boardRoom(t, s, lead, codex, "ops")
	p := newThread(t, s, alice, "Resolved", "x")
	marked(t, s, alice, p, "assignee:codex/019a", "due:+5m")
	must[post.Thread](t)(s.ChangeThread(ctx, alice, "b", p, post.ThreadChange{State: ptr(post.StateResolved)}))
	c.advance(10 * time.Minute)
	n := lastID(t, s)
	must[time.Time](t)(s.SayDue(ctx))
	if got := eventsAfter(t, s, n); len(got) != 0 {
		t.Errorf("events = %+v", got)
	}
	st := must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{}))
	if len(st) != 0 {
		t.Errorf("status = %+v", st)
	}
	st = must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{All: true}))
	if len(st) != 1 || st[0].State != post.WorkFinished || st[0].ThreadState != post.StateResolved {
		t.Errorf("status --all = %+v", st)
	}
}

// RunDue says overdue work whose time came while it didn't run, at once.
func TestRunDue(t *testing.T) {
	s, c := openStopped(t)
	ctx, cancel := context.WithCancel(context.Background())
	must[post.Board](t)(firstOf(s.CreateBoard(ctx, alice, post.NewBoard{ID: "b"})))
	boardRoom(t, s, lead, codex, "ops")
	p := newThread(t, s, alice, "Work", "x")
	marked(t, s, alice, p, "assignee:codex/019a", "due:+5m")
	c.advance(10 * time.Minute)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		s.RunDue(ctx, func(format string, args ...any) { t.Errorf(format, args...) })
	}()
	deadline := time.Now().Add(10 * time.Second)
	for len(eventsAfter(t, s, 0)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-stopped
	if got := eventsAfter(t, s, 0); len(got) != 1 || got[0].post != p {
		t.Errorf("events = %+v", got)
	}
}

// Status shows each assignee's replies and last activity, the reviews and
// votes of earlier versions, by due, then by id.
func TestStatus(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	must[post.Board](t)(firstOf(s.CreateBoard(ctx, alice, post.NewBoard{ID: "b"})))
	boardRoom(t, s, lead, codex, "ops")
	other := post.Identity{Harness: "codex", Session: "019f9999-0000", Node: "gpu"}
	p := newThread(t, s, lead, "Audit", "the work") // 10:00
	q := newThread(t, s, lead, "Second", "x")       // 10:00
	plain := newThread(t, s, lead, "Without", "x")  // 10:00
	marked(t, s, lead, p, "assignee:codex/019a", "assignee:@codex/gpt-b", "due:+2h")
	marked(t, s, lead, q, "assignee:codex/019a", "due:+1h")
	marked(t, s, lead, plain, "assignee:codex/019f")
	must[post.Voted](t)(s.Vote(ctx, alice, "b", p, post.Vote{Vote: post.VoteUp}))
	c.advance(5 * time.Minute)
	r1 := reply(t, s, codex, p, "first")        // 10:05
	review := reply(t, s, other, p, "a review") // 10:05
	marked(t, s, other, review, "reviews:#"+itoa(p))
	c.advance(5 * time.Minute)
	edited(t, s, lead, p, post.Edit{Body: ptr("the work, changed")}) // 10:10, v2
	must[post.Voted](t)(s.Vote(ctx, codex, "b", p, post.Vote{Vote: post.VoteDown}))
	c.advance(5 * time.Minute)
	r2 := reply(t, s, codex, r1, "second") // 10:15
	c.advance(5 * time.Minute)
	edited(t, s, codex, r2, post.Edit{Body: ptr("second, fixed")}) // 10:20
	c.advance(5 * time.Minute)
	say(t, s, codex, "dev", "working on it") // 10:25

	st := must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{}))
	var ids []int64
	for _, x := range st {
		ids = append(ids, x.ID)
	}
	if !slices.Equal(ids, []int64{q, p, plain}) {
		t.Fatalf("status's posts = %v", ids)
	}
	a := st[1]
	if a.Title != "Audit" || a.Opening != "" || a.State != post.WorkOpen || a.Due == nil || *a.Due != "2026-12-04T12:00:00+01:00" ||
		a.Version != 2 || a.Edited == nil || *a.Edited != "2026-12-04T10:10:00+01:00" || a.ThreadState != post.StateOpen ||
		a.Votes != (post.StatusVotes{Up: 1, Down: 1, Earlier: 1}) {
		t.Errorf("status = %+v", a)
	}
	if len(a.Reviews) != 1 || a.Reviews[0] != (post.Review{Post: review, Author: "codex/019f9999@gpu", Created: "2026-12-04T10:05:00+01:00", On: 1}) {
		t.Errorf("reviews = %+v", a.Reviews)
	}
	if len(a.Assignees) != 2 {
		t.Fatalf("assignees = %+v", a.Assignees)
	}
	ops, gptB := a.Assignees[0], a.Assignees[1]
	if ops.Assignee != "codex/019a" || !slices.Equal(ops.Replies, []int64{r1, r2}) || *ops.Replied != "2026-12-04T10:15:00+01:00" ||
		*ops.Active != "2026-12-04T10:25:00+01:00" || ops.Activity != post.ActivityMessage || ops.Given.Author != "claude-code/5f3e9a10@laptop" {
		t.Errorf("codex/019a = %+v", ops)
	}
	if gptB.Assignee != "codex/gpt-b" || len(gptB.Replies) != 0 || gptB.Replied != nil || gptB.Active != nil || gptB.Activity != "" {
		t.Errorf("codex/gpt-b = %+v", gptB)
	}
	now := time.Date(2026, 12, 4, 10, 30, 0, 0, time.FixedZone("CET", 3600))
	if got := post.AssigneesLine(a.Assignees, now); got != "assignees: codex/019a replied #"+itoa(r2)+" at 10:15, active 10:25; codex/gpt-b no reply, inactive" {
		t.Errorf("line = %q", got)
	}
	// The latest activity of a reader's own: an edit, then a post.
	if w := st[2].Assignees[0]; w.Activity != post.ActivityPost || *w.Active != "2026-12-04T10:05:00+01:00" {
		t.Errorf("codex/019f = %+v", w)
	}
	edited(t, s, other, review, post.Edit{Body: ptr("a review, again")})
	st = must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{Post: plain}))
	if w := st[0].Assignees[0]; w.Activity != post.ActivityEdit || *w.Active != "2026-12-04T10:25:00+01:00" {
		t.Errorf("codex/019f = %+v", w)
	}

	// Overdue, by its due; filtered by assignee; finished with --all.
	c.advance(time.Hour)
	st = must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{Assignee: "@codex/019a"}))
	if len(st) != 2 || st[0].ID != q || st[0].State != post.WorkOverdue || st[1].State != post.WorkOpen {
		t.Errorf("status --assignee = %+v", st)
	}
	marked(t, s, lead, q, "status:done")
	if st := must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{Assignee: "codex/019a"})); len(st) != 1 {
		t.Errorf("status without the finished = %+v", st)
	}
	if st := must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{Assignee: "codex/019a", All: true})); len(st) != 2 || st[0].State != post.WorkFinished {
		t.Errorf("status --all = %+v", st)
	}
	// A post alone, whatever its marks; a reply has an opening.
	st = must[[]post.Status](t)(s.Status(ctx, post.Identity{}, "b", post.StatusRequest{Post: r1}))
	if len(st) != 1 || st[0].Title != "" || st[0].Opening != "“first”" || st[0].State != post.WorkOpen || len(st[0].Assignees) != 0 {
		t.Errorf("status of a reply = %+v", st)
	}
	_, err := s.Status(ctx, post.Identity{}, "b", post.StatusRequest{Post: 99})
	wantKind(t, "status of no post", err, post.NotFound)
	_, err = s.Status(ctx, post.Identity{}, "b", post.StatusRequest{Mine: true})
	wantKind(t, "mine without an identity", err, post.Invalid)
	_, err = s.Status(ctx, codex, "b", post.StatusRequest{Mine: true, Assignee: "codex/x"})
	wantKind(t, "mine and assignee", err, post.Invalid)
	_, err = s.Status(ctx, codex, "b", post.StatusRequest{Assignee: "codex"})
	wantKind(t, "a harness alone", err, post.Invalid)
	_, err = s.Status(ctx, codex, "nope", post.StatusRequest{})
	wantKind(t, "no board", err, post.NotFound)
}

// The map neither shows assignee nor due, nor lists them without effect,
// and an import keeps a post's due.
func TestAssignmentsExplored(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	p := newThread(t, s, alice, "Work", "x")
	marked(t, s, alice, p, "assignee:codex/ops", "due:2026-12-24T18:00:00+01:00")
	doc := post.NewDocument()
	doc.Agora = post.DocumentKind
	doc.Marks = []post.DocMark{{Post: p, Mark: "due:2026-12-25T18:00:00+01:00"}, {Post: p, Mark: "assignee:codex/gpt-b"}}
	imported := must[post.Imported](t)(s.Import(ctx, alice, "b", post.ImportRequest{Document: doc}))
	if len(imported.Kept.Marks) != 1 || imported.Kept.Marks[0].Mark != "due:2026-12-25T18:00:00+01:00" || len(imported.Added.Marks) != 1 {
		t.Errorf("imported = %+v", imported)
	}
}
