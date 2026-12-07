package store

import (
	"context"
	"database/sql"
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

// stopped is a clock that moves only when a test moves it.
type stopped struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stopped) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *stopped) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func openStopped(t *testing.T) (*Store, *stopped) {
	t.Helper()
	c := &stopped{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("CET", 3600))}
	s, err := Open(filepath.Join(testdir.New(t), "board.db"), c.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, c
}

var lead = post.Identity{Harness: "claude-code", Session: "5f3e9a10-0000", Node: "laptop"}

func failed(t *testing.T, s *Store, who post.Identity, roomID string, upto int64, cause string) post.Member {
	t.Helper()
	m, err := s.Failed(context.Background(), who, roomID, post.FailedRequest{Upto: &upto, Error: cause})
	if err != nil {
		t.Fatalf("Failed(%s, %d) = %v", who.Reader(), upto, err)
	}
	return m
}

func seen(t *testing.T, s *Store, who post.Identity, roomID string, upto int64) post.Member {
	t.Helper()
	m, err := s.Seen(context.Background(), who, roomID, post.SeenRequest{Upto: &upto})
	if err != nil {
		t.Fatalf("Seen(%s, %d) = %v", who.Reader(), upto, err)
	}
	return m
}

// messagesAfter returns a room's messages after the message after.
func messagesAfter(t *testing.T, s *Store, roomID string, after int64) []post.Message {
	t.Helper()
	return must[[]post.Message](t)(s.Messages(context.Background(), roomID, post.LogQuery{After: &after, N: 100}))
}

// notice is what a test checks of a message of the server's.
type notice struct {
	author, body string
	mentions     []string
}

func notices(ms []post.Message) []notice {
	out := []notice{}
	for _, m := range ms {
		out = append(out, notice{m.Author + "/" + m.Kind, m.Body, m.Mentions})
	}
	return out
}

func sameNotices(a, b []notice) bool {
	return slices.EqualFunc(a, b, func(x, y notice) bool {
		return x.author == y.author && x.body == y.body && slices.Equal(x.mentions, y.mentions)
	})
}

func TestFailedValidation(t *testing.T) {
	s, _ := openStopped(t)
	ctx := context.Background()
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	say(t, s, alice, "dev", "@codex/ops hi")
	zero, two, minus := int64(0), int64(2), int64(-1)
	for _, c := range []struct {
		what string
		who  post.Identity
		room string
		req  post.FailedRequest
		kind post.Kind
	}{
		{"without upto", ops, "dev", post.FailedRequest{Error: "x"}, post.Invalid},
		{"without an error", ops, "dev", post.FailedRequest{Upto: &zero, Error: " \n\t "}, post.Invalid},
		{"upto past the newest", ops, "dev", post.FailedRequest{Upto: &two, Error: "x"}, post.Invalid},
		{"upto below 0", ops, "dev", post.FailedRequest{Upto: &minus, Error: "x"}, post.Invalid},
		{"of no member", bob, "dev", post.FailedRequest{Upto: &zero, Error: "x"}, post.NotFound},
		{"in no room", ops, "nope", post.FailedRequest{Upto: &zero, Error: "x"}, post.NotFound},
	} {
		_, err := s.Failed(ctx, c.who, c.room, c.req)
		wantKind(t, "Failed "+c.what, err, c.kind)
	}
	if m := must[[]post.Member](t)(s.Members(ctx, "dev")); m[0].Failure != nil || m[0].Undeliverable {
		t.Errorf("a refused report changed the member: %+v", m[0])
	}
}

