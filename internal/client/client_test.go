package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

func TestPublicURL(t *testing.T) {
	var header atomic.Value
	header.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := header.Load().(string); v != "" {
			w.Header().Set("Agora-URL", v)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	for v, want := range map[string]string{
		"":                           "",
		"https://agora.example":      "https://agora.example",
		"https://agora.example/":     "https://agora.example",
		"http://100.64.0.1:7777":     "http://100.64.0.1:7777",
		"http://[fd00::1]:7777":      "http://[fd00::1]:7777",
		"javascript:alert(1)":        "",
		"ftp://agora.example":        "",
		"agora.example":              "",
		"http://":                    "",
		"http://agora.example/x":     "",
		"http://agora.example?x":     "",
		"http://agora.example#x":     "",
		"http://a@agora.example":     "",
		"http://agora .example":      "",
		"http://agora.example:0":     "",
		"http://agora.example:99999": "",
		"http://agora.example:":      "",
	} {
		header.Store(v)
		c := New(srv.URL, "b", post.Identity{})
		if _, err := c.Boards(ctx); err != nil {
			t.Fatal(err)
		}
		if c.Public != want {
			t.Errorf("Agora-URL %q: Public = %q, want %q", v, c.Public, want)
		}
	}

	// An answer without the header keeps what an earlier one said.
	c := New(srv.URL, "b", post.Identity{})
	header.Store("https://agora.example")
	if _, err := c.Boards(ctx); err != nil {
		t.Fatal(err)
	}
	header.Store("")
	if _, err := c.Boards(ctx); err != nil {
		t.Fatal(err)
	}
	if c.Public != "https://agora.example" {
		t.Errorf("Public = %q after an answer without Agora-URL", c.Public)
	}
}
