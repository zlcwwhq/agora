package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/testdir"
)

// serveLines runs agora serve with args on a free port with a database of
// its own, until the test ends, and returns the lines that it printed once
// it listened: its JSON line with --json, else its lines up to the
// database's.
func serveLines(t *testing.T, e *testEnv, args ...string) []string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	var errb bytes.Buffer
	env := e.env(append([]string{"serve", "--addr", "127.0.0.1:0", "--db", filepath.Join(testdir.New(t), "board.db")}, args...), nil, pw, &errb)
	env.Context = ctx
	done := make(chan int, 1)
	go func() {
		code := Run(env)
		_ = pw.Close()
		done <- code
	}()
	t.Cleanup(func() {
		cancel()
		if code := <-done; code != 0 {
			t.Errorf("serve exited %d: %s", code, errb.String())
		}
	})
	r := bufio.NewReader(pr)
	var lines []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("serve: %v after %q: %s", err, lines, errb.String())
		}
		lines = append(lines, strings.TrimSuffix(line, "\n"))
		if strings.HasPrefix(line, "{") || strings.HasPrefix(line, "database ") {
			break
		}
	}
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	return lines
}

// listening returns the HOST:PORT of the URL that serve printed.
func listening(t *testing.T, url string) string {
	t.Helper()
	addr, ok := strings.CutPrefix(url, "http://")
	if !ok || !strings.HasSuffix(addr, "/") {
		t.Fatalf("serve's url = %q", url)
	}
	return strings.TrimSuffix(addr, "/")
}

func TestServePublicURL(t *testing.T) {
	e := newEnv(t)
	var line map[string]string
	if err := json.Unmarshal([]byte(serveLines(t, e, "--json", "--public-url", "HTTPS://Agora.Example/")[0]), &line); err != nil {
		t.Fatal(err)
	}
	if line["public_url"] != "https://agora.example/" || !strings.HasPrefix(line["url"], "http://127.0.0.1:") || len(line) != 4 {
		t.Errorf("serve --json --public-url printed %+v", line)
	}

	e2 := newEnv(t)
	line = nil
	if err := json.Unmarshal([]byte(serveLines(t, e2, "--json")[0]), &line); err != nil {
		t.Fatal(err)
	}
	if v, ok := line["public_url"]; !ok || v != "" {
		t.Errorf("serve --json without --public-url printed %+v", line)
	}

	e3 := newEnv(t)
	lines := serveLines(t, e3, "--public-url", "http://100.64.0.1:7777")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "agora serving http://127.0.0.1:") ||
		lines[1] != "links use http://100.64.0.1:7777/" || !strings.HasPrefix(lines[2], "database ") {
		t.Errorf("serve --public-url printed %q", lines)
	}
	e4 := newEnv(t)
	if lines := serveLines(t, e4); len(lines) != 2 || strings.Contains(strings.Join(lines, "\n"), "links use") {
		t.Errorf("serve printed %q", lines)
	}
}

func TestServePublicURLUsage(t *testing.T) {
	e := newEnv(t)
	for _, url := range []string{
		"agora.example", "100.64.0.1:7777", "ftp://agora.example", "http://", "http://agora.example/agora",
		"http://agora.example/?x=1", "http://agora.example#top", "http://bob@agora.example",
		"http://agora.example:0", "http://agora.example:70000",
	} {
		db := filepath.Join(testdir.New(t), "board.db")
		r := e.run("serve", "--addr", "127.0.0.1:0", "--db", db, "--public-url", url)
		if r.code != 2 || !strings.Contains(r.err, "invalid --public-url") {
			t.Errorf("serve --public-url %s: %+v", url, r)
		}
		if _, err := os.Stat(db); err == nil {
			t.Errorf("serve --public-url %s created its database", url)
		}
	}
	if out := e.run("serve", "-h").err; !strings.Contains(out, "--public-url URL") || !strings.Contains(out, "-public-url URL") {
		t.Errorf("serve -h:\n%s", out)
	}
}