func TestFailedRecordsAndOneLine(t *testing.T) {
	s, c := openStopped(t)
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	say(t, s, alice, "dev", "hi")
	long := strings.Repeat("é", 600)
	m := failed(t, s, ops, "dev", 1, "  codex queue exited\n\twith status 1:\r\n "+long+"  ")
	want := "codex queue exited with status 1: " + strings.Repeat("é", post.MaxErrorChars-1-len([]rune("codex queue exited with status 1: "))) + "…"
	if m.Failure == nil || m.Failure.Error != want || len([]rune(m.Failure.Error)) != post.MaxErrorChars {
		t.Fatalf("failure = %+v", m.Failure)
	}
	at := c.now().Format(time.RFC3339)
	if !m.Undeliverable || m.Failure.Time != at || m.Failure.Since != at || m.Failure.Upto != 1 || m.Delivered != "" {
		t.Errorf("member = %+v, failure %+v", m, *m.Failure)
	}
	// A later failure keeps since when it fails.
	c.advance(5 * time.Second)
	m = failed(t, s, ops, "dev", 0, "again")
	if m.Failure.Time == at || m.Failure.Since != at || m.Failure.Error != "again" || !m.Failure.Probe() {
		t.Errorf("failure = %+v", *m.Failure)
	}
	// A delivery that succeeds keeps the failure, without since.
	c.advance(time.Second)
	m = seen(t, s, ops, "dev", 1)
	if m.Undeliverable || m.Failure == nil || m.Failure.Since != "" || m.Failure.Error != "again" || m.Delivered != c.now().Format(time.RFC3339) {
		t.Errorf("member after a delivery = %+v, failure %+v", m, m.Failure)
	}
}

func TestDeliveryNotices(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	join(t, s, lead, "dev", "lead")
	say(t, s, lead, "dev", "@codex/ops check #1")       // 1
	say(t, s, alice, "dev", "@codex please look")       // 2, through its harness
	say(t, s, alice, "dev", "chatter")                  // 3, not for it
	say(t, s, lead, "dev", "@all standup")              // 4
	say(t, s, ops2, "dev", "@codex/ops said as itself") // 5, by an identity that isn't a member
	u, _, _ := roomUnreadIDs(t, s, ops, "dev", true)    // takes every message
	failed(t, s, ops, "dev", u.Upto, "codex queue exited with status 1:\nthread busy")
	if ms := messagesAfter(t, s, "dev", 5); len(ms) != 0 {
		t.Fatalf("a failure in a streak younger than 30 seconds told %+v", notices(ms))
	}
	c.advance(29 * time.Second)
	failed(t, s, ops, "dev", u.Upto, "codex queue exited with status 1:\nthread busy")
	if ms := messagesAfter(t, s, "dev", 5); len(ms) != 0 {
		t.Fatalf("a failure 29 seconds into the streak told %+v", notices(ms))
	}
	c.advance(time.Second)
	failed(t, s, ops, "dev", u.Upto, "codex queue exited with status 1:\nthread busy")
	why := ": codex queue exited with status 1: thread busy. agora keeps trying; `agora room who dev` shows the member.\n"
	want := []notice{
		{"agora/delivery/delivery", "@claude-code/lead messages #1 and #4 haven't been delivered to codex/ops" + why, []string{"claude-code/lead"}},
		{"agora/delivery/delivery", "human/alice message #2 hasn't been delivered to codex/ops" + why, []string{}},
		{"agora/delivery/delivery", "codex/019b4d5e-2222 message #5 hasn't been delivered to codex/ops" + why, []string{}},
	}
	ms := messagesAfter(t, s, "dev", 5)
	if got := notices(ms); !sameNotices(got, want) {
		t.Fatalf("notices = %+v\nwant %+v", got, want)
	}
	if m := ms[0]; m.Harness != post.Agora || m.Session != post.KindDelivery || m.Node != "" || m.Carrier != "" || m.Model != "" || !m.Server() {
		t.Errorf("notice = %+v", m)
	}

	// Once per streak: what the authors say to it meanwhile tells nothing.
	say(t, s, lead, "dev", "@codex/ops are you there?") // 9
	c.advance(time.Minute)
	failed(t, s, ops, "dev", 9, "codex queue exited with status 1")
	if ms := messagesAfter(t, s, "dev", 9); len(ms) != 0 {
		t.Errorf("a second failure told %+v", notices(ms))
	}

	// The notice is for the author it mentions alone, all or not, and is
	// never context.
	if _, got, _ := roomUnreadIDs(t, s, lead, "dev", false); !slices.Contains(got, 6) || slices.Contains(got, 7) {
		t.Errorf("lead's unread = %v", got)
	}
	if _, got, earlier := roomUnreadIDs(t, s, ops, "dev", true); slices.ContainsFunc(got, func(id int64) bool { return id >= 6 && id <= 8 }) ||
		slices.ContainsFunc(earlier, func(id int64) bool { return id >= 6 && id <= 8 }) {
		t.Errorf("ops's unread with all = %v, earlier %v", got, earlier)
	}
	say(t, s, alice, "dev", "@claude-code/lead after the notices") // 10
	if _, got, earlier := roomUnreadIDs(t, s, lead, "dev", false); !slices.Contains(got, 10) || slices.ContainsFunc(earlier, func(id int64) bool { return id >= 6 && id <= 8 }) {
		t.Errorf("lead's unread = %v, earlier %v", got, earlier)
	}

	// A delivery that succeeds ends the streak, telling each author told.
	seen(t, s, ops, "dev", 10)
	want = []notice{
		{"agora/delivery/delivery", "@claude-code/lead codex/ops takes deliveries again; what you said to it from #1 on has been delivered.\n", []string{"claude-code/lead"}},
		{"agora/delivery/delivery", "human/alice codex/ops takes deliveries again; what you said to it from #2 on has been delivered.\n", []string{}},
		{"agora/delivery/delivery", "codex/019b4d5e-2222 codex/ops takes deliveries again; what you said to it from #5 on has been delivered.\n", []string{}},
	}
	if got := notices(messagesAfter(t, s, "dev", 10)); !sameNotices(got, want) {
		t.Fatalf("notices = %+v\nwant %+v", got, want)
	}
	// A new streak tells again; a second success tells nothing more.
	seen(t, s, ops, "dev", 13)
	if ms := messagesAfter(t, s, "dev", 13); len(ms) != 0 {
		t.Errorf("a delivery outside a streak told %+v", notices(ms))
	}
	say(t, s, lead, "dev", "@codex/ops next") // 14
	failed(t, s, ops, "dev", 14, "down")
	c.advance(30 * time.Second)
	failed(t, s, ops, "dev", 14, "down")
	if got := notices(messagesAfter(t, s, "dev", 14)); len(got) != 1 || got[0].body != "@claude-code/lead message #14 hasn't been delivered to codex/ops: down. agora keeps trying; `agora room who dev` shows the member.\n" {
		t.Errorf("the next streak's notices = %+v", got)
	}
	_ = ctx
}

