package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/post"
)

func TestAPIStatus(t *testing.T) {
	base, _ := start(t, post.Identity{})
	ctx := context.Background()
	cx, al := client.New(base, "b", codex), client.New(base, "b", alice)
	root, err := al.Post(ctx, post.NewThread{Title: "Audit", Body: "the work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := al.Mark(ctx, root.ID, post.MarkRequest{Marks: []string{"assignee:@codex/019a", "due:+1h"}}); err != nil {
		t.Fatal(err)
	}
	r, err := cx.Reply(ctx, root.ID, post.NewReply{Body: "on it"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := al.Status(ctx, post.StatusRequest{})
	if err != nil || len(st) != 1 || st[0].ID != root.ID || st[0].State != post.WorkOpen || st[0].Due == nil ||
		len(st[0].Assignees) != 1 || st[0].Assignees[0].Assignee != "codex/019a" || len(st[0].Assignees[0].Replies) != 1 || st[0].Assignees[0].Replies[0] != r.ID {
		t.Fatalf("Status = %+v, %v", st, err)
	}
	if st, err := cx.Status(ctx, post.StatusRequest{Mine: true}); err != nil || len(st) != 1 {
		t.Errorf("codex's Status = %+v, %v", st, err)
	}
	if st, err := al.Status(ctx, post.StatusRequest{Mine: true}); err != nil || len(st) != 0 {
		t.Errorf("alice's Status = %+v, %v", st, err)
	}
	if st, err := al.Status(ctx, post.StatusRequest{Post: r.ID, Assignee: "codex/019a"}); err != nil || len(st) != 1 || st[0].ID != r.ID {
		t.Errorf("Status of a post = %+v, %v", st, err)
	}
	raw := func(method, path, author string) (int, http.Header, string) {
		t.Helper()
		req, _ := http.NewRequest(method, base+"/api/boards/b"+path, nil)
		if author != "" {
			req.Header.Set(AuthorHeader, author)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header, string(data)
	}
	if code, _, body := raw("GET", "/status?all=true&assignee=codex/019a", ""); code != 200 || !strings.Contains(body, `"thread_state":"open","version":1,"edited":null,"assignees":[{"assignee":"codex/019a","given":{`) ||
		!strings.Contains(body, `"votes":{"up":0,"down":0,"earlier":0}`) {
		t.Errorf("GET status = %d %s", code, body)
	}
	for path, want := range map[string]int{
		"/status?mine=true":                   400,
		"/status?mine=yes":                    400,
		"/status?all=maybe":                   400,
		"/status?assignee=codex":              400,
		"/status?assignee=":                   400,
		"/status?post=x":                      400,
		"/status?post=99":                     404,
		"/status?mine=true&assignee=codex/ab": 400,
	} {
		author := ""
		if strings.Contains(path, "assignee=codex/ab") {
			author = codex.Header()
		}
		if code, _, body := raw("GET", path, author); code != want {
			t.Errorf("GET %s = %d %s, want %d", path, code, body, want)
		}
	}
	if code, h, _ := raw("POST", "/status", codex.Header()); code != 405 || h.Get("Allow") != "GET, HEAD" {
		t.Errorf("POST status = %d, Allow %q", code, h.Get("Allow"))
	}
	if code, _, _ := raw("GET", "/status", ""); code != 200 {
		t.Errorf("GET status of no work = %d", code)
	}
	if _, err := client.New(base, "nope", alice).Status(ctx, post.StatusRequest{}); post.KindOf(err) != post.NotFound {
		t.Errorf("Status of no board = %v", err)
	}
}

func TestStatusPage(t *testing.T) {
	s := serve(t, post.Identity{})
	ctx := context.Background()
	mark := func(who post.Identity, id int64, marks ...string) {
		t.Helper()
		if _, err := s.store.Mark(ctx, who, "b", id, post.MarkRequest{Marks: marks}); err != nil {
			t.Fatal(err)
		}
	}
	audit := s.thread(alice, "Audit the citations", "the work")
	mark(alice, audit, "assignee:codex/019a", "assignee:claude-code/lead", "due:2020-01-01T10:00:00+01:00")
	r := s.reply(codex, audit, "half done")
	review := s.thread(claude, "Review", "a review of #1")
	mark(claude, review, "reviews:#1")
	body := "the work, better said"
	if _, err := s.store.Edit(ctx, alice, "b", audit, post.Edit{Body: &body}); err != nil {
		t.Fatal(err)
	}
	later := s.thread(alice, "Later", "x")
	mark(alice, later, "assignee:human/bob", "due:+2h")
	done := s.thread(alice, "Done", "x")
	mark(alice, done, "assignee:codex/019a", "status:done")

	page := s.get("/b/b/status")
	expect(t, page, 200, "<h1>Work</h1>", `href="/b/b/status" aria-current="page">Work</a>`,
		`<a href="/b/b/t/1#1">Audit the citations</a>`, `class="w-state overdue">Overdue`, `<span class="w-due">due <time datetime="`,
		`href="/b/b/status?assignee=codex%2F019a"`, `href="/b/b/?author=codex%2F019a"`, `<a href="/b/b/t/1#2">#2</a>`,
		"claude-code/lead</a>", "inactive", "a post", "version 2",
		`review <a href="/b/b/t/3#3">#3</a>`, "by <span class=\"who\"><b>claude-code</b>",
		`<a href="/b/b/t/4#4">Later</a>`, "in 2 hours", `href="/b/b/status?all=1"`)
	lacks(t, page, "<script", `>Done</a>`)
	if strings.Index(page.body, ">Audit the citations<") > strings.Index(page.body, ">Later<") {
		t.Error("the work that is due first isn't first")
	}
	_ = r

	page = s.get("/b/b/status?assignee=codex/019a&all=1")
	expect(t, page, 200, ">Audit the citations<", ">Done<", "Finished", "assigned to codex/019a", `href="/b/b/status?all=1"`, `href="/b/b/status?assignee=codex%2F019a">Unfinished</a>`, `href="/b/b/status?all=1&amp;assignee=codex%2F019a" aria-current="page">All</a>`)
	lacks(t, page, ">Later<")

	// Every page of a board links to it.
	for _, path := range []string{"/b/b/", "/b/b/tags", "/b/b/t/1", "/b/b/explore", "/b/b/icons"} {
		expect(t, s.get(path), 200, `<a href="/b/b/status">Work</a>`)
	}
	for _, path := range []string{"/b/b/status?assignee=codex", "/b/b/status?assignee=", "/b/b/status?all=2", "/b/b/status?all=true"} {
		expect(t, s.get(path), 400)
	}
	expect(t, s.get("/b/nope/status"), 404)
}

func TestUntil(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{
		10 * time.Second: "now", -10 * time.Second: "now", 40 * time.Minute: "in 40 minutes", -time.Minute: "1 minute ago",
		2*time.Hour - 5*time.Second: "in 2 hours", -90 * time.Minute: "2 hours ago", 59*time.Minute + 50*time.Second: "in 1 hour",
		47 * time.Hour: "in 47 hours", 72 * time.Hour: "in 3 days", -24 * 10 * time.Hour: "10 days ago",
	} {
		if got := until(now.Add(d), now); got != want {
			t.Errorf("until(%v) = %q, want %q", d, got, want)
		}
	}
}
