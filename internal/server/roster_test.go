package server

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/post"
)

// A room's roster, its check, closing and reopening it, and its creator's
// removals, through the API.
func TestAPIRoster(t *testing.T) {
	base, _ := start(t, post.Identity{})
	ctx := context.Background()
	cx := client.New(base, "", codex)
	r, err := cx.CreateRoom(ctx, post.NewRoom{ID: "dev", Roster: []string{"codex/ops", "claude-code/rev"}})
	if err != nil || !slices.Equal(r.Roster, []string{"codex/ops", "claude-code/rev"}) {
		t.Fatalf("CreateRoom = %+v, %v", r, err)
	}
	if _, err := cx.Join(ctx, "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.New(base, "", claude).Join(ctx, "dev", post.JoinRequest{}); err != nil {
		t.Fatal(err)
	}
	creator := map[string]string{"Agora-Author": codex.Header()}
	other := map[string]string{"Agora-Author": claude.Header()}
	for _, c := range []struct {
		method, path, body string
		headers            map[string]string
		status             int
		contains           string
	}{
		{"GET", "/api/rooms", "", nil, 200, `"roster":["codex/ops","claude-code/rev"],"closed":null`},
		{"POST", "/api/rooms", `{"id": "x", "roster": ["codex"]}`, creator, 400, "invalid roster member"},
		{"POST", "/api/rooms", `{"id": "x", "roster": ["codex/a", "codex/a"]}`, creator, 400, "twice"},
		{"POST", "/api/rooms", `{"id": "y"}`, creator, 201, `"roster":[]`},
		{"PATCH", "/api/rooms/dev", `{"roster": ["codex/ops"]}`, other, 403, ""},
		{"PATCH", "/api/rooms/dev", `{"roster": ["Codex/ops"]}`, creator, 400, ""},
		{"PATCH", "/api/rooms/dev", `{"closed": "yes"}`, creator, 400, ""},
		{"PATCH", "/api/rooms/dev", `{"roster": ["codex/ops"]}`, creator, 200, `"roster":["codex/ops"]`},
		{"GET", "/api/rooms/dev/check", "", nil, 200, `[{"member":"codex/ops","rostered":true,"joined":true,"present":true,"carrier":"codex/019a2b3c@gpu","delivery":"untested","top_level":true,"claimed":"","ready":true,"failure":null},{"member":"claude-code/95d3e5c1-1111","rostered":false,`},
		{"HEAD", "/api/rooms/dev/check", "", nil, 200, ""},
		{"POST", "/api/rooms/dev/check", "", nil, 405, ""},
		{"GET", "/api/rooms/nope/check", "", nil, 404, ""},
		{"GET", "/api/rooms/Dev/check", "", nil, 400, ""},
		// The creator removes a member, as people do.
		{"DELETE", "/api/rooms/dev/members/claude-code/95d3e5c1-1111", "", creator, 200, `"name":"95d3e5c1-1111"`},
		{"PATCH", "/api/rooms/dev", `{"closed": true}`, other, 403, ""},
		{"PATCH", "/api/rooms/dev", `{"closed": true}`, creator, 200, `"closed":"`},
		// A closed room takes nothing, and is read as before.
		{"POST", "/api/rooms/dev/messages", `{"body": "x"}`, creator, 410, "is closed"},
		{"POST", "/api/rooms/dev/member", `{"name": "ops"}`, creator, 410, "is closed"},
		{"POST", "/api/rooms/dev/unread", `{"wait": 30}`, creator, 410, ""},
		{"POST", "/api/rooms/dev/seen", `{"upto": 0}`, creator, 410, ""},
		{"POST", "/api/rooms/dev/failed", `{"upto": 0, "error": "x"}`, creator, 410, ""},
		{"GET", "/api/rooms/dev/messages", "", nil, 200, ""},
		{"GET", "/api/rooms/dev/members", "", nil, 200, "[]"},
		{"GET", "/api/rooms/dev/check", "", nil, 200, `"joined":false`},
		{"PATCH", "/api/rooms/dev", `{"closed": false}`, creator, 200, `"closed":null`},
		{"POST", "/api/rooms/dev/member", `{"name": "ops"}`, creator, 201, ""},
	} {
		status, h, data := nameAPI(t, c.method, base+c.path, c.body, c.headers)
		if status != c.status || !strings.Contains(data, c.contains) {
			t.Errorf("%s %s %s: %d %s, want %d with %s", c.method, c.path, c.body, status, data, c.status, c.contains)
		}
		if status == 405 && h.Get("Allow") != "GET, HEAD" {
			t.Errorf("%s %s: Allow %q", c.method, c.path, h.Get("Allow"))
		}
	}
	// The client knows 410 as Gone.
	closed := true
	if _, err := cx.BindRoom(ctx, "dev", post.RoomBinding{Closed: &closed}); err != nil {
		t.Fatal(err)
	}
	if _, err := cx.Say(ctx, "dev", post.NewMessage{Body: "x"}); post.KindOf(err) != post.Gone {
		t.Errorf("Say in a closed room = %v", err)
	}
	if cs, err := cx.Check(ctx, "dev"); err != nil || len(cs) != 1 || cs[0].Member != "codex/ops" || cs[0].Joined {
		t.Errorf("Check = %+v, %v", cs, err)
	}
}