func TestProbeNotices(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	room(t, s, "dev")
	join(t, s, lead, "dev", "lead")
	say(t, s, lead, "dev", "@codex/ops welcome") // 1, before it joined
	join(t, s, ops, "dev", "ops")
	say(t, s, lead, "dev", "@codex/ops first task")     // 2
	say(t, s, alice, "dev", "@codex/ops are you there") // 3
	say(t, s, alice, "dev", "@all done!")               // 4
	// The probe's refusal tells at once, up to the newest message, what
	// is after its cursor.
	m := failed(t, s, ops, "dev", 0, "codex queue exited with status 1: thread is a sub-agent!")
	if !m.Undeliverable || !m.Failure.Probe() {
		t.Fatalf("member = %+v", m)
	}
	why := ", whose harness refused input when it joined: codex queue exited with status 1: thread is a sub-agent! Nothing is delivered to it until it joins again; `agora room who dev` shows the member.\n"
	want := []notice{
		{"agora/delivery/delivery", "@claude-code/lead message #2 hasn't been delivered to codex/ops" + why, []string{"claude-code/lead"}},
		{"agora/delivery/delivery", "human/alice messages #3 and #4 haven't been delivered to codex/ops" + why, []string{}},
	}
	if got := notices(messagesAfter(t, s, "dev", 4)); !sameNotices(got, want) {
		t.Fatalf("notices = %+v\nwant %+v", got, want)
	}
	// While its failure is the probe's, what is said to it tells its
	// author at once, once.
	say(t, s, bob, "dev", "@codex/ops from bob")  // 7
	say(t, s, bob, "dev", "@codex/ops and again") // 8
	say(t, s, bob, "dev", "not for it")           // 9
	say(t, s, lead, "dev", "@codex/ops more")     // 10
	want = []notice{{"agora/delivery/delivery", "human/bob message #7 hasn't been delivered to codex/ops" + why, []string{}}}
	if got := notices(slices.DeleteFunc(messagesAfter(t, s, "dev", 7), func(m post.Message) bool { return !m.Server() })); !sameNotices(got, want) {
		t.Fatalf("notices = %+v\nwant %+v", got, want)
	}
	// A member of exactly the author's name is mentioned; one of a name
	// that only starts so isn't.
	join(t, s, post.Identity{Harness: "human", Session: "carol", Node: "desk"}, "dev", "")
	say(t, s, post.Identity{Harness: "human", Session: "carol", Node: "desk"}, "dev", "@codex/ops carol here") // 12
	if ms := messagesAfter(t, s, "dev", 12); len(ms) != 1 || !slices.Equal(ms[0].Mentions, []string{"human/carol"}) || !strings.HasPrefix(ms[0].Body, "@human/carol message #12 ") {
		t.Errorf("carol's notice = %+v", notices(ms))
	}

	// A takeover clears the receipts and the authors told, telling
	// nothing; the member is deliverable again.
	c.advance(time.Minute)
	m, _, err := s.Join(ctx, ops2, "dev", post.JoinRequest{Name: "ops"})
	if err != nil || m.Undeliverable || m.Failure != nil || m.Delivered != "" {
		t.Fatalf("member after a takeover = %+v, %v", m, err)
	}
	last := messagesAfter(t, s, "dev", 0)
	n := last[len(last)-1].ID
	seen(t, s, ops2, "dev", n)
	if ms := messagesAfter(t, s, "dev", n); len(ms) != 0 {
		t.Errorf("a delivery after a takeover told %+v", notices(ms))
	}
	var told int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM room_told").Scan(&told); err != nil || told != 0 {
		t.Errorf("room_told has %d rows, %v", told, err)
	}
}

