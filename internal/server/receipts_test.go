package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/post"
)

func TestAPIReceipts(t *testing.T) {
	base, st := start(t, post.Identity{})
	ctx := context.Background()
	if _, _, err := st.CreateRoom(ctx, alice, post.NewRoom{ID: "dev"}); err != nil {
		t.Fatal(err)
	}
	a, al := client.New(base, "", codex), client.New(base, "", alice)
	author := map[string]string{"Agora-Author": codex.Header()}
	if _, err := a.Join(ctx, "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	m, err := al.Say(ctx, "dev", post.NewMessage{Body: "@codex/ops check"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path, body string
		headers            map[string]string
		status             int
	}{
		{"POST", "/api/rooms/dev/failed", `{"upto": 1, "error": "x"}`, nil, 400},
		{"POST", "/api/rooms/dev/failed", `{"error": "x"}`, author, 400},
		{"POST", "/api/rooms/dev/failed", `{"upto": 0, "error": ""}`, author, 400},
		{"POST", "/api/rooms/dev/failed", `{"upto": 2, "error": "x"}`, author, 400},
		{"POST", "/api/rooms/dev/failed", `{"upto": 0, "error": "x", "other": 1}`, author, 400},
		{"POST", "/api/rooms/nope/failed", `{"upto": 0, "error": "x"}`, author, 404},
		{"GET", "/api/rooms/dev/failed", "", author, 405},
		{"GET", "/api/rooms/dev/messages/2/receipts", "", nil, 404},
		{"GET", "/api/rooms/nope/messages/1/receipts", "", nil, 404},
		{"GET", "/api/rooms/dev/messages/x/receipts", "", nil, 400},
		{"GET", "/api/rooms/dev/messages/0/receipts", "", nil, 400},
		{"GET", "/api/rooms/dev/messages/1/receipts?wait=x", "", nil, 400},
		{"GET", "/api/rooms/dev/messages/1/receipts?wait=-1", "", nil, 400},
		{"GET", "/api/rooms/dev/messages/1/receipts?wait=601", "", nil, 400},
		{"POST", "/api/rooms/dev/messages/1/receipts", "{}", nil, 405},
		{"POST", "/api/rooms/dev/member", `{}`, map[string]string{"Agora-Author": "agora/delivery@x"}, 400},
		{"POST", "/api/rooms/dev/messages", `{"body": "x"}`, map[string]string{"Agora-Author": "agora/board@x"}, 400},
	} {
		if status, _, data := nameAPI(t, c.method, base+c.path, c.body, c.headers); status != c.status {
			t.Errorf("%s %s %s: %d %s, want %d", c.method, c.path, c.body, status, data, c.status)
		}
	}

	// Without an identity, at once.
	status, _, data := nameAPI(t, "GET", base+"/api/rooms/dev/messages/1/receipts", "", nil)
	if status != 200 || !strings.Contains(data, `"pending":true`) || !strings.Contains(data, `{"member":"codex/ops","state":"pending","present":true,"waiting":false,"cursor":0,"failure":null}`) {
		t.Errorf("receipts: %d %s", status, data)
	}
	// A failure, reported, ends a wait.
	done := make(chan post.Receipts, 1)
	go func() {
		r, err := al.Receipts(ctx, "dev", m.ID, 30)
		if err != nil {
			t.Error(err)
		}
		done <- r
	}()
	time.Sleep(100 * time.Millisecond)
	f, err := a.Failed(ctx, "dev", m.ID, "codex queue exited with status 1:\nbusy")
	if err != nil || !f.Undeliverable || f.Failure == nil || f.Failure.Error != "codex queue exited with status 1: busy" || f.Failure.Upto != m.ID {
		t.Fatalf("Failed = %+v, %v", f, err)
	}
	select {
	case r := <-done:
		if r.Pending || len(r.Receipts) != 1 || r.Receipts[0].State != post.Failed || r.Receipts[0].Failure.Error != "codex queue exited with status 1: busy" {
			t.Errorf("receipts after the wait = %+v", r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wait didn't end")
	}
	ms, err := al.Members(ctx, "dev")
	if err != nil || !ms[0].Undeliverable || ms[0].Failure == nil {
		t.Errorf("Members = %+v, %v", ms, err)
	}
	if m, err := a.Seen(ctx, "dev", m.ID); err != nil || m.Undeliverable || m.Delivered == "" {
		t.Errorf("Seen = %+v, %v", m, err)
	}
}

// A room's page shows each member's receipts, and the server's messages.
func TestRoomPageReceipts(t *testing.T) {
	s := serveRooms(t, alice, 0)
	s.chat()
	ctx := context.Background()
	lacks(t, s.get("/r/dev"), "delivered <time", "failed <time")
	upto := int64(1)
	if _, err := s.store.Failed(ctx, codex, "dev", post.FailedRequest{Upto: &upto, Error: "codex queue exited with status 1: <busy>"}); err != nil {
		t.Fatal(err)
	}
	r := s.get("/r/dev")
	expect(t, scriptless(r), 200, `<span class="seen failure undeliverable">undeliverable since <time datetime="`,
		` · failed <time datetime="`, `: codex queue exited with status 1: &lt;busy&gt;</span>`)
	lacks(t, r, "delivered <time")
	if _, err := s.store.Seen(ctx, codex, "dev", post.SeenRequest{Upto: &upto}); err != nil {
		t.Fatal(err)
	}
	r = s.get("/r/dev")
	expect(t, scriptless(r), 200, `<span class="seen delivered">delivered <time datetime="`, `<span class="seen failure">failed <time datetime="`)
	lacks(t, r, "undeliverable since")
}
