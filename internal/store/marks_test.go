package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/testdir"
)

func ptr(s string) *string { return &s }

// marker marks and takes back on board b, as who.
type marker struct {
	t   *testing.T
	s   *Store
	who post.Identity
}

func (m marker) give(id int64, marks ...string) post.Marked {
	m.t.Helper()
	return must[post.Marked](m.t)(m.s.Mark(context.Background(), m.who, "b", id, post.MarkRequest{Marks: marks}))
}

func (m marker) undo(id int64, marks ...string) post.Marked {
	m.t.Helper()
	return must[post.Marked](m.t)(m.s.Mark(context.Background(), m.who, "b", id, post.MarkRequest{Marks: marks, Undo: true}))
}

// say gives a mark with a title and a sentence.
func (m marker) say(id int64, mark, title, text string) post.Marked {
	m.t.Helper()
	return must[post.Marked](m.t)(m.s.Mark(context.Background(), m.who, "b", id, post.MarkRequest{Marks: []string{mark}, Title: &title, Text: &text}))
}

func (m marker) typ(ids ...string) {
	m.t.Helper()
	for _, id := range ids {
		if _, _, err := m.s.SetType(context.Background(), m.who, "b", id, post.TypeChange{}); err != nil {
			m.t.Fatal(err)
		}
	}
}

// names writes marks as KEY:VALUE|TITLE|TEXT, with what is empty left out.
func names(ms []post.Mark) []string {
	out := []string{}
	for _, m := range ms {
		s := m.Mark
		if m.Title != "" || m.Text != "" {
			s += "|" + m.Title
		}
		if m.Text != "" {
			s += "|" + m.Text
		}
		out = append(out, s)
	}
	return out
}

func wantMarks(t *testing.T, got []post.Mark, want ...string) {
	t.Helper()
	if n := names(got); !slices.Equal(n, append([]string{}, want...)) {
		t.Errorf("marks = %q, want %q", n, want)
	}
}

// board makes a board of n posts in one thread, and returns a marker.
func markBoard(t *testing.T, n int) (*Store, marker) {
	t.Helper()
	s, _ := open(t)
	root := newThread(t, s, codex, "T", "body")
	for i := 1; i < n; i++ {
		reply(t, s, claude, root, "a reply")
	}
	return s, marker{t, s, codex}
}

