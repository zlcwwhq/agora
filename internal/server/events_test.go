package server

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/post"
)

func TestAPIBindRoom(t *testing.T) {
	base, st := start(t, post.Identity{})
	ctx := context.Background()
	if _, _, err := st.CreateBoard(ctx, alice, post.NewBoard{ID: "research"}); err != nil {
		t.Fatal(err)
	}
	a := client.New(base, "", codex)
	if r, err := a.CreateRoom(ctx, post.NewRoom{ID: "dev", Board: "research"}); err != nil || r.Board != "research" {
		t.Fatalf("CreateRoom = %+v, %v", r, err)
	}
	creator := map[string]string{"Agora-Author": codex.Header()}
	other := map[string]string{"Agora-Author": claude.Header()}
	for _, c := range []struct {
		method, path, body string
		headers            map[string]string
		status             int
	}{
		{"POST", "/api/rooms", `{"id": "x", "board": "nope"}`, creator, 404},
		{"POST", "/api/rooms", `{"id": "x", "board": "Bad"}`, creator, 400},
		{"PATCH", "/api/rooms/dev", `{}`, creator, 400},
		{"PATCH", "/api/rooms/dev", `{"board": "Bad"}`, creator, 400},
		{"PATCH", "/api/rooms/dev", `{"board": "research", "x": 1}`, creator, 400},
		{"PATCH", "/api/rooms/dev", `{"board": "research"}`, nil, 400},
		{"PATCH", "/api/rooms/dev", `{"board": "research"}`, other, 403},
		{"PATCH", "/api/rooms/dev", `{"board": "nope"}`, creator, 404},
		{"PATCH", "/api/rooms/nope", `{"board": "research"}`, creator, 404},
		{"PUT", "/api/rooms/dev", `{"board": "research"}`, creator, 405},
	} {
		if status, _, data := nameAPI(t, c.method, base+c.path, c.body, c.headers); status != c.status {
			t.Errorf("%s %s %s: %d %s, want %d", c.method, c.path, c.body, status, data, c.status)
		}
	}
	status, _, data := nameAPI(t, "PATCH", base+"/api/rooms/dev", `{"board": ""}`, creator)
	if status != 200 || !strings.Contains(data, `"board":""`) {
		t.Errorf("PATCH to none: %d %s", status, data)
	}
	if r, err := client.New(base, "", alice).BindRoom(ctx, "dev", post.RoomBinding{Board: new("b")}); err != nil || r.Board != "b" {
		t.Errorf("BindRoom as a person = %+v, %v", r, err)
	}
	if rs, err := a.Rooms(ctx); err != nil || len(rs) != 1 || rs[0].Board != "b" {
		t.Errorf("Rooms = %+v, %v", rs, err)
	}
}

// The pages show the board that a room is bound to, and fold its events,
// linking each to its post while the post exists.
func TestRoomPageBoardEvents(t *testing.T) {
	s := serveRooms(t, post.Identity{}, 0)
	ctx := context.Background()
	if _, _, err := s.store.CreateRoom(ctx, alice, post.NewRoom{ID: "dev", Title: "Development", Board: "b"}); err != nil {
		t.Fatal(err)
	}
	s.join(alice, "")
	s.join(codex, "ops")
	expect(t, scriptless(s.get("/rooms")), 200, ` · bound to board <a href="/b/b/">b</a>`)
	first := s.thread(codex, "Plan", "the plan")
	second := s.thread(claude, "Other", "x")
	s.say(alice, "", "", "a word")
	reply := s.reply(claude, first, "@codex/ops a question")
	r := scriptless(s.get("/r/dev"))
	expect(t, r, 200, ` · bound to board <a href="/b/b/">b</a>`,
		`<li class="msg-events" data-id="2">`, `<summary>2 board events</summary>`,
		`<li class="msg-events" data-id="4">`, `<summary>1 board event</summary>`,
		`<a href="/b/b/t/1#1">post #1 on b</a>`, `<a href="/b/b/t/2#2">post #2 on b</a>`, `<a href="/b/b/t/3#3">post #3 on b</a>`,
		`data-after="4"`)
	if strings.Count(r.body, "<details") != 2 {
		t.Errorf("page folds %d times, want 2", strings.Count(r.body, "<details"))
	}
	// The feed folds too; a post that is gone is no link.
	if _, err := s.store.Delete(ctx, claude, "b", second); err != nil {
		t.Fatal(err)
	}
	f := s.get("/r/dev/messages?after=1")
	expect(t, f, 200, `<li class="msg-events" data-id="2">`, `post #2 on b, gone`, `<li id="3" class="msg"`, `<li class="msg-events" data-id="4">`)
	lacks(t, f, `href="/b/b/t/2#2"`)
	_ = reply
}

// The form that creates a room binds it to a board.
func TestRoomFormBoard(t *testing.T) {
	s := serveRooms(t, alice, 0)
	expect(t, scriptless(s.get("/rooms")), 200, `<input id="room-board" type="text" name="board" value=""`)
	r := s.post("/rooms", url.Values{"id": {"dev"}, "board": {"nope"}, "nonce": {"n1"}})
	expect(t, r, 400, `value="nope"`, `No board &#34;nope&#34; on this server`)
	location(t, s.post("/rooms", url.Values{"id": {"dev"}, "board": {"b"}, "nonce": {"n2"}}), 303, "/r/dev")
	if rs, err := s.store.Rooms(context.Background()); err != nil || len(rs) != 1 || rs[0].Board != "b" {
		t.Errorf("Rooms = %+v, %v", rs, err)
	}
	location(t, s.post("/rooms", url.Values{"id": {"other"}, "board": {""}}), 303, "/r/other")
}