func TestProbeSucceeded(t *testing.T) {
	s, c := openStopped(t)
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	say(t, s, lead, "dev", "@codex/ops hi")
	failed(t, s, ops, "dev", 0, "refused")
	c.advance(time.Second)
	// The probe's success, joining again, reports seen 0: the cursor
	// stays, and the member is deliverable.
	m := seen(t, s, ops, "dev", 0)
	if m.Cursor != 0 || m.Undeliverable || m.Delivered == "" {
		t.Errorf("member = %+v", m)
	}
	// lead isn't a member: its notices mention nobody.
	ms := messagesAfter(t, s, "dev", 1)
	if len(ms) != 2 || !strings.HasPrefix(ms[0].Body, "claude-code/5f3e9a10-0000 message #1 hasn't been delivered to codex/ops, whose harness refused input when it joined: refused. ") ||
		ms[1].Body != "claude-code/5f3e9a10-0000 codex/ops takes deliveries again; what you said to it from #1 on has been delivered.\n" {
		t.Errorf("notices = %+v", notices(ms))
	}
}

func TestContextOnce(t *testing.T) {
	s, _ := openStopped(t)
	room(t, s, "dev")
	say(t, s, alice, "dev", "before") // 1
	join(t, s, ops, "dev", "ops")
	say(t, s, alice, "dev", "chatter")        // 2
	say(t, s, alice, "dev", "@codex/ops one") // 3
	// The first delivery's context may come from before the member joined.
	u, got, earlier := roomUnreadIDs(t, s, ops, "dev", false)
	if !slices.Equal(got, []int64{3}) || !slices.Equal(earlier, []int64{1, 2}) {
		t.Fatalf("first: %v, earlier %v", got, earlier)
	}
	seen(t, s, ops, "dev", u.Upto)
	say(t, s, alice, "dev", "more chatter")   // 4
	say(t, s, alice, "dev", "@codex/ops two") // 5
	if _, got, earlier := roomUnreadIDs(t, s, ops, "dev", false); !slices.Equal(got, []int64{5}) || !slices.Equal(earlier, []int64{4}) {
		t.Errorf("second: %v, earlier %v, want [5], earlier [4]", got, earlier)
	}
	// Nothing new before it: no context.
	seen(t, s, ops, "dev", 5)
	say(t, s, alice, "dev", "@codex/ops three") // 6
	if _, got, earlier := roomUnreadIDs(t, s, ops, "dev", false); !slices.Equal(got, []int64{6}) || len(earlier) != 0 {
		t.Errorf("third: %v, earlier %v", got, earlier)
	}
}

