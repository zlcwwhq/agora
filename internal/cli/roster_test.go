package cli

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

// agora rooms create --roster and agora rooms set give a room its roster,
// which agora room check checks.
func TestRoomsRoster(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.serve(t)
	e.vars["AGORA_AUTHOR"] = "codex/019a2b3c-0000"
	e.ok(t, "rooms", "create", "dev", "--roster", "codex/ops", "--roster", "claude-code/rev")
	var rs []post.Room
	e.json(t, &rs, "rooms")
	if len(rs) != 1 || strings.Join(rs[0].Roster, " ") != "codex/ops claude-code/rev" {
		t.Errorf("rooms after create --roster = %+v", rs)
	}
	if out := e.ok(t, "rooms"); !strings.Contains(out, " · roster codex/ops, claude-code/rev") {
		t.Errorf("rooms = %q", out)
	}
	e.mustFail(t, 2, "invalid roster member", "rooms", "create", "x", "--roster", "codex")
	e.mustFail(t, 2, "the roster has codex/a twice", "rooms", "create", "x", "--roster", "codex/a", "--roster", "codex/a")
	e.mustFail(t, 2, "--roster is for agora rooms create and agora rooms set", "rooms", "--roster", "codex/a")
	e.mustFail(t, 2, "--no-roster is for agora rooms set", "rooms", "create", "x", "--no-roster")
	e.mustFail(t, 2, "one of --roster and --no-roster at most", "rooms", "set", "dev", "--roster", "codex/a", "--no-roster")
	e.mustFail(t, 2, "usage: agora rooms", "rooms", "check", "dev")
	e.mustFail(t, 1, "only room dev's creator", "rooms", "set", "dev", "--no-roster", "--as", "claude-code/95d3e5c1-1111")

	// Nobody joined: not ready, exit 4.
	r4 := e.run("room", "check", "dev")
	if r4.code != 4 || !regexp.MustCompile(`(?m)^codex/ops +not ready: not joined\nclaude-code/rev +not ready: not joined\n$`).MatchString(r4.out) ||
		!strings.Contains(r4.err, "not ready in room dev: codex/ops, claude-code/rev") {
		t.Errorf("room check = %d %q %q", r4.code, r4.out, r4.err)
	}
	if out := e.ok(t, "rooms", "set", "dev", "--roster", "codex/ops"); out != "room dev's roster: codex/ops; agora room check dev checks it\n" {
		t.Errorf("rooms set --roster = %q", out)
	}
	e.vars["CODEX_THREAD_ID"] = "019a2b3c-0000"
	j := e.join(t, "", false, "dev", "--name", "ops", "--deliver", "print", "--no-probe")
	eventually(t, "joined", func() bool { return strings.Contains(j.err.String(), "joined room dev") })
	if _, err := e.roomClient(post.Identity{Harness: "claude-code", Session: "95d3e5c1-1111.haiku-a", Node: "laptop"}).Join(t.Context(), "dev", post.JoinRequest{}); err != nil {
		t.Fatal(err)
	}
	// The roster's member is ready; the other isn't, but needn't be.
	out := e.ok(t, "room", "check", "dev")
	if !regexp.MustCompile(`(?m)^codex/ops +ready · untested: nothing was delivered to it yet\nclaude-code/95d3e5c1-1111\.haiku-a +not ready: a Claude Code subagent, which room messages can't wake · not on the roster\n$`).MatchString(out) {
		t.Errorf("room check = %q", out)
	}
	var cs []post.Check
	e.json(t, &cs, "room", "check", "dev")
	if len(cs) != 2 || !cs[0].Ready || !cs[0].Rostered || cs[1].Rostered || cs[1].TopLevel {
		t.Errorf("room check --json = %+v", cs)
	}
	if out := e.ok(t, "rooms", "set", "dev", "--no-roster"); out != "room dev has no roster\n" {
		t.Errorf("rooms set --no-roster = %q", out)
	}
	// Without a roster it checks the members.
	if r := e.run("room", "check", "dev"); r.code != 4 || !strings.Contains(r.err, "not ready in room dev: claude-code/95d3e5c1-1111.haiku-a") {
		t.Errorf("room check without a roster = %d %q %q", r.code, r.out, r.err)
	}
	e.ok(t, "rooms", "create", "empty")
	e.mustFail(t, 4, "room empty has no roster and no members", "room", "check", "empty")
	e.mustFail(t, 1, "agora rooms lists its rooms", "room", "check", "nope")
	e.mustFail(t, 2, "--name isn't for agora room check", "room", "check", "dev", "--name", "x")

	// The creator removes a member.
	if out := e.ok(t, "room", "leave", "dev", "--member", "claude-code/95d3e5c1-1111.haiku-a"); !strings.Contains(out, "removed claude-code/95d3e5c1.haiku-a from room dev") {
		t.Errorf("room leave --member as the creator = %q", out)
	}

	// Closing stops the join, which exits 0; the room takes no messages
	// until it is reopened.
	if out := e.ok(t, "rooms", "close", "dev"); out != "closed room dev, removing 1 member; agora rooms reopen dev opens it again\n" {
		t.Errorf("rooms close = %q", out)
	}
	if code := j.exit(t); code != 0 || !strings.Contains(j.err.String(), "stopped delivering to codex/ops in room dev: the room was closed") {
		t.Errorf("join in the closed room exited %d: %s", code, j.err.String())
	}
	e.mustFail(t, 1, "room dev is closed", "room", "say", "dev", "-m", "x")
	e.mustFail(t, 1, "room dev is closed", "room", "join", "dev", "--name", "ops", "--no-probe", "--deliver", "print")
	var r post.Room
	e.json(t, &r, "rooms", "close", "dev")
	if r.Closed == nil || r.Members != 0 {
		t.Errorf("rooms close again = %+v", r)
	}
	if out := e.ok(t, "rooms"); !strings.Contains(out, " · closed 20") {
		t.Errorf("rooms = %q", out)
	}
	e.mustFail(t, 1, "only room dev's creator", "rooms", "reopen", "dev", "--as", "claude-code/95d3e5c1-1111")
	if out := e.ok(t, "rooms", "reopen", "dev"); out != "reopened room dev: members may join and say again\n" {
		t.Errorf("rooms reopen = %q", out)
	}
	e.ok(t, "room", "say", "dev", "-m", "again")
	e.mustFail(t, 2, "usage: agora rooms", "rooms", "close")
}

// Closing the room stops the daemon's join for good.
func TestDetachClosed(t *testing.T) {
	poisonProcessEnv(t)
	e := newEnv(t)
	e.room(t)
	file := filepath.Join(e.daemonDir(t), "daemon.json")
	program, _ := fake(t, 0)
	d := e.startDaemon(t, withPrograms(program))
	e.vars["CODEX_THREAD_ID"] = thread

	e.ok(t, "room", "join", "dev", "--name", "ops", "--detach")
	e.waiting(t)
	e.ok(t, "rooms", "close", "dev", "--as", "human/alice")
	eventually(t, "stopped the join", func() bool { return len(e.daemonJoins(t)) == 0 })
	if kept := keptJoins(t, file); len(kept) != 0 {
		t.Errorf("the file: %+v", kept)
	}
	if !strings.Contains(d.err.String(), "for good, and removed it from "+file+": stopped delivering to codex/ops in room dev: the room was closed") {
		t.Errorf("the daemon said %q", d.err.String())
	}
	e.mustFail(t, 1, "room dev is closed", "room", "join", "dev", "--name", "ops", "--detach")
}