func TestMarks(t *testing.T) {
	s, m := markBoard(t, 6)
	ctx := context.Background()
	m.typ("pit", "gain")
	if _, _, err := s.SetStage(ctx, codex, "b", "mem-clock", post.StageChange{}); err != nil {
		t.Fatal(err)
	}
	p := must[post.Post](t)(s.Get(ctx, "b", 5))
	if p.Marks == nil || len(p.Marks) != 0 || p.Step != nil {
		t.Fatalf("a post without marks = %#v, %v", p.Marks, p.Step)
	}

	// The marks of a request are in its order, and the same one is given
	// once, also in one request.
	got := m.give(5, "succeed:#4", "succeed:3", "succeed:#4", "cat:pit", "stage:mem-clock", "status:active", "informs:#6", "part:#2")
	if got.ID != 5 || got.Thread != 1 {
		t.Errorf("marked = %+v", got)
	}
	all := []string{"succeed:#4", "succeed:#3", "cat:pit", "stage:mem-clock", "status:active", "informs:#6", "part:#2"}
	wantMarks(t, got.Marks, all...)
	k := got.Marks[0]
	if k.Post != 5 || k.Key != "succeed" || k.To == nil || *k.To != 4 || k.Word != "" || k.Refs == nil || k.Ended != nil ||
		k.Given.Author != "codex/019a2b3c@gpu" || k.Given.ID == 0 || k.Given.Time == "" || k.Given.Carrier != "" || k.Given.Model != "" {
		t.Errorf("a mark = %+v", k)
	}
	if c := got.Marks[2]; c.To != nil || c.Word != "pit" || c.Key != "cat" {
		t.Errorf("a cat mark = %+v", c)
	}
	// One request is one change.
	for _, x := range got.Marks {
		if x.Given.ID != k.Given.ID {
			t.Errorf("%s is of change %d, not %d", x.Mark, x.Given.ID, k.Given.ID)
		}
	}
	wantMarks(t, must[post.Post](t)(s.Get(ctx, "b", 5)).Marks, all...)
	wantMarks(t, must[post.Show](t)(s.Show(ctx, "b", 5)).Posts[4].Marks, all...)

	// Giving what the post has changes nothing, and is no change, whoever
	// gives it.
	changes := count(t, s, "SELECT count(*) FROM changes")
	wantMarks(t, marker{t, s, alice}.give(5, "succeed:#4", "cat:pit", "part:#2").Marks, all...)
	if n := count(t, s, "SELECT count(*) FROM changes"); n != changes {
		t.Errorf("giving what the post has recorded %d changes", n-changes)
	}

	// A post has one part, stage, status, and skip: another replaces it.
	got = marker{t, s, alice}.give(5, "part:#3", "status:done")
	wantMarks(t, got.Marks, "succeed:#4", "succeed:#3", "cat:pit", "stage:mem-clock", "informs:#6", "part:#3", "status:done")

	// Anyone takes back any mark, one of the marks of a key, and taking back
	// what a post lacks changes nothing.
	got = m.undo(5, "succeed:#4", "status", "reviews:#2", "supports")
	wantMarks(t, got.Marks, "succeed:#3", "cat:pit", "stage:mem-clock", "informs:#6", "part:#3")
	// Given again, it comes after the others.
	wantMarks(t, m.give(5, "succeed:#4").Marks, "succeed:#3", "cat:pit", "stage:mem-clock", "informs:#6", "part:#3", "succeed:#4")

	// What ended stays on record, with who ended it.
	every := must[[]post.Mark](t)(s.Marks(ctx, "b", 5, true))
	wantMarks(t, every, append(slices.Clone(all), "part:#3", "status:done", "succeed:#4")...)
	by := map[string]string{}
	for _, x := range every {
		if x.Ended != nil {
			by[x.Mark] += x.Ended.Author + " "
		}
	}
	for mark, who := range map[string]string{
		"succeed:#4": "codex/019a2b3c@gpu ", "status:active": "human/alice@laptop ", "part:#2": "human/alice@laptop ", "status:done": "codex/019a2b3c@gpu ",
	} {
		if by[mark] != who {
			t.Errorf("%s was ended by %q, want %q", mark, by[mark], who)
		}
	}
	if len(by) != 4 {
		t.Errorf("ended = %v", by)
	}

	// The board's marks, by post.
	m.give(2, "skip")
	wantMarks(t, must[[]post.Mark](t)(s.Marks(ctx, "b", 0, false)), "skip", "succeed:#3", "cat:pit", "stage:mem-clock", "informs:#6", "part:#3", "succeed:#4")
	wantMarks(t, must[[]post.Mark](t)(s.Marks(ctx, "b", 4, true)))
	if _, err := s.Marks(ctx, "b", 9, false); post.KindOf(err) != post.NotFound {
		t.Errorf("Marks of #9: %v", err)
	}
	if _, err := s.Marks(ctx, "nope", 0, false); post.KindOf(err) != post.NotFound {
		t.Errorf("Marks of no board: %v", err)
	}
}

