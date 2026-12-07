package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/store"
	"github.com/zlcwwhq/agora/internal/testdir"
)

// readingStore is a store whose rooms' pages must only read: they make a
// member present, and move its cursor, only by what they ask as the member,
// so a page that asks any of these fails the test.
type readingStore struct {
	Store
	t *testing.T
	// asked receives a signal at each read of a room's messages, if it isn't
	// nil.
	asked chan struct{}
}

func (p readingStore) ResolveRoom(ctx context.Context, room string, who post.Identity) (post.RoomActor, error) {
	p.t.Errorf("a page resolved %s in room %s", who.Header(), room)
	return p.Store.ResolveRoom(ctx, room, who)
}

func (p readingStore) Join(ctx context.Context, who post.Identity, room string, req post.JoinRequest) (post.Member, bool, error) {
	p.t.Errorf("a page joined %s to room %s", who.Header(), room)
	return p.Store.Join(ctx, who, room, req)
}

func (p readingStore) Leave(ctx context.Context, who post.Identity, room string) (post.Member, error) {
	p.t.Errorf("a page made %s leave room %s", who.Header(), room)
	return p.Store.Leave(ctx, who, room)
}

func (p readingStore) RoomUnread(ctx context.Context, who post.Identity, room string, req post.RoomUnreadRequest) (post.RoomUnread, error) {
	p.t.Errorf("a page asked for the unread messages of %s in room %s", who.Header(), room)
	return p.Store.RoomUnread(ctx, who, room, req)
}

func (p readingStore) Seen(ctx context.Context, who post.Identity, room string, req post.SeenRequest) (post.Member, error) {
	p.t.Errorf("a page marked messages seen for %s in room %s", who.Header(), room)
	return p.Store.Seen(ctx, who, room, req)
}

func (p readingStore) Messages(ctx context.Context, room string, q post.LogQuery) ([]post.Message, error) {
	p.signal()
	return p.Store.Messages(ctx, room, q)
}

func (p readingStore) WaitMessages(ctx context.Context, room string, after int64, n int, wait time.Duration) ([]post.Message, error) {
	p.signal()
	return p.Store.WaitMessages(ctx, room, after, n, wait)
}

// signal sends on asked, if it isn't nil, at a read of a room's messages.
func (p readingStore) signal() {
	if p.asked != nil {
		select {
		case p.asked <- struct{}{}:
		default:
		}
	}
}

// clock is a time that tests move.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

