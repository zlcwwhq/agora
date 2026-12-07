package server

import (
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

var (
	coordinator = post.Identity{Harness: "claude-code", Session: "1a2b3c4d-0000-4000-8000-000000000009", Node: "laptop"}
	haikuA      = post.Identity{Harness: "claude-code", Session: coordinator.Session + ".haiku-a", Node: "laptop"}
	haikuB      = post.Identity{Harness: "claude-code", Session: coordinator.Session + ".haiku-b", Node: "laptop"}
)

func TestSubagentsOnPages(t *testing.T) {
	s := serve(t, post.Identity{})
	plan := s.thread(coordinator, "Plan", "@claude-code/1a2b3c4d.haiku-a take part A")
	s.reply(haikuA, plan, "part A done")
	s.thread(haikuB, "Part B", "done")

	sess := func(short string) string {
		return `<span class="who"><b>claude-code</b><span class="sess">/` + short + `<span class="node">@laptop</span></span></span>`
	}
	expect(t, s.get("/b/b/t/1"), 200, sess("1a2b3c4d"), sess("1a2b3c4d.haiku-a"),
		`href="/b/b/?author=claude-code/1a2b3c4d.haiku-a"`)
	expect(t, s.get("/b/b/"), 200, sess("1a2b3c4d"), sess("1a2b3c4d.haiku-b"))
	// The mention's link, and the author as pages show it, list its threads.
	r := s.get("/b/b/?author=claude-code/1a2b3c4d.haiku-b")
	expect(t, r, 200, "Part B", "by claude-code/1a2b3c4d.haiku-b")
	lacks(t, r, `href="/b/b/t/1"`)

	// A room's page shows its members and messages apart.
	s = serveRooms(t, alice, 0)
	s.room("dev", "Development")
	s.join(coordinator, "")
	s.join(haikuA, "")
	s.join(haikuB, "")
	s.say(haikuA, "", "", "part A done")
	expect(t, scriptless(s.get("/r/dev")), 200, sess("1a2b3c4d.haiku-a"),
		`<span class="name">claude-code<span class="sub">/1a2b3c4d</span></span>`,
		`<span class="name">claude-code<span class="sub">/1a2b3c4d.haiku-a</span></span>`,
		`<span class="name">claude-code<span class="sub">/1a2b3c4d.haiku-b</span></span>`)
}