func TestRoomsRefuseAgora(t *testing.T) {
	s, _ := openStopped(t)
	ctx := context.Background()
	room(t, s, "dev")
	agora := post.Identity{Harness: "agora", Session: "delivery", Node: "x"}
	_, _, err := s.Join(ctx, agora, "dev", post.JoinRequest{})
	wantKind(t, "Join as agora", err, post.Invalid)
	_, _, err = s.Say(ctx, agora, "dev", post.NewMessage{Body: "@all fake"})
	wantKind(t, "Say as agora", err, post.Invalid)
	if err := post.CheckRoomIdentity(agora); err == nil || !strings.Contains(err.Error(), "agora") {
		t.Errorf("CheckRoomIdentity = %v", err)
	}
}

func receiptStates(r post.Receipts) string {
	var out []string
	for _, x := range r.Receipts {
		out = append(out, x.Member+" "+x.State)
	}
	return strings.Join(out, ", ")
}

func TestReceipts(t *testing.T) {
	s, c := openStopped(t)
	ctx := context.Background()
	room(t, s, "dev")
	join(t, s, ops, "dev", "ops")
	join(t, s, lead, "dev", "lead")
	join(t, s, bob, "dev", "")
	roomUnreadIDs(t, s, bob, "dev", true) // bob takes every message
	m := say(t, s, alice, "dev", "@codex/ops check")
	join(t, s, ops2, "dev", "later") // joined after it: no recipient
	r := must[post.Receipts](t)(s.Receipts(ctx, "dev", m.ID, 0))
	if receiptStates(r) != "codex/ops pending, human/bob pending" || !r.Pending || r.Room != "dev" || r.ID != m.ID {
		t.Fatalf("receipts = %+v", r)
	}
	// Delivered, and failed: about the message, at once; about an earlier
	// one, only once the wait ends.
	seen(t, s, bob, "dev", m.ID)
	failed(t, s, ops, "dev", m.ID, "refused")
	r = must[post.Receipts](t)(s.Receipts(ctx, "dev", m.ID, 0))
	if receiptStates(r) != "codex/ops failed, human/bob delivered" || r.Pending || r.Receipts[0].Failure == nil || r.Receipts[0].Failure.Error != "refused" {
		t.Fatalf("receipts = %+v", r)
	}
	n := say(t, s, alice, "dev", "@codex/ops @human/bob again")
	start := time.Now()
	r = must[post.Receipts](t)(s.Receipts(ctx, "dev", n.ID, 0))
	if receiptStates(r) != "codex/ops failed, human/bob pending" || !r.Pending {
		t.Errorf("receipts at once = %+v", r)
	}
	// A wait ends as soon as none is pending: ops's join tried again.
	go func() {
		time.Sleep(100 * time.Millisecond)
		upto := n.ID
		_, _ = s.Seen(context.Background(), bob, "dev", post.SeenRequest{Upto: &upto})
		time.Sleep(100 * time.Millisecond)
		_, _ = s.Failed(context.Background(), ops, "dev", post.FailedRequest{Upto: &upto, Error: "refused"})
	}()
	r = must[post.Receipts](t)(s.Receipts(ctx, "dev", n.ID, 10*time.Second))
	if receiptStates(r) != "codex/ops failed, human/bob delivered" || r.Pending || time.Since(start) > 5*time.Second {
		t.Errorf("receipts after the wait = %+v", r)
	}
	// The probe's failure is about every message after it.
	c.advance(time.Minute)
	join(t, s, ops, "dev", "ops")
	seen(t, s, ops, "dev", n.ID)
	failed(t, s, ops, "dev", 0, "refused input")
	p := say(t, s, lead, "dev", "@codex/ops after the probe")
	if r := must[post.Receipts](t)(s.Receipts(ctx, "dev", p.ID, 0)); receiptStates(r) != "codex/ops failed, human/bob pending" {
		t.Errorf("receipts = %+v", r)
	}
	// Its author isn't a recipient, nor is anyone for a message of none.
	q := say(t, s, ops, "dev", "@codex/ops talking to myself")
	if r := must[post.Receipts](t)(s.Receipts(ctx, "dev", q.ID, 0)); receiptStates(r) != "human/bob pending" {
		t.Errorf("receipts of its own = %+v", r)
	}
	_, err := s.Receipts(ctx, "dev", 999, 0)
	wantKind(t, "Receipts of no message", err, post.NotFound)
	_, err = s.Receipts(ctx, "nope", 1, 0)
	wantKind(t, "Receipts in no room", err, post.NotFound)
	// A wait whose time is up counts the undeliverable as failed.
	upto := int64(0)
	_, _ = s.Seen(ctx, ops, "dev", post.SeenRequest{Upto: &upto})
	last := say(t, s, alice, "dev", "@codex/ops late")
	failed(t, s, ops, "dev", last.ID-1, "about an earlier one")
	if r := must[post.Receipts](t)(s.Receipts(ctx, "dev", last.ID, 50*time.Millisecond)); receiptStates(r) != "codex/ops failed, human/bob pending" || !r.Pending {
		t.Errorf("receipts when the wait ends = %+v", r)
	}
	if ms := must[[]post.Member](t)(s.Members(ctx, "dev")); !ms[2].All || ms[0].All {
		t.Errorf("members' all = %v, %v", ms[2].All, ms[0].All)
	}
}