func TestMarksWithTitles(t *testing.T) {
	s, m := markBoard(t, 4)
	ctx := context.Background()
	m.typ("pit", "gain")
	m.say(3, "cat:pit", "Lag", "Up to 100 ms (#2, #9, #3).")
	m.say(3, "cat:pit", "Noise", "")
	m.give(3, "cat:pit")
	got := m.say(3, "cat:gain", "Lag", "")
	wantMarks(t, got.Marks, "cat:pit|Lag|Up to 100 ms (#2, #9, #3).", "cat:pit|Noise", "cat:pit", "cat:gain|Lag")
	// A sentence's references are the other posts that exist, and none of
	// the post's own.
	if !slices.Equal(got.Marks[0].Refs, []int64{2}) {
		t.Errorf("refs = %v", got.Marks[0].Refs)
	}
	if show := must[post.Show](t)(s.Show(ctx, "b", 3)); len(show.Posts[2].Refs) != 0 || len(show.Backlinks) != 0 {
		t.Errorf("a sentence's references are the post's: %v, %v", show.Posts[2].Refs, show.Backlinks)
	}

	// Given again without a sentence, it keeps the one that it has.
	m.mark(3, post.MarkRequest{Marks: []string{"cat:pit"}, Title: ptr("Lag")})
	wantMarks(t, must[post.Post](t)(s.Get(ctx, "b", 3)).Marks, "cat:pit|Lag|Up to 100 ms (#2, #9, #3).", "cat:pit|Noise", "cat:pit", "cat:gain|Lag")
	// With another, it is replaced, also by an empty one.
	got = m.say(3, "cat:pit", "Lag", "Up to 90 ms.")
	wantMarks(t, got.Marks, "cat:pit|Noise", "cat:pit", "cat:gain|Lag", "cat:pit|Lag|Up to 90 ms.")
	got = m.say(3, "cat:pit", "Lag", "")
	wantMarks(t, got.Marks, "cat:pit|Noise", "cat:pit", "cat:gain|Lag", "cat:pit|Lag")

	// Taking back names one mark; naming several fails and takes none back.
	for _, r := range []post.MarkRequest{
		{Marks: []string{"cat:pit"}, Undo: true},
		{Marks: []string{"cat"}, Undo: true},
		{Marks: []string{"cat"}, Title: ptr("Lag"), Undo: true},
	} {
		_, err := s.Mark(ctx, codex, "b", 3, r)
		if post.KindOf(err) != post.Invalid || !strings.Contains(err.Error(), "several marks") || !strings.Contains(err.Error(), "cat:pit “Lag”") {
			t.Errorf("undo %+v = %v", r, err)
		}
	}
	_, err := s.Mark(ctx, codex, "b", 3, post.MarkRequest{Marks: []string{"cat"}, Title: ptr("Lag"), Undo: true})
	if err == nil || !strings.HasSuffix(err.Error(), "its title: cat:gain “Lag”, cat:pit “Lag”") {
		t.Errorf("the error lists others than those that are named: %v", err)
	}
	_, err = s.Mark(ctx, codex, "b", 3, post.MarkRequest{Marks: []string{"cat:gain", "cat:pit"}, Undo: true})
	if post.KindOf(err) != post.Invalid {
		t.Errorf("undo of one and of several = %v", err)
	}
	wantMarks(t, must[post.Post](t)(s.Get(ctx, "b", 3)).Marks, "cat:pit|Noise", "cat:pit", "cat:gain|Lag", "cat:pit|Lag")
	// With its title, an empty one for the one without.
	wantMarks(t, m.mark(3, post.MarkRequest{Marks: []string{"cat:pit"}, Title: ptr(""), Undo: true}).Marks, "cat:pit|Noise", "cat:gain|Lag", "cat:pit|Lag")
	wantMarks(t, m.mark(3, post.MarkRequest{Marks: []string{"cat:pit"}, Title: ptr("Noise"), Undo: true}).Marks, "cat:gain|Lag", "cat:pit|Lag")
	// Once it is the only one, its key and value do, or its key.
	wantMarks(t, m.undo(3, "cat:gain").Marks, "cat:pit|Lag")
	wantMarks(t, m.undo(3, "cat").Marks)

	// skip has a sentence, too.
	m.mark(4, post.MarkRequest{Marks: []string{"skip"}, Text: ptr("only a notice")})
	wantMarks(t, m.give(4, "skip").Marks, "skip||only a notice")
	wantMarks(t, m.mark(4, post.MarkRequest{Marks: []string{"skip"}, Text: ptr("a push")}).Marks, "skip||a push")
}

func (m marker) mark(id int64, r post.MarkRequest) post.Marked {
	m.t.Helper()
	return must[post.Marked](m.t)(m.s.Mark(context.Background(), m.who, "b", id, r))
}

