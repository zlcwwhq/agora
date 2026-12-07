package cli

import (
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

func TestRoomsBoard(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	e.vars["AGORA_AUTHOR"] = "codex/019a2b3c-0000"
	e.ok(t, "boards", "create", "research")
	// The configured board doesn't bind a room; --board does.
	e.vars["AGORA_BOARD"] = "research"
	var created map[string]string
	e.json(t, &created, "rooms", "create", "plain")
	if created["board"] != "" {
		t.Errorf("rooms create = %v", created)
	}
	if out := e.ok(t, "rooms", "create", "dev", "--board", "research"); !strings.Contains(out, "created room dev, bound to board research") {
		t.Errorf("rooms create --board = %q", out)
	}
	e.mustFail(t, 1, `no board "nope"`, "rooms", "create", "other", "--board", "nope")
	if out := e.ok(t, "rooms"); !strings.Contains(out, "board research") {
		t.Errorf("rooms = %q", out)
	}

	var r post.Room
	e.json(t, &r, "rooms", "set", "plain", "--board", "research")
	if r.ID != "plain" || r.Board != "research" {
		t.Errorf("rooms set = %+v", r)
	}
	if out := e.ok(t, "rooms", "set", "dev", "--no-board"); !strings.Contains(out, "room dev is bound to no board") {
		t.Errorf("rooms set --no-board = %q", out)
	}
	if out := e.ok(t, "rooms", "set", "dev", "--board", "research"); !strings.Contains(out, "room dev is bound to board research") {
		t.Errorf("rooms set --board = %q", out)
	}
	e.mustFail(t, 2, "takes one of --board BOARD and --no-board", "rooms", "set", "dev")
	e.mustFail(t, 2, "takes one of --board BOARD and --no-board", "rooms", "set", "dev", "--board", "research", "--no-board")
	e.mustFail(t, 2, "--no-board is for agora rooms set", "rooms", "create", "x", "--no-board")
	e.mustFail(t, 2, "--title is for agora rooms create", "rooms", "set", "dev", "--no-board", "--title", "x")
	e.mustFail(t, 2, "invalid room", "rooms", "set", "Dev", "--no-board")
	e.mustFail(t, 2, "usage: agora rooms", "rooms", "set")
	e.mustFail(t, 1, "only room dev's creator", "rooms", "set", "dev", "--no-board", "--as", "claude-code/95d3e5c1-1111")
	e.mustFail(t, 1, `no board "nope"`, "rooms", "set", "dev", "--board", "nope")
	e.mustFail(t, 1, "agora rooms lists its rooms", "rooms", "set", "nope", "--no-board")
	// People may.
	if out := e.ok(t, "rooms", "set", "dev", "--no-board", "--as", "human/alice"); !strings.Contains(out, "bound to no board") {
		t.Errorf("rooms set as a person = %q", out)
	}
}