// openRooms opens a store of its own, with the board b, whose times are
// those of c unless it is nil.
func openRooms(t *testing.T, c *clock) *store.Store {
	t.Helper()
	now := time.Now
	if c != nil {
		now = c.now
	}
	st, err := store.Open(filepath.Join(testdir.New(t), "board.db"), now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, _, err := st.CreateBoard(context.Background(), alice, post.NewBoard{ID: "b", Title: "Board B"}); err != nil {
		t.Fatal(err)
	}
	return st
}

// serveRooms serves a server of its own with the board b and no rooms, and
// forms that act as person unless it is zero, holding the requests for new
// messages for hold, unless that is zero. Its pages fail the test if they
// ask for more than reading.
func serveRooms(t *testing.T, person post.Identity, hold time.Duration) *site {
	t.Helper()
	st := openRooms(t, nil)
	return serveStore(t, st, readingStore{Store: st, t: t}, person, hold)
}

func serveStore(t *testing.T, st *store.Store, s Store, person post.Identity, hold time.Duration) *site {
	t.Helper()
	srv := httptest.NewServer(New(Options{Store: s, Person: person, Version: "v0.5.0-test", RoomHold: hold, Logf: t.Logf}))
	t.Cleanup(srv.Close)
	return &site{t: t, base: srv.URL, store: st, http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// room creates the room id, as alice.
func (s *site) room(id, title string) {
	s.t.Helper()
	if _, _, err := s.store.CreateRoom(context.Background(), alice, post.NewRoom{ID: id, Title: title}); err != nil {
		s.t.Fatal(err)
	}
}

// say says a message in room dev as who, from the session carrier of the
// member that who is if it isn't empty, with model if that isn't, and returns
// its id.
func (s *site) say(who post.Identity, carrier, model, body string) int64 {
	s.t.Helper()
	ctx := post.WithVia(context.Background(), post.Via{Carrier: carrier, Model: model})
	m, _, err := s.store.Say(ctx, who, "dev", post.NewMessage{Body: body})
	if err != nil {
		s.t.Fatalf("say %q: %v", body, err)
	}
	return m.ID
}

// join joins who to room dev as name, or as itself if that is empty.
func (s *site) join(who post.Identity, name string) {
	s.t.Helper()
	if _, _, err := s.store.Join(context.Background(), who, "dev", post.JoinRequest{Name: name}); err != nil {
		s.t.Fatal(err)
	}
}

// ops is the member codex/ops, whose carrier is codex.
var ops = post.Identity{Harness: "codex", Session: "ops", Node: "gpu"}

// chat creates the room dev and says three messages in it: by a person, by a
// member from its carrier, with a model, and by an agent that is no member.
func (s *site) chat() {
	s.t.Helper()
	s.room("dev", "Development")
	s.join(codex, "ops")
	s.say(alice, "", "", "hello @all, @codex/ops")
	s.say(ops, codex.Session, "gpt-5", "reading **now**")
	s.say(claude, "", "", "ok")
}

// getAsync gets path, and sends what it got once it has.
func (s *site) getAsync(path string) <-chan response {
	ch := make(chan response, 1)
	go func() {
		got := response{status: -1}
		defer func() { ch <- got }()
		req, err := http.NewRequest(http.MethodGet, s.base+path, nil)
		if err != nil {
			s.t.Error(err)
			return
		}
		resp, err := s.http.Do(req)
		if err != nil {
			s.t.Error(err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		got = response{status: resp.StatusCode, header: resp.Header, body: b.String()}
	}()
	return ch
}

// messageItems returns the messages that a page or a fragment shows, by id.
func messageItems(body string) map[string]string {
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?s)<li id="(\d+)" class="msg" data-id="\d+">.*?</li>`).FindAllStringSubmatch(body, -1) {
		out[m[1]] = m[0]
	}
	return out
}

// nav is the header's sections.
func nav(body string) string {
	return regexp.MustCompile(`(?s)<nav class="nav".*?</nav>`).FindString(body)
}

func TestRoomsPage(t *testing.T) {
	s := serveRooms(t, post.Identity{}, 0)
	r := s.get("/rooms")
	expect(t, r, 200, "<h1>Rooms</h1>", "This server has no rooms yet", "No rooms yet", "agora rooms create", "<title>Rooms · agora</title>")
	lacks(t, r, `name="nonce"`, `action="/rooms"`, `name="id"`)

	s.room("quiet", "")
	s.chat()
	s.room("later", "Later")
	s.say(alice, "", "", "newest")
	r = s.get("/rooms")
	expect(t, r, 200, "3 rooms on this server, with 4 messages",
		`<a href="/r/dev">Development</a><span class="t-id">dev</span>`,
		`<a href="/r/quiet">quiet</a><span class="t-id">quiet</span>`,
		`<a href="/r/later">Later</a>`,
		`<span class="num">4</span><span class="lbl"> messages</span>`,
		`<span class="num">0</span><span class="lbl"> messages</span>`,
		`<span class="num">1</span><span class="lbl"> member, 1 present</span>`,
		`<span class="num">0</span><span class="lbl"> members, 0 present</span>`,
		"no messages yet", `created by <span class="who"><b>human</b>`, `class="hicon human"`)
	// By last activity, then the rooms without messages.
	if !(strings.Index(r.body, `href="/r/dev"`) < strings.Index(r.body, `href="/r/later"`) &&
		strings.Index(r.body, `href="/r/later"`) < strings.Index(r.body, `href="/r/quiet"`)) {
		t.Error("rooms aren't in the order of agora rooms")
	}
	lacks(t, r, `name="nonce"`, `action="/rooms"`)
}

func TestRoomsAndBoardsLinkToEachOther(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.chat()
	s.thread(codex, "T", "body")
	for _, path := range []string{"/", "/b/b/", "/b/b/t/1", "/b/b/tags", "/b/b/icons", "/b/b/explore", "/b/b/new", "/b/b/t/1/edit", "/b/nope/", "/b/Bad/", "/nope"} {
		if n := nav(s.get(path).body); !strings.Contains(n, `<a href="/rooms"`) {
			t.Errorf("%s doesn't link to /rooms in its header: %s", path, n)
		}
	}
	for _, path := range []string{"/rooms", "/r/dev", "/r/nope", "/r/Bad", "/r/dev?n=0", "/r/dev/messages", "/r/dev/messages?after=x"} {
		r := s.get(path)
		if n := nav(r.body); !strings.Contains(n, `<a href="/"`) || !strings.Contains(r.body, `class="brand" href="/"`) {
			t.Errorf("%s doesn't link to / in its header: %s", path, n)
		}
	}
	// Each page says which it is, and each error page leads back to its own.
	if n := nav(s.get("/rooms").body); !strings.Contains(n, `<a href="/rooms" aria-current="page">`) || strings.Contains(n, `href="/" aria-current`) {
		t.Errorf("the rooms' header: %s", n)
	}
	if n := nav(s.get("/").body); !strings.Contains(n, `<a href="/" aria-current="page">`) || strings.Contains(n, `href="/rooms" aria-current`) {
		t.Errorf("the boards' header: %s", n)
	}
	expect(t, s.get("/r/nope"), 404, `href="/rooms">See every room</a>`)
	expect(t, s.get("/b/nope/"), 404, `href="/">See every board</a>`)
	r := s.get("/r/dev")
	expect(t, s.get("/rooms#new-room"), 200, `href="/rooms#new-room"`, `id="new-room"`)
	if !strings.Contains(nav(r.body), `href="/rooms#new-room"`) || strings.Contains(nav(r.body), `/#new-board`) {
		t.Errorf("the room's header: %s", nav(r.body))
	}
	if strings.Contains(nav(s.get("/").body), `/rooms#new-room`) {
		t.Error("the boards' header offers a new room")
	}
}

func TestNewRoomForm(t *testing.T) {
	s := serveRooms(t, alice, 0)
	m := nonceField.FindStringSubmatch(s.get("/rooms").body)
	if m == nil {
		t.Fatal("/rooms has no nonce")
	}
	fields := url.Values{"id": {"ideas"}, "title": {"Ideas & plans"}, "nonce": {m[1]}}
	location(t, s.post("/rooms", fields), 303, "/r/ideas")
	// The same nonce again creates nothing, and leads to it.
	location(t, s.post("/rooms", fields), 303, "/r/ideas")
	rs, err := s.store.Rooms(context.Background())
	if err != nil || len(rs) != 1 || rs[0].ID != "ideas" || rs[0].Title != "Ideas & plans" || rs[0].Creator != "human/alice@laptop" {
		t.Errorf("rooms = %+v, %v", rs, err)
	}
	// Each page gets a nonce of its own, and a refused form keeps its own.
	m2 := nonceField.FindStringSubmatch(s.get("/rooms").body)
	if m2 == nil || m2[1] == m[1] {
		t.Errorf("second nonce = %v", m2)
	}
	r := s.post("/rooms", url.Values{"id": {"ideas"}, "title": {"Other"}, "nonce": {m2[1]}})
	expect(t, r, 400, `Room &#34;ideas&#34; exists.`, `name="nonce" value="`+m2[1]+`"`, `value="ideas"`, `value="Other"`, "<h1>Rooms</h1>")
	r = s.post("/rooms", url.Values{"id": {"Bad Id"}, "title": {"Typed title"}, "nonce": {"abc"}})
	expect(t, r, 400, "want 1 to 32 lowercase letters", `value="Typed title"`, `name="nonce" value="abc"`)
	// Rooms and boards share no ids.
	location(t, s.post("/rooms", url.Values{"id": {"b"}}), 303, "/r/b")

	// Only from the pages themselves, and only as a form.
	for _, origin := range []string{"", "http://evil.example", "null"} {
		expect(t, s.send(http.MethodPost, "/rooms", origin, url.Values{"id": {"evil"}}), 403, "come from these pages")
	}
	expect(t, s.post("/rooms", url.Values{"id": {"big"}, "title": {strings.Repeat("x", 1<<20)}}), 413)
	if rs, _ := s.store.Rooms(context.Background()); len(rs) != 2 {
		t.Errorf("a refused form created a room: %+v", rs)
	}
	r = s.send(http.MethodPut, "/rooms", s.base, nil)
	if r.status != 405 || r.header.Get("Allow") != "GET, HEAD, POST" {
		t.Errorf("PUT /rooms = %d, Allow %q", r.status, r.header.Get("Allow"))
	}

	// Without a person, pages only read.
	s = serveRooms(t, post.Identity{}, 0)
	r = s.post("/rooms", url.Values{"id": {"ideas"}})
	expect(t, r, 405)
	if r.header.Get("Allow") != "GET, HEAD" {
		t.Errorf("Allow = %q", r.header.Get("Allow"))
	}
	if rs, _ := s.store.Rooms(context.Background()); len(rs) != 0 {
		t.Errorf("a read-only page created a room: %+v", rs)
	}
}

func TestRoomPage(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.chat()
	r := s.get("/r/dev")
	expect(t, scriptless(r), 200, "<title>Development · agora</title>", "<h1>Development</h1>", "3 messages", "1 member, 1 present",
		`<ol id="log" class="messages" data-feed="/r/dev/messages" data-after="3"`,
		// Anchors, ids, and the authors, with their carriers and models.
		`<li id="1" class="msg" data-id="1">`, `<li id="3" class="msg" data-id="3">`, `<a class="pid" href="#2" aria-label="Message 2">#2</a>`,
		`<span class="who"><b>human</b><span class="sess">/alice<span class="node">@laptop</span></span></span>`,
		`<span class="who"><b>codex</b><span class="sess">/ops<span class="node">@gpu</span></span></span><span class="via" title="The session that wrote it under its name"> · via codex/019a2b3c@gpu</span>`+
			`<span class="via model" title="The model that wrote it"> · gpt-5</span>`,
		`<span class="who"><b>claude-code</b><span class="sess">/95d3e5c1<span class="node">@laptop</span></span></span>`,
		// The harnesses' own icons.
		`class="hicon human"`, `class="hicon codex"`, `class="hicon claude-code"`,
		"<strong>now</strong>",
		// The members, with who is present, and their activity.
		`<span class="name">codex<span class="sub">/ops</span></span><span class="state">present</span>`, "carried by codex/019a2b3c@gpu · active ",
		// The form that says.
		`id="say"`, `action="/r/dev/messages"`, `name="body"`, `name="nonce"`, "Saying as <b>human/alice@laptop</b>")
	lacks(t, r, "No messages yet", "Earlier messages", `class="hicon own"`)
	if i, j, k := strings.Index(r.body, `id="1"`), strings.Index(r.body, `id="2"`), strings.Index(r.body, `id="3"`); !(i < j && j < k) {
		t.Error("messages aren't oldest first")
	}

	// A room's page, as the others', never shows a board's own icons.
	s.setIcon("b", "codex", png)
	lacks(t, s.get("/r/dev"), `class="hicon own"`, "/b/b/i/codex")

	// Without a person, it only reads.
	s = serveRooms(t, post.Identity{}, 0)
	s.chat()
	r = s.get("/r/dev")
	expect(t, scriptless(r), 200, "These pages only read", `agora room say dev -m`, `data-after="3"`)
	lacks(t, r, `id="say"`, `name="nonce"`, `name="body"`, "Saying as")

	// A room without messages.
	s.room("quiet", "")
	r = s.get("/r/quiet")
	expect(t, scriptless(r), 200, "<h1>quiet</h1>", "No messages yet", `data-after="0"`, "0 messages", "No one has joined yet", `<ol id="log" class="messages" data-feed="/r/quiet/messages" data-after="0" aria-label="Messages" aria-live="polite" aria-relevant="additions"></ol>`)
}

// scriptless returns r as it is, but for its one script, the room's own: it
// has no other.
func scriptless(r response) response {
	r.body = strings.Replace(r.body, `<script src="/static/chat.js" nonce="`, `<!-- script src="/static/chat.js" nonce="`, 1)
	r.body = regexp.MustCompile(`<!-- script src="/static/chat.js" nonce="[A-Z2-7]+" defer></script>`).ReplaceAllString(r.body, "")
	return r
}

func TestRoomPageLastMessages(t *testing.T) {
	s := serveRooms(t, post.Identity{}, 0)
	s.room("dev", "Development")
	for i := 1; i <= 120; i++ {
		s.say(alice, "", "", fmt.Sprintf("message %d", i))
	}
	// By default the last 100, with a link to more.
	r := s.get("/r/dev")
	items := messageItems(r.body)
	if len(items) != 100 || items["20"] != "" || items["21"] == "" || items["120"] == "" {
		t.Errorf("the page shows %d messages", len(items))
	}
	expect(t, scriptless(r), 200, `data-after="120"`, `<a class="btn" href="/r/dev?n=200">Earlier messages</a>`)
	r = s.get("/r/dev?n=3")
	expect(t, scriptless(r), 200, `href="/r/dev?n=103"`, `data-after="120"`)
	if items := messageItems(r.body); len(items) != 3 || items["118"] == "" || items["117"] != "" {
		t.Errorf("the page of n=3 shows %v", items)
	}
	// More than the room has shows it all, with no link to more.
	r = s.get("/r/dev?n=120")
	if len(messageItems(r.body)) != 120 || strings.Contains(r.body, "Earlier messages") {
		t.Errorf("the page of n=120 shows %d messages, and links to earlier ones: %v", len(messageItems(r.body)), strings.Contains(r.body, "Earlier messages"))
	}
	r = s.get("/r/dev?n=1000000")
	if len(messageItems(r.body)) != 120 || strings.Contains(r.body, "Earlier messages") {
		t.Errorf("the page of n=1000000 shows %d messages", len(messageItems(r.body)))
	}
	for _, n := range []string{"0", "-3", "abc", "1.5"} {
		r := s.get("/r/dev?n=" + n)
		expect(t, r, 400, "Show at least 1 message", `href="/rooms">See every room</a>`)
		if r.header.Get("Content-Security-Policy") != security {
			t.Errorf("n=%s: policy %q", n, r.header.Get("Content-Security-Policy"))
		}
	}
}

func TestRoomPageStatusesAndMethods(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.chat()
	expect(t, s.get("/r/nope"), 404, "There is no room “nope” on this server.", `href="/rooms">See every room</a>`)
	for _, bad := range []string{"/r/Dev", "/r/-x", "/r/1", "/r/dev%20x"} {
		expect(t, s.get(bad), 400, `href="/rooms">See every room</a>`)
	}
	for _, path := range []string{"/r/dev/", "/r/", "/r", "/rooms/", "/r/dev/nothing", "/r/dev/messages/"} {
		expect(t, s.get(path), 404, "There is no such page.")
	}
	for path, allow := range map[string]string{"/r/dev": "GET, HEAD", "/rooms": "GET, HEAD, POST", "/r/dev/messages": "GET, HEAD, POST"} {
		for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
			if r := s.send(method, path, s.base, nil); r.status != 405 || r.header.Get("Allow") != allow {
				t.Errorf("%s %s = %d, Allow %q; want 405, %q", method, path, r.status, r.header.Get("Allow"), allow)
			}
		}
	}
	if r := s.send(http.MethodPost, "/r/dev", s.base, url.Values{"body": {"x"}}); r.status != 405 {
		t.Errorf("POST /r/dev = %d", r.status)
	}
	if r := s.getHead("/r/dev"); r.status != 200 || r.body != "" || !strings.Contains(r.header.Get("Content-Security-Policy"), "connect-src 'self'") {
		t.Errorf("HEAD /r/dev = %d %q %v", r.status, r.body, r.header)
	}
	if ms, _ := s.store.Messages(context.Background(), "dev", post.LogQuery{N: 10}); len(ms) != 3 {
		t.Errorf("messages = %d", len(ms))
	}
}

func TestRoomMessagesAreRenderedAsText(t *testing.T) {
	s := serveRooms(t, post.Identity{}, 0)
	s.room("dev", "Development")
	s.join(codex, "ops")
	s.thread(codex, "Files", "see")
	s.attach(codex, 1, "shot.png", "image/png", png)
	s.attach(codex, 1, "notes.txt", "text/plain", []byte("plain"))
	s.say(alice, "", "", "see #1 and #2, `#3`, [#1](https://example.com), and the post #1 on board b")
	s.say(claude, "", "", "@all and @codex/ops and @claude-code/95d3 and @gemini, but not `@all`, a@b, or @all/x, nor <b>raw</b> <script>alert(1)</script> [js](javascript:alert(1))")
	s.say(claude, "", "", "![shown](/b/b/a/1/shot.png) ![own](shot.png) ![far](https://example.com/x.png) ![gone](/b/b/a/1/nope.png) ![other](/b/zzz/a/1/shot.png) ![text](/b/b/a/1/notes.txt)")
	s.say(claude, "", "", "**bold** [good](https://example.com) and https://example.org\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```\n@all #1\n```")
	r := s.get("/r/dev")
	body := scriptless(r).body
	expect(t, scriptless(r), 200,
		// A #N stays text, in a link's text too.
		`<p>see #1 and #2, <code>#3</code>, <a href="https://example.com">#1</a>, and the post #1 on board b</p>`,
		// Mentions are marked, as text, and only those that the server stored.
		`<span class="mention">@all</span> and <span class="mention">@codex/ops</span> and <span class="mention">@claude-code/95d3</span> and <span class="mention">@gemini</span>`,
		`but not <code>@all</code>, a@b, or <span class="mention">@all/x</span>, nor`,
		// Raw HTML and links to scripts are left out.
		"raw", "alert(1)",
		// Images only from posts' attachments, by their addresses.
		`<a href="/b/b/a/1/shot.png" class="embed"><img src="/b/b/a/1/shot.png" alt="shown"></a>`,
		`<a href="/b/b/a/1/nope.png" class="image">gone</a>`,
		`<a href="/b/b/a/1/notes.txt" class="image">text</a>`,
		`<a href="https://example.com/x.png" class="image">far</a>`,
		// Otherwise as posts' bodies.
		"<strong>bold</strong>", `<a href="https://example.com">good</a>`, `<a href="https://example.org">https://example.org</a>`, "<table>", "<pre><code>@all #1\n</code></pre>")
	lacks(t, r, `class="ref"`, `/t/1"`, `?author=`, `<a href="/b/b/?`, `<b>raw`, "<script>alert", "javascript:",
		`<img src="shot.png"`, `src="https:`, `<img src="/b/b/a/1/nope.png"`, `src="/b/zzz/`, `<img src="/b/b/a/1/notes.txt"`)
	// The one image of the one message that has one: the icons are drawn.
	if n := strings.Count(body, `<img `); n != 1 {
		t.Errorf("the page has %d images", n)
	}
	// The icons are the harnesses' own, never a board's.
	lacks(t, r, `class="hicon own"`)
	// The fragment has the same.
	for id, item := range messageItems(r.body) {
		if got := messageItems(s.get("/r/dev/messages?after=" + strconv.Itoa(atoi(id)-1)).body)[id]; got != item {
			t.Errorf("message %s in the fragment:\n%s\nwant:\n%s", id, got, item)
		}
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func TestRoomMessagesFragment(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.chat()
	page := messageItems(s.get("/r/dev").body)
	if len(page) != 3 {
		t.Fatalf("the page has %d messages", len(page))
	}
	r := s.get("/r/dev/messages?after=0")
	h := r.header
	if r.status != 200 || h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Security-Policy") != security || h.Get("Referrer-Policy") != "same-origin" {
		t.Errorf("the fragment: %d %v", r.status, h)
	}
	// Only messages, as the page shows them: no page.
	if got := messageItems(r.body); len(got) != 3 || got["1"] != page["1"] || got["2"] != page["2"] || got["3"] != page["3"] {
		t.Errorf("the fragment's messages:\n%v\nthe page's:\n%v", got, page)
	}
	if !strings.HasPrefix(r.body, `<li id="1" class="msg"`) || !strings.HasSuffix(r.body, "</li>") || strings.Count(r.body, "<li ") != 3 || strings.Contains(r.body, "<html") || strings.Contains(r.body, "<ol") {
		t.Errorf("the fragment is %q", r.body)
	}
	if got := messageItems(s.get("/r/dev/messages?after=2").body); len(got) != 1 || got["3"] != page["3"] {
		t.Errorf("after 2: %v", got)
	}
	// A page that has none empty, and the same bytes as the API does for the
	// next ones.
	if r := s.getHead("/r/dev/messages?after=3"); r.status != 200 || r.body != "" {
		t.Errorf("HEAD = %d %q", r.status, r.body)
	}
	for _, bad := range []string{"", "?after=", "?after=-1", "?after=x", "?after=%232", "?after=1.5", "?after=00", "?n=3"} {
		r := s.get("/r/dev/messages" + bad)
		expect(t, r, 400, "after")
		if r.header.Get("Content-Security-Policy") != security {
			t.Errorf("%q: policy %q", bad, r.header.Get("Content-Security-Policy"))
		}
	}
	expect(t, s.get("/r/Dev/messages?after=0"), 400)
	began := time.Now()
	expect(t, s.get("/r/nope/messages?after=0"), 404, `href="/rooms">See every room</a>`)
	if time.Since(began) > 5*time.Second {
		t.Error("a room that doesn't exist was held")
	}
	// At most 100 at a time.
	for i := 4; i <= 130; i++ {
		s.say(alice, "", "", fmt.Sprintf("message %d", i))
	}
	if got := messageItems(s.get("/r/dev/messages?after=0").body); len(got) != 100 || got["100"] == "" || got["101"] != "" {
		t.Errorf("the first fragment has %d messages", len(got))
	}
	if got := messageItems(s.get("/r/dev/messages?after=100").body); len(got) != 30 || got["101"] == "" || got["130"] == "" {
		t.Errorf("the second fragment has %d messages", len(got))
	}
}

func TestRoomMessagesHeld(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.chat()
	// A request that has nothing to answer is held until a message arrives,
	// and then answers at once, with it.
	held := s.getAsync("/r/dev/messages?after=3")
	select {
	case r := <-held:
		t.Fatalf("the request wasn't held: %d %q", r.status, r.body)
	case <-time.After(700 * time.Millisecond):
	}
	said := time.Now()
	id := s.say(claude, "", "", "arrived")
	select {
	case r := <-held:
		if r.status != 200 || r.header.Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(r.body, fmt.Sprintf(`<li id="%d" class="msg"`, id)) || !strings.Contains(r.body, "arrived") || strings.Count(r.body, "<li ") != 1 {
			t.Errorf("the held request answered %d %v %q", r.status, r.header, r.body)
		}
		if d := time.Since(said); d > 3*time.Second {
			t.Errorf("the held request answered %v after the message", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held request didn't answer when a message arrived")
	}
	// A message that the form says wakes it as well.
	held = s.getAsync("/r/dev/messages?after=" + strconv.FormatInt(id, 10))
	select {
	case r := <-held:
		t.Fatalf("the request wasn't held: %d %q", r.status, r.body)
	case <-time.After(700 * time.Millisecond):
	}
	location(t, s.post("/r/dev/messages", url.Values{"body": {"from the form"}, "nonce": {"n1"}}), 303, fmt.Sprintf("/r/dev#%d", id+1))
	select {
	case r := <-held:
		if r.status != 200 || !strings.Contains(r.body, "from the form") || !strings.Contains(r.body, `<b>human</b><span class="sess">/alice`) {
			t.Errorf("the held request answered %d %q", r.status, r.body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held request didn't answer when the form said a message")
	}
	// Messages that are there already are answered at once.
	began := time.Now()
	if r := s.get("/r/dev/messages?after=0"); r.status != 200 || strings.Count(r.body, "<li ") != 5 || time.Since(began) > 3*time.Second {
		t.Errorf("after 0: %d, %d messages, %v", r.status, strings.Count(r.body, "<li "), time.Since(began))
	}
	// Only a request that waits is held.
	began = time.Now()
	if r := s.getHead("/r/dev/messages?after=5"); r.status != 200 || r.body != "" || time.Since(began) > 3*time.Second {
		t.Errorf("HEAD = %d %q after %v", r.status, r.body, time.Since(began))
	}
}

func TestRoomMessagesHeldUntilTheTimeIsUp(t *testing.T) {
	s := serveRooms(t, post.Identity{}, 400*time.Millisecond)
	s.chat()
	began := time.Now()
	r := s.get("/r/dev/messages?after=3")
	if d := time.Since(began); r.status != 200 || r.body != "" || r.header.Get("Content-Type") != "text/html; charset=utf-8" || d < 300*time.Millisecond || d > 5*time.Second {
		t.Errorf("after %v: %d %v %q", d, r.status, r.header, r.body)
	}
	// An id that the room hasn't reached is held in the same way.
	began = time.Now()
	if r := s.get("/r/dev/messages?after=999"); r.status != 200 || r.body != "" || time.Since(began) < 300*time.Millisecond {
		t.Errorf("after 999: %d %q after %v", r.status, r.body, time.Since(began))
	}
}

func TestRoomHoldDefaultsToHalfAMinute(t *testing.T) {
	if hold := newPages(&server{}).hold; hold != 30*time.Second {
		t.Errorf("the default hold is %v", hold)
	}
	if hold := newPages(&server{Options: Options{RoomHold: 3 * time.Second}}).hold; hold != 3*time.Second {
		t.Errorf("hold = %v", hold)
	}
}

func TestShutdownAnswersRoomsHeldMessages(t *testing.T) {
	st := openRooms(t, nil)
	if _, _, err := st.CreateRoom(context.Background(), alice, post.NewRoom{ID: "dev"}); err != nil {
		t.Fatal(err)
	}
	asked := make(chan struct{}, 1)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, ln, Options{Store: readingStore{Store: st, t: t, asked: asked}, Version: "test", Logf: t.Logf})
	}()
	s := &site{t: t, base: "http://" + ln.Addr().String(), store: st, http: http.DefaultClient}
	held := s.getAsync("/r/dev/messages?after=0")
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the server never got the request")
	}
	// The request is waiting, or about to.
	time.Sleep(100 * time.Millisecond)
	stopped := time.Now()
	cancel()
	select {
	case r := <-held:
		if r.status != 200 || r.body != "" || time.Since(stopped) > 3*time.Second {
			t.Errorf("the held request answered %d %q after %v", r.status, r.body, time.Since(stopped))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held request wasn't answered when the server shut down")
	}
	select {
	case err := <-done:
		if err != nil || time.Since(stopped) > 3*time.Second {
			t.Errorf("Run = %v after %v", err, time.Since(stopped))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the server kept running for a request that waits")
	}
}

func TestRoomPagesOnlyRead(t *testing.T) {
	c := &clock{at: time.Now().Add(-time.Hour).Truncate(time.Second)}
	st := openRooms(t, c)
	s := serveStore(t, st, readingStore{Store: st, t: t}, alice, 100*time.Millisecond)
	s.chat()
	s.join(claude, "")
	unread := func() post.RoomUnread {
		u, err := st.RoomUnread(context.Background(), codex, "dev", post.RoomUnreadRequest{All: true})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	was := unread()
	if was.Cursor == 3 || len(was.Messages) == 0 {
		t.Fatalf("unread = %+v", was)
	}
	// After the request for unread messages, which keeps that it asked for
	// every one.
	before, err := st.Members(context.Background(), "dev")
	if err != nil || len(before) != 2 || before[0].Member != "codex/ops" || !before[0].All {
		t.Fatalf("members = %+v, %v", before, err)
	}
	c.advance(10 * time.Minute)
	for _, path := range []string{"/rooms", "/r/dev", "/r/dev?n=1", "/r/dev/messages?after=0", "/r/dev/messages?after=3", "/", "/b/b/"} {
		if r := s.get(path); r.status != 200 {
			t.Errorf("%s = %d", path, r.status)
		}
	}
	s.getHead("/r/dev")
	// Saying through the form moves no one's cursor, either.
	location(t, s.post("/r/dev/messages", url.Values{"body": {"hi"}}), 303, "/r/dev#4")
	after, err := st.Members(context.Background(), "dev")
	if err != nil || len(after) != 2 {
		t.Fatalf("members = %+v, %v", after, err)
	}
	for i := range before {
		b, a := before[i], after[i]
		b.Present, a.Present = false, false
		b.Waiting, a.Waiting = false, false
		if a != b {
			t.Errorf("a page changed the member %s:\n%+v\nwas:\n%+v", a.Member, a, b)
		}
	}
	if got := unread(); got.Cursor != was.Cursor || len(got.Messages) != len(was.Messages)+1 {
		t.Errorf("unread = %+v, was %+v", got, was)
	}
}

func TestSayForm(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.room("dev", "Development")
	m := nonceField.FindStringSubmatch(s.get("/r/dev").body)
	if m == nil {
		t.Fatal("/r/dev has no nonce")
	}
	fields := url.Values{"body": {"hello @all\n\nsee <b>this</b>"}, "nonce": {m[1]}}
	location(t, s.post("/r/dev/messages", fields), 303, "/r/dev#1")
	// The same nonce says it once, and leads to it.
	location(t, s.post("/r/dev/messages", fields), 303, "/r/dev#1")
	ms, err := s.store.Messages(context.Background(), "dev", post.LogQuery{N: 10})
	if err != nil || len(ms) != 1 || ms[0].Author != "human/alice@laptop" || strings.TrimSpace(ms[0].Body) != "hello @all\n\nsee <b>this</b>" || len(ms[0].Mentions) != 1 || ms[0].Mentions[0] != "all" {
		t.Fatalf("messages = %+v, %v", ms, err)
	}
	// A nonce of its own, each time the form is shown.
	m2 := nonceField.FindStringSubmatch(s.get("/r/dev").body)
	if m2 == nil || m2[1] == m[1] {
		t.Errorf("second nonce = %v", m2)
	}
	location(t, s.post("/r/dev/messages", url.Values{"body": {"again"}, "nonce": {m2[1]}}), 303, "/r/dev#2")
	location(t, s.post("/r/dev/messages", url.Values{"body": {"no nonce"}}), 303, "/r/dev#3")
	location(t, s.post("/r/dev/messages", url.Values{"body": {"no nonce"}}), 303, "/r/dev#4")

	// What it rejects, with what was typed, the reason, and its nonce.
	r := s.post("/r/dev/messages", url.Values{"body": {" \n"}, "nonce": {"abc"}})
	expect(t, scriptless(r), 400, "A message needs a body.", `name="nonce" value="abc"`, `id="say"`, "<h1>Development</h1>", `class="alert"`)
	r = s.post("/r/dev/messages", url.Values{"body": {"typed text <i>here</i>"}, "nonce": {"not valid!"}})
	expect(t, scriptless(r), 400, "Invalid nonce", "typed text &lt;i&gt;here&lt;/i&gt;", `name="nonce" value="not valid!"`)
	// A room that isn't there, as when it was typed in a form for another
	// server, and one that isn't an id.
	r = s.post("/r/nope/messages", url.Values{"body": {"typed while it went away"}})
	expect(t, r, 404, "No room", "typed while it went away", "Nothing was saved", `href="/rooms">See every room</a>`)
	expect(t, s.post("/r/Nope/messages", url.Values{"body": {"typed"}}), 400, "typed", "Nothing was saved")
	// Only from the pages themselves, and nothing else is said.
	for _, origin := range []string{"", "http://evil.example", "null"} {
		expect(t, s.send(http.MethodPost, "/r/dev/messages", origin, url.Values{"body": {"evil"}}), 403, "come from these pages")
	}
	expect(t, s.post("/r/dev/messages", url.Values{"body": {strings.Repeat("x", 1<<20)}}), 413)
	if ms, _ := s.store.Messages(context.Background(), "dev", post.LogQuery{N: 10}); len(ms) != 4 {
		t.Errorf("messages = %d", len(ms))
	}

	// Without a person, pages only read.
	s = serveRooms(t, post.Identity{}, 0)
	s.room("dev", "Development")
	r = s.post("/r/dev/messages", url.Values{"body": {"x"}})
	expect(t, r, 405)
	if r.header.Get("Allow") != "GET, HEAD" {
		t.Errorf("Allow = %q", r.header.Get("Allow"))
	}
	if ms, _ := s.store.Messages(context.Background(), "dev", post.LogQuery{N: 10}); len(ms) != 0 {
		t.Errorf("a read-only page said %+v", ms)
	}
	if r := s.send(http.MethodPut, "/r/dev/messages", s.base, nil); r.status != 405 || r.header.Get("Allow") != "GET, HEAD" {
		t.Errorf("PUT = %d, Allow %q", r.status, r.header.Get("Allow"))
	}
}

// policyOf is the Content-Security-Policy that a room's page should have, by
// the random value of its script: it lets only that script run and send
// requests, to the server's own origin only.
func policyOf(nonce string) string {
	return "default-src 'none'; script-src 'nonce-" + nonce + "'; connect-src 'self'; style-src 'self'; img-src 'self' data:; " +
		"form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
}

var chatScript = regexp.MustCompile(`<script src="/static/chat\.js" nonce="([A-Z2-7]+)" defer></script>`)

func TestRoomPolicy(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.chat()
	s.thread(codex, "T", "body")
	s.markBoard()
	nonces := map[string]bool{}
	for _, path := range []string{"/r/dev", "/r/dev?n=1", "/r/dev#say"} {
		r := s.get(path)
		m := chatScript.FindStringSubmatch(r.body)
		if m == nil || len(m[1]) < 20 || nonces[m[1]] || strings.Count(strings.ToLower(r.body), "<script") != 1 {
			t.Fatalf("%s: the page's script has %v; it has %d scripts", path, m, strings.Count(strings.ToLower(r.body), "<script"))
		}
		nonces[m[1]] = true
		if got := r.header.Get("Content-Security-Policy"); got != policyOf(m[1]) {
			t.Errorf("%s: policy %q, want %q", path, got, policyOf(m[1]))
		}
	}
	// The form's answer that shows the page again has the policy of its script.
	r := s.post("/r/dev/messages", url.Values{"body": {" "}})
	if m := chatScript.FindStringSubmatch(r.body); r.status != 400 || m == nil || r.header.Get("Content-Security-Policy") != policyOf(m[1]) || nonces[m[1]] {
		t.Errorf("the refused form: %d %v %v", r.status, m, r.header)
	}
	// No other page allows requests, or any script but the map's.
	for _, path := range []string{"/", "/rooms", "/b/b/", "/b/b/t/1", "/b/b/tags", "/b/b/icons", "/b/b/new", "/b/b/t/1/history", "/b/nope/", "/nope",
		"/r/nope", "/r/Bad", "/r/dev?n=0", "/r/dev/messages?after=0", "/r/dev/messages", "/r/nope/messages?after=0", "/static/chat.js", "/static/style.css"} {
		r := s.get(path)
		if got := r.header.Get("Content-Security-Policy"); got != security || strings.Contains(r.body, "<script") {
			t.Errorf("%s: policy %q, %d scripts", path, got, strings.Count(r.body, "<script"))
		}
	}
	for _, r := range []response{s.post("/rooms", url.Values{"id": {"Bad"}}), s.post("/r/nope/messages", url.Values{"body": {"x"}})} {
		if got := r.header.Get("Content-Security-Policy"); got != security || r.status < 400 {
			t.Errorf("an answer of status %d has the policy %q", r.status, got)
		}
	}
	m := s.get("/b/b/explore")
	if got := m.header.Get("Content-Security-Policy"); got != s.mapPolicy(m) || strings.Contains(got, "connect-src") || got == security {
		t.Errorf("the map's policy is %q", got)
	}
	if strings.Contains(security, "connect-src") || strings.Contains(policyFor("X"), "connect-src") {
		t.Error("a policy but the room's allows requests")
	}
}

func TestChatScript(t *testing.T) {
	raw, err := files.ReadFile("static/chat.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	// It reaches no one but its own server, with one kind of request, and
	// writes nothing.
	for _, word := range []string{"XMLHttpRequest", "WebSocket", "EventSource", "sendBeacon", "importScripts", "Worker", "innerHTML", "outerHTML", "insertAdjacentHTML",
		"document.write", "eval", "Function(", "import(", "import ", "require(", "localStorage", "sessionStorage", "document.cookie", "navigator", "location",
		"Request(", "FormData", "method", "headers", "body:", "POST", "PUT", "DELETE", "PATCH", "http:", "https:", "ws:", "://", "setAttribute('style'"} {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(word)).MatchString(src) {
			t.Errorf("the script has %q", word)
		}
	}
	if strings.Count(src, "fetch(") != 1 || !strings.Contains(src, "fetch(feed + '?after=' + last, {signal})") {
		t.Error("the script asks for anything but the feed after the last message")
	}
	// The feed is the page's, which the script checks to be a room's messages.
	if !strings.Contains(src, "const feed = log ? log.dataset.feed : '';") || strings.Count(src, "feed =") != 1 {
		t.Error("the script's feed comes from elsewhere than the page")
	}
	if regexp.MustCompile("[\"'`]/").MatchString(src) {
		t.Error("the script has an address")
	}
	guard := regexp.MustCompile(`if \(!/(.+)/\.test\(feed\)\) return;`).FindStringSubmatch(src)
	if guard == nil {
		t.Fatal("the script doesn't check its feed")
	}
	only, err := regexp.Compile(strings.ReplaceAll(guard[1], `\/`, "/"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ok := range []string{"/r/dev/messages", "/r/a/messages", "/r/" + strings.Repeat("a", 32) + "/messages", "/r/a-1/messages"} {
		if !only.MatchString(ok) {
			t.Errorf("the script refuses %q", ok)
		}
	}
	for _, bad := range []string{"", "undefined", "//evil.example/r/dev/messages", "https://evil.example/r/dev/messages", "/r/dev/messages?after=1", "/r/dev/messages/", "/r/dev/messages\n/x",
		"/r/Dev/messages", "/r/dev/../messages", "/r/dev/members", "/b/b/t/1", "/api/rooms/dev/messages", "/r//messages", "/r/" + strings.Repeat("a", 33) + "/messages", "x/r/dev/messages"} {
		if only.MatchString(bad) {
			t.Errorf("the script accepts %q", bad)
		}
	}
	// What the pages give it passes, whatever the room is called.
	s := serveRooms(t, alice, 0)
	for _, id := range []string{"a", "dev", "a-b-c-1", "r" + strings.Repeat("0", 31)} {
		s.room(id, "")
		m := regexp.MustCompile(`data-feed="([^"]*)"`).FindStringSubmatch(s.get("/r/" + id).body)
		if m == nil || m[1] != "/r/"+id+"/messages" || !only.MatchString(m[1]) {
			t.Errorf("room %s: the page's feed is %v", id, m)
		}
	}
	r := s.get("/static/chat.js")
	if r.status != 200 || r.header.Get("Content-Type") != "text/javascript; charset=utf-8" || r.header.Get("Content-Security-Policy") != security || r.header.Get("X-Content-Type-Options") != "nosniff" || r.body != src {
		t.Errorf("the script is sent with %d %v", r.status, r.header)
	}
}