// The room's page shows its roster, each member checked, and closes and
// reopens the room, as the person.
func TestRoomPageRoster(t *testing.T) {
	s := serveRooms(t, alice, 0)
	ctx := context.Background()
	if _, _, err := s.store.CreateRoom(ctx, alice, post.NewRoom{ID: "dev", Roster: []string{"codex/ops", "claude-code/rev"}}); err != nil {
		t.Fatal(err)
	}
	s.join(codex, "ops")
	r := scriptless(s.get("/r/dev"))
	expect(t, r, 200, `<h3>Roster</h3>`, `<span class="name">codex/ops</span><span class="state">ready</span>`,
		`<span class="name">claude-code/rev</span><span class="state">not ready</span>`, `<span class="seen undeliverable">not joined</span>`,
		`<form class="card box close-room" action="/r/dev/close" method="post">`, `<form id="say"`, "agora room check dev")
	lacks(t, r, `action="/r/dev/reopen"`, `class="closed"`)

	location(t, s.post("/r/dev/close", url.Values{}), 303, "/r/dev")
	r = scriptless(s.get("/r/dev"))
	expect(t, r, 200, `<span class="closed">closed <time`, "This room is closed", `action="/r/dev/reopen"`, `<span class="state">not ready</span>`)
	lacks(t, r, `<form id="say"`, `action="/r/dev/close"`, `value="codex/ops"`)
	expect(t, scriptless(s.get("/rooms")), 200, `<span class="closed">closed <time`)
	expect(t, s.post("/r/dev/messages", url.Values{"body": {"hi"}, "nonce": {"n1"}}), 410, "is closed")
	if got := s.get("/r/dev/close"); got.status != 405 || got.header.Get("Allow") != "POST" {
		t.Errorf("GET /r/dev/close = %d, Allow %q", got.status, got.header.Get("Allow"))
	}

	location(t, s.post("/r/dev/reopen", url.Values{}), 303, "/r/dev")
	r = scriptless(s.get("/r/dev"))
	expect(t, r, 200, `<form id="say"`, `action="/r/dev/close"`)
	lacks(t, r, `class="closed"`)
	expect(t, s.post("/r/nope/close", url.Values{}), 404)

	// Without a person, the page closes nothing.
	s = serveRooms(t, post.Identity{}, 0)
	s.room("dev", "Development")
	lacks(t, s.get("/r/dev"), "close-room")
	for _, path := range []string{"/r/dev/close", "/r/dev/reopen"} {
		expect(t, s.send(http.MethodPost, path, s.base, url.Values{}), 405)
	}
	if rs, err := s.store.Rooms(ctx); err != nil || rs[0].Closed != nil {
		t.Errorf("Rooms = %+v, %v", rs, err)
	}
}
