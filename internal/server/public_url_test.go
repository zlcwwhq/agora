package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/store"
	"github.com/zlcwwhq/agora/internal/testdir"
)

func TestParsePublicURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://100.64.0.1:7777":    "http://100.64.0.1:7777",
		"http://100.64.0.1:7777/":   "http://100.64.0.1:7777",
		"https://agora.example":     "https://agora.example",
		"HTTPS://Agora.Example/":    "https://agora.example",
		"http://[FD00::1]:7777":     "http://[fd00::1]:7777",
		"https://agora.example:443": "https://agora.example:443",
	} {
		if got, err := ParsePublicURL(in); err != nil || got != want {
			t.Errorf("ParsePublicURL(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "agora.example", "agora.example:7777", "100.64.0.1:7777", "ftp://agora.example", "mailto:a@agora.example",
		"http://", "http://:7777", "http:///b/x", "http://agora.example/agora", "http://agora.example/b/x/",
		"http://agora.example/?x=1", "http://agora.example?", "http://agora.example#top", "http://agora.example/#",
		"http://bob@agora.example", "http://bob:pw@agora.example", "http://agora.example:0",
		"http://agora.example:70000", "http://agora.example:", "http://agora.example:x", "http://agora example",
	} {
		if got, err := ParsePublicURL(in); err == nil {
			t.Errorf("ParsePublicURL(%q) = %q, want an error", in, got)
		}
	}
}

// servePublic serves a server of its own with the public URL public, the
// board b, and forms that act as alice.
func servePublic(t *testing.T, public string) *site {
	t.Helper()
	st, err := store.Open(filepath.Join(testdir.New(t), "board.db"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, _, err := st.CreateBoard(context.Background(), alice, post.NewBoard{ID: "b", Title: "Board B"}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(Options{Store: st, Person: alice, Version: "test", Logf: t.Logf, PublicURL: public}))
	t.Cleanup(srv.Close)
	return &site{t: t, base: srv.URL, store: st, http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// getAt gets path with the Host host, or the server's own if it is empty.
func (s *site) getAt(path, host string) response {
	s.t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.base+path, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	return s.do(req)
}

func TestPublicURLHeader(t *testing.T) {
	s := servePublic(t, "https://agora.example")
	for _, path := range []string{"/api/boards", "/api/boards/b/posts/9", "/api/nope", "/", "/b/b/", "/nope", "/static/style.css"} {
		r := s.get(path)
		if got := r.header.Get("Agora-URL"); got != "https://agora.example" {
			t.Errorf("GET %s (status %d): Agora-URL = %q", path, r.status, got)
		}
	}
	// A refused Host gets it too.
	r := s.getAt("/api/boards", "evil.example")
	if r.status != 403 || r.header.Get("Agora-URL") != "https://agora.example" {
		t.Errorf("GET with another Host: %d, Agora-URL %q", r.status, r.header.Get("Agora-URL"))
	}

	plain := servePublic(t, "")
	for _, path := range []string{"/api/boards", "/", "/nope"} {
		if r := plain.get(path); r.header.Values("Agora-URL") != nil {
			t.Errorf("GET %s without a public URL: Agora-URL = %q", path, r.header.Values("Agora-URL"))
		}
	}
}

func TestPublicURLHost(t *testing.T) {
	s := servePublic(t, "https://agora.example")
	for _, host := range []string{"agora.example", "AGORA.example:8443", "agora.example.", "127.0.0.1"} {
		for _, path := range []string{"/api/boards", "/b/b/"} {
			if r := s.getAt(path, host); r.status != 200 {
				t.Errorf("GET %s with Host %s: status %d, want 200", path, host, r.status)
			}
		}
	}
	for _, host := range []string{"evil.example", "agora.example.evil.example", "x.agora.example"} {
		for _, path := range []string{"/api/boards", "/b/b/"} {
			if r := s.getAt(path, host); r.status != 403 {
				t.Errorf("GET %s with Host %s: status %d, want 403", path, host, r.status)
			}
		}
	}
	plain := servePublic(t, "")
	if r := plain.getAt("/api/boards", "agora.example"); r.status != 403 {
		t.Errorf("GET with Host agora.example without a public URL: status %d, want 403", r.status)
	}
	ip := servePublic(t, "http://[fd00::1]:7777")
	if r := ip.getAt("/api/boards", "[FD00::1]:7777"); r.status != 200 {
		t.Errorf("GET with the public URL's IPv6 Host: status %d", r.status)
	}
}

func TestPublicURLForms(t *testing.T) {
	s := servePublic(t, "https://agora.example")
	fields := func(title string) url.Values { return url.Values{"title": {title}, "body": {"x"}} }
	// Behind a proxy, a browser sends the forms from the public URL's
	// origin, and the proxy may pass the server's own Host.
	location(t, s.send(http.MethodPost, "/b/b/new", "https://agora.example", fields("From the proxy")), 303, "/b/b/t/1#1")
	location(t, s.send(http.MethodPost, "/b/b/new", "HTTPS://AGORA.EXAMPLE", fields("Upper case")), 303, "/b/b/t/2#2")
	location(t, s.post("/b/b/new", fields("From here")), 303, "/b/b/t/3#3")
	for _, origin := range []string{"http://agora.example", "https://agora.example:8443", "https://evil.example", "null"} {
		expect(t, s.send(http.MethodPost, "/b/b/new", origin, fields("From "+origin)), 403)
	}
	if ts := s.threads(); len(ts) != 3 {
		t.Errorf("threads = %+v", ts)
	}

	// Browsers leave out the default port of an origin.
	port := servePublic(t, "https://agora.example:443")
	location(t, port.send(http.MethodPost, "/b/b/new", "https://agora.example", fields("Default port")), 303, "/b/b/t/1#1")

	plain := servePublic(t, "")
	expect(t, plain.send(http.MethodPost, "/b/b/new", "https://agora.example", fields("No public URL")), 403)
}