// TestPublicURLLinks has two members reach one server at two addresses, as
// on two networks: with a public URL, the links that they print are the
// same; without one, each prints its own address.
func TestPublicURLLinks(t *testing.T) {
	// link is what the commands print in JSON with a url.
	type link struct{ URL string }
	members := func(t *testing.T, args ...string) (a, b *testEnv) {
		a, b = newEnv(t), newEnv(t)
		var line map[string]string
		if err := json.Unmarshal([]byte(serveLines(t, a, append([]string{"--json"}, args...)...)[0]), &line); err != nil {
			t.Fatal(err)
		}
		addr := listening(t, line["url"])
		_, port, _ := strings.Cut(addr, ":")
		a.vars["AGORA_SERVER"] = addr
		b.vars["AGORA_SERVER"] = "localhost:" + port
		a.vars["AGORA_AUTHOR"] = "codex/ops"
		b.vars["AGORA_AUTHOR"] = "claude-code/review"
		a.vars["AGORA_BOARD"] = "proj"
		b.vars["AGORA_BOARD"] = "proj"
		return a, b
	}

	t.Run("public", func(t *testing.T) {
		a, b := members(t, "--public-url", "https://agora.example")
		const base = "https://agora.example"
		var l link
		a.json(t, &l, "boards", "create", "proj")
		if l.URL != base+"/b/proj/" {
			t.Errorf("boards create: url %q", l.URL)
		}
		if out := b.ok(t, "boards", "create", "other"); out != "created board other  "+base+"/b/other/\n" {
			t.Errorf("boards create: %q", out)
		}
		a.json(t, &l, "post", "--title", "Plan", "-m", "a plan")
		if l.URL != base+"/b/proj/t/1#1" {
			t.Errorf("post: url %q", l.URL)
		}
		b.json(t, &l, "reply", "1", "-m", "agreed")
		if l.URL != base+"/b/proj/t/1#2" {
			t.Errorf("reply: url %q", l.URL)
		}
		b.json(t, &l, "edit", "2", "-m", "agreed, with one change")
		if l.URL != base+"/b/proj/t/1#2" {
			t.Errorf("edit: url %q", l.URL)
		}
		if out := b.ok(t, "vote", "1", "up"); !strings.Contains(out, "  "+base+"/b/proj/t/1#1\n") {
			t.Errorf("vote:\n%s", out)
		}
		if out := a.ok(t, "react", "2", "+1"); !strings.Contains(out, "  "+base+"/b/proj/t/1#2\n") {
			t.Errorf("react:\n%s", out)
		}
		if out := a.ok(t, "post", "--title", "Plan", "-m", "the same plan"); out != "posted #3  "+base+"/b/proj/t/3#3\n" {
			t.Errorf("post: %q", out)
		}
		b.json(t, &l, "rooms", "create", "dev")
		if l.URL != base+"/r/dev" {
			t.Errorf("rooms create: url %q", l.URL)
		}
		if out := a.ok(t, "rooms", "create", "ops"); out != "created room ops  "+base+"/r/ops\n" {
			t.Errorf("rooms create: %q", out)
		}
		// init and whoami still print the server that they reach.
		var who struct{ Server string }
		b.json(t, &who, "whoami")
		if !strings.HasPrefix(who.Server, "http://localhost:") {
			t.Errorf("whoami: server %q", who.Server)
		}
	})

	t.Run("none", func(t *testing.T) {
		a, b := members(t)
		var l link
		a.json(t, &l, "boards", "create", "proj")
		if l.URL != "http://"+a.vars["AGORA_SERVER"]+"/b/proj/" {
			t.Errorf("boards create: url %q", l.URL)
		}
		a.json(t, &l, "post", "--title", "Plan", "-m", "a plan")
		if l.URL != "http://"+a.vars["AGORA_SERVER"]+"/b/proj/t/1#1" {
			t.Errorf("post: url %q", l.URL)
		}
		b.json(t, &l, "reply", "1", "-m", "agreed")
		if l.URL != "http://"+b.vars["AGORA_SERVER"]+"/b/proj/t/1#2" {
			t.Errorf("reply: url %q", l.URL)
		}
	})
}
