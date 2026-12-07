package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/client"
	"github.com/zlcwwhq/agora/internal/config"
	"github.com/zlcwwhq/agora/internal/post"
)

const fixDefault = "run agora in the project's directory, whose .agora names the server, or set AGORA_SERVER=HOST:PORT"

func TestWhoamiServerSource(t *testing.T) {
	e := newEnv(t)
	// A directory without a .agora, as the issue's coordinator ran in. It
	// is in the test's home directory, so that the search stops there.
	tmp := filepath.Join(e.home, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	e.dir = tmp
	noFile := "agora: warning: no .agora was found from " + tmp + " upward, nor " + filepath.Join(e.home, ".agora") +
		", so the server is the default, 127.0.0.1:7777: " + fixDefault + "\n"
	r := e.run("whoami")
	if r.code != 0 || !strings.Contains(r.out, "config   (none") || !strings.Contains(r.out, "server   http://127.0.0.1:7777 (default)\n") || r.err != noFile {
		t.Errorf("whoami without a file: %+v; want the warning %q", r, noFile)
	}
	r = e.run("whoami", "--json")
	var fields map[string]any
	if err := json.Unmarshal([]byte(r.out), &fields); err != nil || r.code != 0 || r.err != "" {
		t.Fatalf("whoami --json without a file: %+v, %v", r, err)
	}
	if fields["config"] != "" || fields["server"] != "http://127.0.0.1:7777" || fields["server_source"] != "default" {
		t.Errorf("whoami --json without a file = %s", r.out)
	}

	cfg := filepath.Join(tmp, ".agora")
	if err := os.WriteFile(cfg, []byte("[board]\nid = \"proj\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	named := "agora: warning: " + cfg + " names no server, so the server is the default, 127.0.0.1:7777: set [server] in it, or set AGORA_SERVER=HOST:PORT\n"
	if r := e.run("whoami"); r.code != 0 || !strings.Contains(r.out, "server   http://127.0.0.1:7777 (default)\n") || r.err != named {
		t.Errorf("whoami with a file without [server]: %+v; want the warning %q", r, named)
	}
	if r := e.run("whoami", "--json"); !strings.Contains(r.out, `"server_source": "default"`) || r.err != "" {
		t.Errorf("whoami --json with a file without [server]: %+v", r)
	}

	e.ok(t, "init", "--force", "--server", "127.0.0.1:9", "--board", "proj")
	e.vars["AGORA_SERVER"] = "127.0.0.1:11"
	for _, c := range []struct {
		name, server, source string
		args                 []string
	}{
		{"AGORA_SERVER", "http://127.0.0.1:11", "env", nil},
		{"--server", "http://127.0.0.1:10", "flag", []string{"--server", "127.0.0.1:10"}},
	} {
		r := e.run(append([]string{"whoami"}, c.args...)...)
		if r.code != 0 || !strings.Contains(r.out, "server   "+c.server+" ("+c.source+")\n") || r.err != "" {
			t.Errorf("whoami with %s: %+v", c.name, r)
		}
		r = e.run(append([]string{"whoami", "--json"}, c.args...)...)
		var fields map[string]any
		if err := json.Unmarshal([]byte(r.out), &fields); err != nil || fields["server"] != c.server || fields["server_source"] != c.source || fields["config"] != cfg || r.err != "" {
			t.Errorf("whoami --json with %s: %+v, %v", c.name, r, err)
		}
	}
	delete(e.vars, "AGORA_SERVER")
	if r := e.run("whoami"); r.code != 0 || !strings.Contains(r.out, "server   http://127.0.0.1:9 (config)\n") || r.err != "" {
		t.Errorf("whoami with [server]: %+v", r)
	}
	if r := e.run("whoami", "--json"); !strings.Contains(r.out, `"server_source": "config"`) || r.err != "" {
		t.Errorf("whoami --json with [server]: %+v", r)
	}
}

// TestUnreachableDefaultServer checks what a command says when it can't
// reach the default server. A test never uses 127.0.0.1:7777, so the error
// is from a closed port, and explainDefault, through which every command's
// failure goes, is called directly.
func TestUnreachableDefaultServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	_, unreachable := client.New("http://"+addr, "b", post.Identity{}).Boards(context.Background())
	var u *client.UnreachableError
	if !errors.As(unreachable, &u) {
		t.Fatalf("Boards at a closed port: %v", unreachable)
	}

	e := newEnv(t)
	tmp := filepath.Join(e.home, "tmp")
	noEnv := func(string) string { return "" }
	cfg, err := config.Load("", "", "", config.Env{Dir: tmp, Home: e.home, Getenv: noEnv})
	if err != nil {
		t.Fatal(err)
	}
	got := explainDefault(unreachable, &cfg)
	want := unreachable.Error() + "\nNo .agora was found from " + tmp + " upward, nor " + filepath.Join(e.home, ".agora") +
		", so agora used the default server, 127.0.0.1:7777: " + fixDefault
	if got.Error() != want {
		t.Errorf("unreachable without a file:\n%s\nwant\n%s", got, want)
	}
	if !errors.As(got, &u) {
		t.Error("the explained error isn't an UnreachableError")
	}

	if err := os.WriteFile(filepath.Join(e.dir, ".agora"), []byte("[board]\nid = \"proj\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, env := range map[string]config.Env{
		"with a file without [server]": {Dir: e.dir, Home: e.home, Getenv: noEnv},
		"with AGORA_SERVER":            {Dir: tmp, Home: e.home, Getenv: func(k string) string { return map[string]string{"AGORA_SERVER": addr}[k] }},
	} {
		other, err := config.Load("", "", "", env)
		if err != nil {
			t.Fatal(err)
		}
		if got := explainDefault(unreachable, &other); got.Error() != unreachable.Error() {
			t.Errorf("unreachable %s: %v", name, got)
		}
	}
	if got := explainDefault(errors.New("other"), &cfg); got.Error() != "other" {
		t.Errorf("another failure: %v", got)
	}
	if got := explainDefault(unreachable, nil); got.Error() != unreachable.Error() {
		t.Errorf("without a configuration: %v", got)
	}

	// A command's failure goes through explainDefault, which adds nothing
	// when the server is named.
	e.dir = tmp
	e.vars["AGORA_SERVER"] = addr
	e.vars["AGORA_AUTHOR"] = "human/alice"
	r := e.run("room", "say", "r", "-m", "hi")
	if r.code != 1 || !strings.Contains(r.err, "can't reach the agora server at http://"+addr) || strings.Contains(r.err, "No .agora") {
		t.Errorf("room say at a named server that can't be reached: %+v", r)
	}
}