func TestMarksRefused(t *testing.T) {
	s, m := markBoard(t, 3)
	ctx := context.Background()
	m.typ("pit")
	for _, c := range []struct {
		id   int64
		mark string
		kind post.Kind
		err  string
	}{
		{2, "succeed:#2", post.Invalid, "points to an earlier post"},
		{2, "succeed:#3", post.Invalid, "points to an earlier post"},
		{2, "part:#3", post.Invalid, "points to an earlier post"},
		{2, "informs:#2", post.Invalid, "another post"},
		{2, "informs:#9", post.Invalid, "no post #9"},
		{2, "cat:gain", post.Invalid, `no type "gain": agora types lists`},
		{2, "stage:pit", post.Invalid, `no stage "pit": agora stages lists`},
		{2, "nope", post.Invalid, "invalid mark"},
		{9, "cat:pit", post.NotFound, "no post #9"},
	} {
		// A request gives all of its marks or none.
		_, err := s.Mark(ctx, codex, "b", c.id, post.MarkRequest{Marks: []string{"informs:#1", c.mark}})
		if post.KindOf(err) != c.kind || !strings.Contains(fmt.Sprint(err), c.err) {
			t.Errorf("%s on #%d = %v (kind %d), want %q", c.mark, c.id, err, post.KindOf(err), c.err)
		}
	}
	if n := count(t, s, "SELECT count(*) FROM marks"); n != 0 {
		t.Errorf("refused requests gave %d marks", n)
	}
	// Another board's posts and types aren't this one's.
	if _, _, err := s.CreateBoard(ctx, alice, post.NewBoard{ID: "c"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Post(ctx, codex, "c", post.NewThread{Title: "T"}); err != nil {
		t.Fatal(err)
	}
	for _, mark := range []string{"cat:pit", "informs:#2"} {
		if _, err := s.Mark(ctx, codex, "c", 1, post.MarkRequest{Marks: []string{mark}}); post.KindOf(err) != post.Invalid {
			t.Errorf("%s on board c = %v", mark, err)
		}
	}
	if ts := must[[]post.Type](t)(s.Types(ctx, "c", true)); ts == nil || len(ts) != 0 {
		t.Errorf("board c's types = %#v", ts)
	}
}

func TestMarkingIsNoEdit(t *testing.T) {
	s, m := markBoard(t, 3)
	ctx := context.Background()
	m.typ("pit")
	must[post.Unread](t)(s.Unread(ctx, alice, "b", post.UnreadRequest{}))
	before := must[post.Show](t)(s.Show(ctx, "b", 1))
	yes := true
	must[post.Thread](t)(s.ChangeThread(ctx, alice, "b", 1, post.ThreadChange{Locked: &yes}))
	// Also in a locked thread, by one that isn't a person, and not the
	// post's author.
	m.who = claude
	m.say(1, "cat:pit", "Lag", "See #2.")
	must[post.Stepped](t)(s.SetStep(ctx, claude, "b", 1, post.StepChange{Title: ptr("Can it be set?")}))
	after := must[post.Show](t)(s.Show(ctx, "b", 1))
	a, b := before.Posts[0], after.Posts[0]
	if a.Edited != b.Edited || a.Versions != b.Versions || a.Title != b.Title || before.Thread.LastActivity != after.Thread.LastActivity {
		t.Errorf("marking edited the post: %+v", b)
	}
	u := must[post.Unread](t)(s.Unread(ctx, alice, "b", post.UnreadRequest{}))
	if len(u.Posts)+len(u.Edited) != 0 {
		t.Errorf("marking made posts unread: %+v", u)
	}
}

func TestMarksOfNames(t *testing.T) {
	s, _ := markBoard(t, 2)
	ctx := post.WithVia(context.Background(), post.Via{Model: "gpt-5.5-codex"})
	must[post.Name](t)(s.Claim(ctx, codex, "b", post.ClaimRequest{Name: "ops"}))
	got := must[post.Marked](t)(s.Mark(ctx, codex, "b", 2, post.MarkRequest{Marks: []string{"succeed:#1"}}))
	if g := got.Marks[0].Given; g.Author != "codex/ops@gpu" || g.Carrier != "codex/019a2b3c@gpu" || g.Model != "gpt-5.5-codex" {
		t.Errorf("given = %+v", g)
	}
	// Another session that names the name may not.
	ops := post.Identity{Harness: "codex", Session: "ops", Node: "laptop"}
	plain := context.Background()
	title := ptr("T")
	for what, err := range map[string]error{
		"mark":       second(s.Mark(plain, ops, "b", 2, post.MarkRequest{Marks: []string{"skip"}})),
		"undo":       second(s.Mark(plain, ops, "b", 2, post.MarkRequest{Marks: []string{"succeed"}, Undo: true})),
		"step":       second(s.SetStep(plain, ops, "b", 2, post.StepChange{Title: title})),
		"clear":      second(s.ClearStep(plain, ops, "b", 2)),
		"type":       third(s.SetType(plain, ops, "b", "pit", post.TypeChange{})),
		"stage":      third(s.SetStage(plain, ops, "b", "a", post.StageChange{})),
		"types rm":   second(s.RemoveType(plain, ops, "b", "pit")),
		"stages rm ": second(s.RemoveStage(plain, ops, "b", "a")),
	} {
		if post.KindOf(err) != post.Forbidden {
			t.Errorf("%s as a name that another session carries = %v", what, err)
		}
	}
	wantMarks(t, must[post.Post](t)(s.Get(plain, "b", 2)).Marks, "succeed:#1")
}

func TestDeletingAndMovingMarkedPosts(t *testing.T) {
	s, m := markBoard(t, 4)
	ctx := context.Background()
	m.typ("pit")
	other := newThread(t, s, codex, "Other", "body")
	m.give(3, "succeed:#2", "cat:pit")
	m.give(4, "succeed:#3", "informs:#2")
	m.give(2, "informs:#3")
	m.undo(2, "informs:#3")
	must[post.Stepped](t)(s.SetStep(ctx, codex, "b", 3, post.StepChange{Title: ptr("S")}))
	must[post.Stepped](t)(s.SetStep(ctx, codex, "b", 3, post.StepChange{Title: ptr("S2")}))

	// Moving changes neither.
	must[post.Moved](t)(s.Move(ctx, alice, "b", 3, post.Move{To: other}))
	p := must[post.Post](t)(s.Get(ctx, "b", 3))
	wantMarks(t, p.Marks, "succeed:#2", "cat:pit")
	if p.Thread != other || p.Step == nil || p.Step.Title != "S2" {
		t.Errorf("after the move = %+v", p)
	}

	// Deleting removes them, the marks that point to the post, and what
	// ended of either.
	must[post.Removed](t)(s.Delete(ctx, alice, "b", 3))
	wantMarks(t, must[[]post.Mark](t)(s.Marks(ctx, "b", 0, true)), "informs:#2")
	if n := count(t, s, "SELECT count(*) FROM steps"); n != 0 {
		t.Errorf("%d steps are left", n)
	}
	ts := must[[]post.Type](t)(s.Types(ctx, "b", false))
	if ts[0].Marks != 0 {
		t.Errorf("the type has %d marks", ts[0].Marks)
	}
	// What pointed to it can't be taken back, nor does that fail.
	wantMarks(t, m.undo(4, "succeed:#3").Marks, "informs:#2")
	if n := count(t, s, "SELECT count(*) FROM pragma_foreign_key_check"); n != 0 {
		t.Errorf("%d rows dangle", n)
	}
}

func TestSteps(t *testing.T) {
	s, m := markBoard(t, 4)
	ctx := context.Background()
	if got := must[post.Stepped](t)(s.Step(ctx, "b", 2)); got.ID != 2 || got.Thread != 1 || got.Step != nil {
		t.Errorf("no step = %+v", got)
	}
	got := must[post.Stepped](t)(s.SetStep(ctx, codex, "b", 2, post.StepChange{Title: ptr(" Can it be set? "), Text: ptr("Yes (#3, #9).")}))
	st := got.Step
	if st == nil || st.Post != 2 || st.Title != "Can it be set?" || st.Text != "Yes (#3, #9)." || !slices.Equal(st.Refs, []int64{3}) ||
		st.Ended != nil || st.Given.Author != "codex/019a2b3c@gpu" {
		t.Fatalf("step = %+v", st)
	}
	// Setting what it is changes nothing.
	changes := count(t, s, "SELECT count(*) FROM changes")
	must[post.Stepped](t)(s.SetStep(ctx, alice, "b", 2, post.StepChange{Title: ptr("Can it be set?")}))
	must[post.Stepped](t)(s.ClearStep(ctx, alice, "b", 3))
	if n := count(t, s, "SELECT count(*) FROM changes"); n != changes {
		t.Errorf("setting what a step is recorded %d changes", n-changes)
	}
	// Anyone changes any part of it.
	got = must[post.Stepped](t)(s.SetStep(ctx, claude, "b", 2, post.StepChange{Text: ptr("")}))
	if got.Step.Title != "Can it be set?" || got.Step.Text != "" || got.Step.Given.Author != "claude-code/95d3e5c1@laptop" {
		t.Errorf("without its sentence = %+v", got.Step)
	}
	if p := must[post.Post](t)(s.Get(ctx, "b", 2)); p.Step == nil || p.Step.Title != "Can it be set?" || len(p.Marks) != 0 {
		t.Errorf("the post = %+v", p)
	}
	must[post.Stepped](t)(s.SetStep(ctx, codex, "b", 1, post.StepChange{Title: ptr("First")}))
	if got := must[post.Stepped](t)(s.ClearStep(ctx, alice, "b", 2)); got.Step != nil {
		t.Errorf("cleared = %+v", got.Step)
	}
	titles := func(all bool) (out []string) {
		for _, st := range must[[]post.Step](t)(s.Steps(ctx, "b", all)) {
			x := fmt.Sprintf("#%d %s|%s", st.Post, st.Title, st.Text)
			if st.Ended != nil {
				x += " ended by " + st.Ended.Author
			}
			out = append(out, x)
		}
		return out
	}
	if got := titles(false); !slices.Equal(got, []string{"#1 First|"}) {
		t.Errorf("steps = %q", got)
	}
	if got := titles(true); !slices.Equal(got, []string{"#1 First|", "#2 Can it be set?|Yes (#3, #9). ended by claude-code/95d3e5c1@laptop",
		"#2 Can it be set?| ended by human/alice@laptop"}) {
		t.Errorf("every step = %q", got)
	}
	for what, err := range map[string]error{
		"a sentence without a step": second(s.SetStep(ctx, codex, "b", 2, post.StepChange{Text: ptr("x")})),
		"nothing":                   second(s.SetStep(ctx, codex, "b", 1, post.StepChange{})),
		"an empty title":            second(s.SetStep(ctx, codex, "b", 1, post.StepChange{Title: ptr(" ")})),
	} {
		if post.KindOf(err) != post.Invalid {
			t.Errorf("%s = %v", what, err)
		}
	}
	for what, err := range map[string]error{
		"set": second(s.SetStep(ctx, codex, "b", 9, post.StepChange{Title: ptr("x")})), "clear": second(s.ClearStep(ctx, codex, "b", 9)),
		"read": second(s.Step(ctx, "b", 9)), "list": second(s.Steps(ctx, "nope", false)),
	} {
		if post.KindOf(err) != post.NotFound {
			t.Errorf("%s of what doesn't exist = %v", what, err)
		}
	}
	_ = m
}

func TestTypesAndStages(t *testing.T) {
	s, m := markBoard(t, 3)
	ctx := context.Background()
	list := func(all bool) (out []string) {
		for _, x := range must[[]post.Type](t)(s.Types(ctx, "b", all)) {
			l := fmt.Sprintf("%s %s %s %s %s %q %d", x.ID, x.Name, x.Color, x.Shape, x.Role, x.Text, x.Marks)
			if x.Ended != nil {
				l += " ended"
			}
			out = append(out, l)
		}
		return out
	}
	pit, had, err := s.SetType(ctx, codex, "b", "pit", post.TypeChange{})
	if err != nil || had || pit.Board != "b" || pit.ID != "pit" || pit.Name != "pit" || pit.Given.Author != "codex/019a2b3c@gpu" || pit.Ended != nil {
		t.Fatalf("a new type = %+v, %v, %v", pit, had, err)
	}
	if _, had, err = s.SetType(ctx, alice, "b", "audit", post.TypeChange{Name: ptr("审计"), Shape: ptr("diamond")}); err != nil || had {
		t.Fatal(had, err)
	}
	// A change keeps a type's place, and what isn't given.
	if pit, had, err = s.SetType(ctx, claude, "b", "pit", post.TypeChange{Name: ptr("坑"), Color: ptr("red"), Role: ptr("warn"), Text: ptr("Read first.")}); err != nil || !had || pit.Name != "坑" {
		t.Fatalf("a changed type = %+v, %v, %v", pit, had, err)
	}
	changes := count(t, s, "SELECT count(*) FROM changes")
	if _, had, err = s.SetType(ctx, claude, "b", "pit", post.TypeChange{Color: ptr("red")}); err != nil || !had {
		t.Fatal(had, err)
	}
	if n := count(t, s, "SELECT count(*) FROM changes"); n != changes {
		t.Errorf("changing nothing recorded %d changes", n-changes)
	}
	m.say(2, "cat:pit", "A", "")
	m.say(2, "cat:pit", "B", "")
	m.give(3, "cat:audit")
	m.undo(3, "cat:audit")
	// Another board's type of that id, and this one's stage, have marks of
	// their own.
	if _, _, err := s.CreateBoard(ctx, alice, post.NewBoard{ID: "c"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Post(ctx, codex, "c", post.NewThread{Title: "T"}); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"b", "c"} {
		if _, _, err := s.SetStage(ctx, codex, b, "pit", post.StageChange{}); err != nil {
			t.Fatal(err)
		}
		must[post.Marked](t)(s.Mark(ctx, codex, b, 1, post.MarkRequest{Marks: []string{"stage:pit"}}))
	}
	if _, _, err := s.SetType(ctx, codex, "c", "pit", post.TypeChange{}); err != nil {
		t.Fatal(err)
	}
	must[post.Marked](t)(s.Mark(ctx, codex, "c", 1, post.MarkRequest{Marks: []string{"cat:pit"}}))
	if got := list(false); !slices.Equal(got, []string{`pit 坑 red circle warn "Read first." 2`, `audit 审计 gray diamond none "" 0`}) {
		t.Errorf("types = %q", got)
	}
	if got := list(true); !slices.Equal(got, []string{`pit pit gray circle none "" 2 ended`, `audit 审计 gray diamond none "" 0`, `pit 坑 red circle warn "Read first." 2`}) {
		t.Errorf("every type = %q", got)
	}

	// One that a mark has stays; marks that ended don't keep it, and keep
	// its word.
	if _, err := s.RemoveType(ctx, codex, "b", "pit"); post.KindOf(err) != post.Conflict || !strings.Contains(err.Error(), "2 marks have it") {
		t.Errorf("removing a type in use = %v", err)
	}
	gone, err := s.RemoveType(ctx, alice, "b", "audit")
	if err != nil || gone.Name != "审计" || gone.Ended == nil || gone.Ended.Author != "human/alice@laptop" {
		t.Errorf("removed = %+v, %v", gone, err)
	}
	wantMarks(t, must[[]post.Mark](t)(s.Marks(ctx, "b", 3, true)), "cat:audit")
	if _, err := s.Mark(ctx, codex, "b", 3, post.MarkRequest{Marks: []string{"cat:audit"}}); post.KindOf(err) != post.Invalid {
		t.Errorf("marking with a removed type = %v", err)
	}
	if _, err := s.RemoveType(ctx, alice, "b", "audit"); post.KindOf(err) != post.NotFound {
		t.Errorf("removing it again = %v", err)
	}
	// Defined again, it is the last, and has its defaults.
	m.typ("gain", "audit")
	if got := list(false); !slices.Equal(got, []string{`pit 坑 red circle warn "Read first." 2`, `gain gain gray circle none "" 0`, `audit audit gray circle none "" 0`}) {
		t.Errorf("types = %q", got)
	}
	for what, err := range map[string]error{
		"an id":     third(s.SetType(ctx, codex, "b", "Pit", post.TypeChange{})),
		"a color":   third(s.SetType(ctx, codex, "b", "new", post.TypeChange{Color: ptr("blue")})),
		"a name":    third(s.SetType(ctx, codex, "b", "pit", post.TypeChange{Name: ptr("")})),
		"remove":    second(s.RemoveType(ctx, codex, "b", "")),
		"a stage":   third(s.SetStage(ctx, codex, "b", "1", post.StageChange{})),
		"remove it": second(s.RemoveStage(ctx, codex, "b", "A")),
	} {
		if post.KindOf(err) != post.Invalid {
			t.Errorf("%s = %v", what, err)
		}
	}
	if got := list(false); len(got) != 3 {
		t.Errorf("a refused type was defined: %q", got)
	}

	// Stages do the same.
	if st := must[[]post.Stage](t)(s.Stages(ctx, "b", false)); len(st) != 1 || st[0].Marks != 1 {
		t.Errorf("stages = %+v", st)
	}
	m.undo(1, "stage")
	if _, err := s.RemoveStage(ctx, codex, "b", "pit"); err != nil {
		t.Fatal(err)
	}
	a, had, err := s.SetStage(ctx, codex, "b", "mem-clock", post.StageChange{Name: ptr("显存降频能省出功率吗")})
	if err != nil || had || a.Board != "b" || a.Name != "显存降频能省出功率吗" || a.Text != "" {
		t.Fatalf("a new stage = %+v, %v, %v", a, had, err)
	}
	if b, had, err := s.SetStage(ctx, codex, "b", "work", post.StageChange{}); err != nil || had || b.Name != "work" {
		t.Fatalf("a new stage = %+v, %v, %v", b, had, err)
	}
	if a, had, err = s.SetStage(ctx, codex, "b", "mem-clock", post.StageChange{Text: ptr("Yes, but too little.")}); err != nil || !had || a.Name != "显存降频能省出功率吗" {
		t.Fatalf("a changed stage = %+v, %v, %v", a, had, err)
	}
	m.give(1, "stage:mem-clock")
	ss := must[[]post.Stage](t)(s.Stages(ctx, "b", false))
	if len(ss) != 2 || ss[0].ID != "mem-clock" || ss[0].Marks != 1 || ss[0].Text != "Yes, but too little." || ss[1].ID != "work" {
		t.Errorf("stages = %+v", ss)
	}
	if ss := must[[]post.Stage](t)(s.Stages(ctx, "b", true)); len(ss) != 4 || ss[0].ID != "pit" || ss[1].Ended == nil {
		t.Errorf("every stage = %+v", ss)
	}
	if _, err := s.RemoveStage(ctx, codex, "b", "mem-clock"); post.KindOf(err) != post.Conflict || !strings.Contains(err.Error(), "1 mark has it") {
		t.Errorf("removing a stage in use = %v", err)
	}
	if x, err := s.RemoveStage(ctx, codex, "b", "work"); err != nil || x.Ended == nil {
		t.Errorf("removing a stage = %+v, %v", x, err)
	}
	if _, err := s.RemoveStage(ctx, codex, "b", "work"); post.KindOf(err) != post.NotFound {
		t.Errorf("removing it again = %v", err)
	}
	// Types and stages are apart: pit is no stage.
	if _, err := s.Mark(ctx, codex, "b", 1, post.MarkRequest{Marks: []string{"stage:pit"}}); post.KindOf(err) != post.Invalid {
		t.Errorf("stage:pit = %v", err)
	}
	for _, err := range []error{second(s.Types(ctx, "nope", false)), second(s.Stages(ctx, "nope", false)), third(s.SetType(ctx, codex, "nope", "a", post.TypeChange{}))} {
		if post.KindOf(err) != post.NotFound {
			t.Errorf("of no board = %v", err)
		}
	}
}

// Requests at once keep a post's marks as they must be.
func TestMarksAtOnce(t *testing.T) {
	// The clock of the other tests isn't for use by several at once.
	s, err := Open(filepath.Join(testdir.New(t), "board.db"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	if _, _, err := s.CreateBoard(ctx, alice, post.NewBoard{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	root := newThread(t, s, codex, "T", "body")
	for range 8 {
		reply(t, s, claude, root, "a reply")
	}
	m := marker{t, s, codex}
	m.typ("pit")
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := range 8 {
		wg.Go(func() {
			_, err := s.Mark(ctx, codex, "b", 9, post.MarkRequest{Marks: []string{
				fmt.Sprintf("part:#%d", i+1), "succeed:#1", "cat:pit", "status:" + post.Statuses[i%4], "skip"}})
			errs <- err
			_, err = s.SetStep(ctx, codex, "b", 9, post.StepChange{Title: ptr(fmt.Sprintf("Step %d", i))})
			errs <- err
			_, _, err = s.SetType(ctx, codex, "b", "gain", post.TypeChange{Text: ptr(fmt.Sprint(i))})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	p := must[post.Post](t)(s.Get(ctx, "b", 9))
	has := map[string]int{}
	for _, x := range p.Marks {
		has[x.Key]++
	}
	for _, k := range []string{"part", "succeed", "cat", "status", "skip"} {
		if has[k] != 1 {
			t.Errorf("#9 has %d marks %s", has[k], k)
		}
	}
	if p.Step == nil || count(t, s, "SELECT count(*) FROM steps WHERE ended IS NULL") != 1 || count(t, s, "SELECT count(*) FROM types WHERE ended IS NULL") != 2 {
		t.Errorf("step = %+v", p.Step)
	}
}

// What one request gave can be found, and all of it ended, by its change.
func TestChangesHoldRequests(t *testing.T) {
	s, m := markBoard(t, 3)
	m.typ("pit")
	before := m.give(2, "succeed:#1", "status:active")
	got := m.give(2, "status:done", "cat:pit", "succeed:#1")
	change := got.Marks[len(got.Marks)-1].Given.ID
	if n := count(t, s, "SELECT count(*) FROM marks WHERE given = ?", change); n != 2 {
		t.Errorf("the change gave %d marks, want 2: %q", n, names(got.Marks))
	}
	if n := count(t, s, "SELECT count(*) FROM marks WHERE ended = ?", change); n != 1 {
		t.Errorf("the change ended %d marks, want 1", n)
	}
	if before.Marks[0].Given.ID >= change {
		t.Errorf("changes don't grow: %d, then %d", before.Marks[0].Given.ID, change)
	}
}

// v073Rows is what agora v0.7.3 may have written.
const v073Rows = `
INSERT INTO boards (id, title, created, harness, session, node, last_n) VALUES ('b', 'B', '2026-11-25T10:00:00+01:00', 'human', 'alice', 'laptop', 2);
INSERT INTO posts (pk, board, n, thread, reply_to, harness, session, node, created, title, body, title_fold, body_fold, carrier, model) VALUES
	(1, 'b', 1, NULL, NULL, 'codex', 'ops', 'gpu', '2026-11-25T10:01:00+01:00', 'Plan', 'a plan' || char(10), 'plan', 'a plan' || char(10), '019a2b3c-0000', 'gpt-5.5-codex'),
	(2, 'b', 2, 1, 1, 'claude-code', '95d3e5c1-1111', 'laptop', '2026-11-25T10:05:00+01:00', '', 'see #1' || char(10), '', 'see #1' || char(10), '', '');
INSERT INTO tags (post, pos, tag) VALUES (1, 0, 'design');
INSERT INTO refs (src, dst, pos) VALUES (2, 1, 0);
INSERT INTO reactions (post, reaction, harness, session, node, created) VALUES (1, 'rocket', 'human', 'alice', 'laptop', '2026-11-25T10:06:00+01:00');
INSERT INTO votes (post, harness, session, node, vote, created) VALUES (2, 'human', 'alice', 'laptop', -1, '2026-11-25T10:07:00+01:00');
INSERT INTO readers (board, reader, seen) VALUES ('b', 'human/alice', 1);
`

func TestUpgradeFromV073(t *testing.T) {
	dir := testdir.New(t)
	old, fresh := filepath.Join(dir, "old.db"), filepath.Join(dir, "fresh.db")
	schema, err := os.ReadFile(filepath.Join("testdata", "schema-6.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{string(schema), v073Rows} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%v in\n%s", err, q)
		}
	}
	_ = db.Close()
	c := &clock{t: time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("CET", 3600))}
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
	if !strings.Contains(got, "version 11\n") || !strings.Contains(got, "table marks\n") {
		t.Errorf("the upgraded database lacks marks:\n%s", got)
	}

	// It keeps what agora v0.7.3 wrote, without marks, and takes them.
	s, err := Open(old, c.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	show := must[post.Show](t)(s.Show(ctx, "b", 1))
	p, r := show.Posts[0], show.Posts[1]
	if len(show.Posts) != 2 || p.Carrier != "codex/019a2b3c@gpu" || !slices.Equal(p.Tags, []string{"design"}) || len(p.Reactions) != 1 ||
		r.Score != -1 || !slices.Equal(r.Refs, []int64{1}) || len(p.Marks)+len(r.Marks) != 0 || p.Step != nil {
		t.Errorf("show = %+v", show)
	}
	if u := must[post.Unread](t)(s.Unread(ctx, alice, "b", post.UnreadRequest{Peek: true})); len(u.Posts) != 1 || u.Posts[0].ID != 2 {
		t.Errorf("unread = %+v", u)
	}
	m := marker{t, s, codex}
	m.typ("pit")
	wantMarks(t, m.give(2, "succeed:#1", "cat:pit").Marks, "succeed:#1", "cat:pit")
}