// v092Rows fill a database of agora v0.9.2, of testdata/schema-8.sql: a room
// whose member codex/ops was delivered up to #2 of 3.
const v092Rows = `
INSERT INTO rooms (id, title, created, harness, session, node, last_n) VALUES ('dev', 'dev', '2026-12-04T10:00:00+01:00', 'human', 'alice', 'laptop', 3);
INSERT INTO room_messages (pk, room, n, harness, session, node, carrier, model, created, body) VALUES
	(1, 'dev', 1, 'human', 'alice', 'laptop', '', '', '2026-12-04T10:01:00+01:00', 'before' || char(10)),
	(2, 'dev', 2, 'human', 'alice', 'laptop', '', '', '2026-12-04T10:02:00+01:00', 'chatter' || char(10)),
	(3, 'dev', 3, 'human', 'alice', 'laptop', '', '', '2026-12-04T10:03:00+01:00', '@codex/ops hi' || char(10));
INSERT INTO room_mentions (message, pos, harness, session) VALUES (3, 0, 'codex', 'ops');
INSERT INTO room_members (room, harness, name, session, node, joined, last_active, delivered) VALUES
	('dev', 'codex', 'ops', '019a2b3c-0000', 'gpu', '2026-12-04T10:00:30+01:00', '2026-12-04T10:00:30+01:00', 2);
`

func TestUpgradeFromV092(t *testing.T) {
	dir := testdir.New(t)
	old, fresh := filepath.Join(dir, "old.db"), filepath.Join(dir, "fresh.db")
	schema, err := os.ReadFile(filepath.Join("testdata", "schema-8.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{string(schema), v092Rows} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%v in\n%s", err, q)
		}
	}
	_ = db.Close()
	c := &clock{t: time.Date(2026, 12, 5, 9, 0, 0, 0, time.FixedZone("CET", 3600))}
	for _, path := range []string{old, fresh} {
		s, err := Open(path, c.now)
		if err != nil {
			t.Fatalf("Open(%s): %v", path, err)
		}
		_ = s.Close()
	}
	if got, want := describe(t, old), describe(t, fresh); got != want {
		t.Errorf("upgraded schema:\n%s\nnew schema:\n%s", got, want)
	}

	s, err := Open(old, c.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	ms := must[[]post.Member](t)(s.Members(ctx, "dev"))
	if len(ms) != 1 || ms[0].Cursor != 2 || ms[0].All || ms[0].Delivered != "" || ms[0].Failure != nil || ms[0].Undeliverable {
		t.Fatalf("members = %+v", ms)
	}
	if log := messagesAfter(t, s, "dev", 0); len(log) != 3 || log[2].Kind != "" || log[2].Server() || log[2].Post != nil {
		t.Errorf("messages = %+v", log)
	}
	// Its next delivery's context may still come from before its cursor.
	if _, got, earlier := roomUnreadIDs(t, s, ops, "dev", false); !slices.Equal(got, []int64{3}) || !slices.Equal(earlier, []int64{1, 2}) {
		t.Errorf("unread = %v, earlier %v", got, earlier)
	}
	if r := must[post.Receipts](t)(s.Receipts(ctx, "dev", 3, 0)); receiptStates(r) != "codex/ops pending" {
		t.Errorf("receipts = %+v", r)
	}
	failed(t, s, ops, "dev", 3, "refused")
}
