package daemon

import (
	"encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/testdir"
)

// The file keeps the joins in order, with their times, and is written whole,
// readable and writable only by its owner.
func TestFileRoundTrip(t *testing.T) {
	dir := testdir.New(t)
	path := filepath.Join(dir, FileName)
	if joins, err := Load(path); err != nil || len(joins) != 0 {
		t.Fatalf("a missing file: %v, %v", joins, err)
	}
	joins := []Kept{{Since: "2026-12-06T10:00:00+01:00", Join: codexJoin()}, {Since: "2026-12-06T10:05:00Z", Join: claudeJoin()}}
	if err := Save(path, joins); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got) != 2 || got[0] != joins[0] || got[1] != joins[1] {
		t.Fatalf("loaded %+v, %v", got, err)
	}
	var shape struct {
		Daemon int              `json:"daemon"`
		Joins  []map[string]any `json:"joins"`
	}
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &shape); err != nil || shape.Daemon != 1 || len(shape.Joins) != 2 || shape.Joins[0]["since"] != joins[0].Since {
		t.Errorf("the file holds %s", data)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("the file's mode = %v, %v", fi.Mode(), err)
		}
	}

	// Writing it again renames a new file over it, so that one who holds
	// the old file still reads it whole, and leaves no other file behind.
	// Windows doesn't rename over a file that is open.
	if runtime.GOOS != "windows" {
		old, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer old.Close()
		if err := Save(path, joins[1:]); err != nil {
			t.Fatal(err)
		}
		if b, err := io.ReadAll(old); err != nil || string(b) != string(data) {
			t.Errorf("the old file reads %q, %v", b, err)
		}
	}
	if err := Save(path, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || len(got) != 0 {
		t.Errorf("no joins: %+v, %v", got, err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"joins": []`) {
		t.Errorf("no joins: the file holds %s", b)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the directory holds %d files", len(entries))
	}
}

// A file that isn't one that daemon.md describes is refused, naming it,
// and left as it is.
func TestFileRefused(t *testing.T) {
	dir := testdir.New(t)
	path := filepath.Join(dir, FileName)
	valid, err := json.Marshal(file{Daemon: 1, Joins: []Kept{{Since: "2026-12-06T10:00:00+01:00", Join: codexJoin()}}})
	if err != nil {
		t.Fatal(err)
	}
	vs := string(valid)
	for _, c := range []struct{ data, want string }{
		{`not json`, "isn't a JSON object"},
		{`{"daemon": 1, "joins": [`, "isn't JSON"},
		{`{"daemon": 2, "joins": []}`, "version 2"},
		{`{"joins": []}`, `no "daemon"`},
		{`{"daemon": 1, "joins": [], "pid": 1}`, `unknown key "pid"`},
		{strings.Replace(vs, `"since"`, `"by":"me","since"`, 1), `unknown key "by" in /joins/0`},
		{strings.Replace(vs, `"thread"`, `"pid":1,"thread"`, 1), `unknown key "pid" in /joins/0/join/deliver`},
		{strings.Replace(vs, `"codex"`, `"print"`, 1), `no delivery mode "print"`},
		{strings.Replace(vs, `2026-12-06T10:00:00+01:00`, `yesterday`, 1), `since "yesterday" isn't a time`},
		{strings.Replace(vs, `}]}`, `},`+vs[strings.Index(vs, `[`)+1:], 1), "a second join of codex/ops"},
	} {
		if err := os.WriteFile(path, []byte(c.data), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want one naming the file, with %q", c.data, err, c.want)
		}
		if b, _ := os.ReadFile(path); string(b) != c.data {
			t.Errorf("%s: the file was changed to %s", c.data, b)
		}
	}
	if err := os.WriteFile(path, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	if joins, err := Load(path); err != nil || len(joins) != 1 {
		t.Errorf("the valid file: %+v, %v", joins, err)
	}
}

// The file keeps a join that delivers into Antigravity, its token too.
func TestFileAntigravity(t *testing.T) {
	path := filepath.Join(testdir.New(t), FileName)
	joins := []Kept{{Since: "2026-12-06T10:00:00+01:00", Join: agyJoin()}}
	if err := Save(path, joins); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || len(got) != 1 || got[0] != joins[0] {
		t.Fatalf("loaded %+v, %v", got, err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"address": "localhost:46745"`) || !strings.Contains(string(b), `"token": "csrf"`) {
		t.Errorf("the file holds %s", b)
	}
}
