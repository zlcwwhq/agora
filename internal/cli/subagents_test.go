package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

func TestSubagentsShownApart(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	e.ok(t, "boards", "create", "proj", "--as", "human/alice")
	e.vars["AGORA_BOARD"] = "proj"
	const parent = "1a2b3c4d-0000-4000-8000-000000000009"
	asParent := []string{"--as", "claude-code/" + parent}
	asA := []string{"--as", "claude-code/" + parent + ".haiku-a"}
	asB := []string{"--as", "claude-code/" + parent + ".haiku-b"}
	e.ok(t, append([]string{"post", "--title", "Plan", "-m", "split it"}, asParent...)...)
	e.ok(t, append([]string{"post", "--title", "Part A", "-m", "done"}, asA...)...)
	e.ok(t, append([]string{"post", "--title", "Part B", "-m", "done"}, asB...)...)

	out := e.ok(t, "list")
	for _, want := range []string{"claude-code/1a2b3c4d@testbox", "claude-code/1a2b3c4d.haiku-a@testbox", "claude-code/1a2b3c4d.haiku-b@testbox"} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %s:\n%s", want, out)
		}
	}
	var threads []post.Thread
	e.json(t, &threads, "list", "--author", "claude-code/1a2b3c4d.haiku-a")
	if len(threads) != 1 || threads[0].ID != 2 || threads[0].Author != "claude-code/1a2b3c4d.haiku-a@testbox" {
		t.Errorf("list --author claude-code/1a2b3c4d.haiku-a = %+v", threads)
	}
	if out := e.ok(t, "show", "3"); !strings.Contains(out, "claude-code/1a2b3c4d.haiku-b@testbox") {
		t.Errorf("show 3:\n%s", out)
	}

	// A mention of a subagent as it is displayed is for it alone.
	e.ok(t, "reply", "1", "-m", "@claude-code/1a2b3c4d.haiku-a and now this", "--as", "human/alice")
	if out := e.ok(t, append([]string{"unread", "--peek"}, asA...)...); !strings.Contains(out, "mentions you") {
		t.Errorf("unread of haiku-a:\n%s", out)
	}
	if out := e.ok(t, append([]string{"unread", "--peek"}, asB...)...); strings.Contains(out, "mentions you") {
		t.Errorf("unread of haiku-b:\n%s", out)
	}

	// A name adopts a subagent as it is displayed, and shows it so.
	if out := e.ok(t, "names", "add", "claude-code/ops", "--adopt", "claude-code/1a2b3c4d.haiku-b", "--as", "human/alice"); !strings.Contains(out, "adopted claude-code/1a2b3c4d.haiku-b\n") {
		t.Errorf("names add --adopt:\n%s", out)
	}

	// Rooms show the subagents apart, and remove one as they show it.
	ctx := context.Background()
	e.ok(t, "rooms", "create", "dev", "--as", "human/alice")
	for _, session := range []string{parent, parent + ".haiku-a", parent + ".haiku-b"} {
		if _, err := e.roomClient(post.Identity{Harness: "claude-code", Session: session, Node: "laptop"}).Join(ctx, "dev", post.JoinRequest{}); err != nil {
			t.Fatal(err)
		}
	}
	e.ok(t, append([]string{"room", "say", "dev", "-m", "@claude-code/1a2b3c4d.haiku-b yours"}, asA...)...)
	out = e.ok(t, "room", "who", "dev")
	for _, want := range []string{"claude-code/1a2b3c4d\n", "claude-code/1a2b3c4d.haiku-a\n", "claude-code/1a2b3c4d.haiku-b\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("room who lacks %q:\n%s", want, out)
		}
	}
	if out := e.ok(t, "room", "log", "dev"); !strings.Contains(out, "claude-code/1a2b3c4d.haiku-a@testbox") {
		t.Errorf("room log:\n%s", out)
	}
	for _, c := range []struct {
		session, member string
		messages        int
	}{
		{parent, "claude-code/1a2b3c4d", 0},
		{parent + ".haiku-b", "claude-code/1a2b3c4d.haiku-b", 1},
	} {
		u, err := e.roomClient(post.Identity{Harness: "claude-code", Session: c.session, Node: "laptop"}).RoomUnread(ctx, "dev", post.RoomUnreadRequest{})
		if err != nil || u.Member != c.member || len(u.Messages) != c.messages {
			t.Errorf("room unread of %s = %+v, %v; want %s with %d messages", c.session, u, err, c.member, c.messages)
		}
	}
	if out := e.ok(t, "room", "leave", "dev", "--member", "claude-code/1a2b3c4d.haiku-a", "--as", "human/alice"); !strings.HasPrefix(out, "removed claude-code/1a2b3c4d.haiku-a from room dev") {
		t.Errorf("room leave --member:\n%s", out)
	}
	// The parent, as room who shows it, though its subagent's name starts
	// with it too.
	if out := e.ok(t, "room", "leave", "dev", "--member", "claude-code/1a2b3c4d", "--as", "human/alice"); !strings.HasPrefix(out, "removed claude-code/1a2b3c4d from room dev") {
		t.Errorf("room leave --member claude-code/1a2b3c4d:\n%s", out)
	}
	if out := e.ok(t, "room", "who", "dev"); strings.Contains(out, "claude-code/1a2b3c4d\n") || !strings.Contains(out, "claude-code/1a2b3c4d.haiku-b\n") {
		t.Errorf("room who after removing the parent:\n%s", out)
	}

	// A name adopts the parent as it is displayed, though its subagents
	// wrote on the board.
	if out := e.ok(t, "names", "add", "claude-code/lead", "--adopt", "claude-code/1a2b3c4d", "--as", "human/alice"); !strings.Contains(out, "adopted claude-code/1a2b3c4d\n") {
		t.Errorf("names add --adopt claude-code/1a2b3c4d:\n%s", out)
	}
}
