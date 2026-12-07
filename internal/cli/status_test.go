package cli

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

func TestStatusCommand(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	e.vars["AGORA_AUTHOR"] = "human/alice"
	e.ok(t, "boards", "create", "research")
	e.vars["AGORA_BOARD"] = "research"
	e.ok(t, "rooms", "create", "dev", "--board", "research")
	ops := e.roomClient(post.Identity{Harness: "codex", Session: "019a2b3c-0000", Node: "gpu"})
	if _, err := ops.Join(context.Background(), "dev", post.JoinRequest{Name: "ops"}); err != nil {
		t.Fatal(err)
	}
	alice := e.roomClient(post.Identity{Harness: "human", Session: "alice", Node: "testbox"})
	if _, err := alice.Join(context.Background(), "dev", post.JoinRequest{}); err != nil {
		t.Fatal(err)
	}
	e.ok(t, "post", "--title", "Audit the citations of section 3", "-m", "the work")
	if out := e.ok(t, "status"); out != "no work\n" {
		t.Errorf("status without work = %q", out)
	}
	// The assignment says an event to the assignee, and the due, once its
	// time comes, overdue work, to it and to whoever set the due, which the
	// server says by itself.
	if out := e.ok(t, "mark", "1", "assignee:@codex/019a", "due:+1s"); !strings.Contains(out, "mark: assignee:codex/019a\nmark: due:") {
		t.Errorf("mark = %q", out)
	}
	eventually(t, "said the overdue work", func() bool { return strings.Contains(e.ok(t, "room", "log", "dev"), "overdue since") })
	log := e.ok(t, "room", "log", "dev")
	for _, want := range []string{
		"@codex/ops board research: #1 by human/alice, assigned to codex/019a by human/alice · “Audit the citations of section 3”",
		"@codex/ops @human/alice board research: #1 by human/alice, overdue since ",
		"assignees: codex/019a no reply, inactive",
		"agora status 1 --board research · if it needs an answer: agora reply 1 --board research",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("room log lacks %q:\n%s", want, log)
		}
	}

	e.ok(t, "reply", "1", "-m", "half done", "--as", "codex/019a2b3c-0000")
	e.ok(t, "reply", "1", "-m", "a review", "--as", "claude-code/95d3e5c1-1111")
	e.ok(t, "mark", "3", "reviews:#1")
	e.ok(t, "vote", "1", "up", "--as", "claude-code/95d3e5c1-1111")
	// The edit comes a second after the review, which the times tell apart.
	time.Sleep(1100 * time.Millisecond)
	e.ok(t, "edit", "1", "-m", "the work, better said")
	out := e.ok(t, "status")
	want := regexp.MustCompile(`^#1      Audit the citations of section 3 · overdue · due \d\d:\d\d
        codex/019a replied #2 at \d\d:\d\d, active \d\d:\d\d
        reviews: #3 by claude-code/95d3e5c1 on v1, now v2
        votes: 1 on an earlier version
        http://[^ ]+/b/research/t/1#1
$`)
	if !want.MatchString(out) {
		t.Errorf("status = %q", out)
	}
	var sts []post.Status
	e.json(t, &sts, "status", "1")
	if len(sts) != 1 || sts[0].State != post.WorkOverdue || sts[0].Version != 2 || len(sts[0].Assignees) != 1 || sts[0].Votes.Earlier != 1 {
		t.Errorf("status --json = %+v", sts)
	}
	if out := e.ok(t, "status", "--mine", "--as", "codex/019a2b3c-0000"); !strings.HasPrefix(out, "#1 ") {
		t.Errorf("status --mine = %q", out)
	}
	if out := e.ok(t, "status", "--mine"); out != "no work\n" {
		t.Errorf("alice's status --mine = %q", out)
	}
	if out := e.ok(t, "status", "--assignee", "@codex/019a"); !strings.HasPrefix(out, "#1 ") {
		t.Errorf("status --assignee = %q", out)
	}
	if out := e.ok(t, "status", "2"); !strings.HasPrefix(out, "#2      “half done” · open\n") {
		t.Errorf("status of a reply = %q", out)
	}
	// Finished work is left out, but for --all.
	e.ok(t, "mark", "1", "status:done")
	if out := e.ok(t, "status"); out != "no work\n" {
		t.Errorf("status of finished work = %q", out)
	}
	if out := e.ok(t, "status", "--all"); !strings.HasPrefix(out, "#1      Audit the citations of section 3 · finished · due ") {
		t.Errorf("status --all = %q", out)
	}

	e.mustFail(t, 2, "never a harness alone", "status", "--assignee", "codex")
	e.mustFail(t, 2, "--assignee needs an identity", "status", "--assignee", "")
	e.mustFail(t, 2, "--mine and --assignee exclude each other", "status", "--mine", "--assignee", "codex/x")
	e.mustFail(t, 2, "usage: agora status", "status", "1", "2")
	e.mustFail(t, 1, "no post #9", "status", "9")
	e.mustFail(t, 2, "invalid mark", "mark", "1", "due:tomorrow")
}
