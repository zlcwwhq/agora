package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

// manyWords is a body of n words, w1 to wn.
func manyWords(n int) string {
	w := make([]string, n)
	for i := range w {
		w[i] = fmt.Sprintf("w%d", i+1)
	}
	return strings.Join(w, " ")
}

// before reports whether a comes before b in out, both being there.
func before(out, a, b string) bool {
	i, j := strings.Index(out, a), strings.Index(out, b)
	return i >= 0 && j >= 0 && i < j
}

func TestShowPost(t *testing.T) {
	e := threadsEnv(t)
	e.ok(t, "post", "--title", "Long", "-m", manyWords(4000))
	e.ok(t, "reply", "1", "-m", manyWords(200))
	e.ok(t, "reply", "2", "-m", "No, "+manyWords(20))
	e.ok(t, "reply", "1", "-m", "As #2 found, "+manyWords(30))
	e.ok(t, "reply", "1", "-m", manyWords(50))
	e.ok(t, "types", "set", "pit")
	e.ok(t, "mark", "3", "cat:pit", "--title", "It lags")
	e.ok(t, "mark", "5", "reviews:#2")
	e.ok(t, "post", "--title", "Elsewhere", "-m", "see #2 and #4")

	// The post whole, then its followups: 3 replies to it, 4 refers to
	// it, and 5 only marks it. The thread's other bodies aren't printed.
	var js struct {
		Posts []struct {
			Post struct {
				ID   int64
				Body string
			}
			Thread      struct{ ID int64 }
			ThreadWords int `json:"thread_words"`
			Later       int
			Followups   []struct {
				ID            int64
				Words         int
				Reply, Refers bool
				Marked        []string
				Marks         []struct{ Mark string }
			}
			Backlinks []struct{ ID, To int64 }
		}
	}
	e.json(t, &js, "show", "2")
	if len(js.Posts) != 1 {
		t.Fatalf("show 2: %+v", js)
	}
	p := js.Posts[0]
	if p.Post.ID != 2 || p.Post.Body != manyWords(200)+"\n" || p.Thread.ID != 1 || p.ThreadWords != 4304 || p.Later != 3 || len(p.Followups) != 3 ||
		p.Followups[0].ID != 3 || !p.Followups[0].Reply || p.Followups[0].Refers || p.Followups[0].Words != 21 || len(p.Followups[0].Marks) != 1 ||
		p.Followups[1].ID != 4 || p.Followups[1].Reply || !p.Followups[1].Refers || len(p.Followups[1].Marked) != 0 ||
		p.Followups[2].ID != 5 || p.Followups[2].Reply || p.Followups[2].Refers || len(p.Followups[2].Marked) != 1 || p.Followups[2].Marked[0] != "reviews:#2" ||
		len(p.Backlinks) != 1 || p.Backlinks[0].ID != 6 || p.Backlinks[0].To != 2 {
		t.Errorf("show 2: %+v", p)
	}
	out := e.ok(t, "show", "2")
	for _, want := range []string{
		"#1 Long\n",
		" · 4 replies · 4304 words\n\n── #2 · ",
		"Posts of this thread that reply to #2, refer to it, or mark it:\n",
		"  #3  codex/019a2b3c@testbox  21 w  reply to #2 · pit: It lags\n",
		"  #4  codex/019a2b3c@testbox  33 w  refers to #2 · “As #2 found, w1 w2 w3 w4 w5 w6 w7 w8 w9 …”\n",
		"  #5  codex/019a2b3c@testbox  50 w  reviews:#2",
		"Referenced from other threads:\n  #6 in #6 \"Elsewhere\" → #2\n",
		"agora show 2 --index lists the 5 posts of thread #1; 3 come after #2: #3 #4 #5.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show 2 lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "w201") || strings.Contains(out, "w4000") || strings.Contains(out, "▶") {
		t.Errorf("show 2 prints more than the post:\n%s", out)
	}

	// Several ids: each post once, in the order given, a thread's header
	// once, and the hint after its last post.
	out = e.ok(t, "show", "5", "6", "3", "5")
	if strings.Count(out, "── #5 · ") != 1 || strings.Count(out, "#1 Long\n") != 2 || !before(out, "── #5 · ", "#6 Elsewhere\n") ||
		!before(out, "#6 Elsewhere\n", "── #3 · ") || strings.Count(out, "--index lists") != 2 || !before(out, "── #3 · ", "agora show 3 --index lists the 5 posts of thread #1; 2 come after #3: #4 #5.") {
		t.Errorf("show 5 6 3 5:\n%s", out)
	}
	e.json(t, &js, "show", "3", "2")
	if len(js.Posts) != 2 || js.Posts[0].Post.ID != 3 || js.Posts[1].Post.ID != 2 {
		t.Errorf("show 3 2: %+v", js)
	}
	if out := e.ok(t, "show", "4"); !strings.Contains(out, "; 1 comes after #4: #5.\n") {
		t.Errorf("show 4:\n%s", out)
	}
	if out := e.ok(t, "show", "5"); !strings.Contains(out, "; none come after #5.") {
		t.Errorf("show 5:\n%s", out)
	}
	// Several ids stop before the bodies pass 4000 words, the first whole,
	// and say how to show the rest; JSON has them all.
	out = e.ok(t, "show", "2", "1", "3")
	if !strings.Contains(out, "── #2 · ") || strings.Contains(out, "w4000") || strings.Contains(out, "── #3 · ") ||
		!strings.Contains(out, "; 3 come after #2: #3 #4 #5.\n\nagora show 1 3 shows the other 2 posts (4021 words).\n") {
		t.Errorf("show 2 1 3:\n%s", out)
	}
	if out := e.ok(t, "show", "1", "2"); !strings.Contains(out, " w4000\n") || !strings.HasSuffix(out, "agora show 2 shows the other post (200 words).\n") {
		t.Errorf("show 1 2:\n%s", out)
	}
	if e.json(t, &js, "show", "2", "1", "3"); len(js.Posts) != 3 {
		t.Errorf("show 2 1 3 --json: %+v", js)
	}
	// A thread of one post has no hint.
	if out := e.ok(t, "show", "6"); strings.Contains(out, "--index") {
		t.Errorf("show 6:\n%s", out)
	}

	// --index: a line for each post, without bodies.
	var ix struct {
		Focus int64
		Index []struct {
			ID      int64
			ReplyTo *int64 `json:"reply_to"`
			Words   int
			Marks   []struct{ Mark string }
		}
	}
	e.json(t, &ix, "show", "2", "--index")
	if ix.Focus != 2 || len(ix.Index) != 5 || ix.Index[0].Words != 4000 || len(ix.Index[2].Marks) != 1 || ix.Index[0].ReplyTo != nil || *ix.Index[2].ReplyTo != 2 {
		t.Errorf("--index: %+v", ix)
	}
	out = e.ok(t, "show", "2", "--index")
	for _, want := range []string{
		" · 4 replies · 4304 words\n\n",
		"  #1  codex/019a2b3c@testbox  4000 w  first post · “w1 w2 w3 w4 w5 w6 w7 w8 w9 w10 w11 w12 …”\n",
		"▶ #2  codex/019a2b3c@testbox  200 w  “w1 w2 w3 w4 w5 w6 w7 w8 w9 w10 w11 w12 …”\n",
		"  #3  codex/019a2b3c@testbox  21 w  reply to #2 · pit: It lags\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("--index lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "w13") {
		t.Errorf("--index prints bodies:\n%s", out)
	}

	// --full-thread: the whole thread, the post marked, with a note when
	// it is long.
	var full struct {
		Focus     int64
		Posts     []struct{ ID int64 }
		Backlinks []struct{ ID, To int64 }
	}
	e.json(t, &full, "show", "2", "--full-thread")
	if full.Focus != 2 || len(full.Posts) != 5 || len(full.Backlinks) != 2 {
		t.Errorf("--full-thread: %+v", full)
	}
	out = e.ok(t, "show", "2", "--full-thread")
	if !strings.Contains(out, " words\n\nThis thread has 4304 words in 5 posts; agora show 2 --index lists them.\n\n── #1 · ") ||
		!before(out, "── #1 · ", "▶▶ #2 · ") || !strings.Contains(out, " w4000\n") || !strings.Contains(out, "mark: cat:pit") {
		t.Errorf("--full-thread:\n%s", out)
	}
	if out := e.ok(t, "show", "6", "--full-thread"); strings.Contains(out, "This thread has") {
		t.Errorf("a short thread has a note:\n%s", out)
	}

	// -h says that a correction may not link to the post, how to read
	// several, and that --full-thread may be cut.
	r := e.run("show", "-h")
	for _, want := range []string{"A later post can correct a post without replying to it", "agora show 237 173", "4000 words, so with several ids agora show stops before that"} {
		if !strings.Contains(r.err, want) {
			t.Errorf("show -h lacks %q:\n%s", want, r.err)
		}
	}

	e.mustFail(t, 2, "--index and --full-thread exclude each other", "show", "2", "--index", "--full-thread")
	e.mustFail(t, 2, "--index and --full-thread take one ID", "show", "2", "3", "--index")
	e.mustFail(t, 2, "--index and --full-thread take one ID", "show", "2", "3", "--full-thread")
	e.mustFail(t, 1, "no post #9 on board proj", "show", "2", "9")
}

func TestComeAfter(t *testing.T) {
	ids := func(from, to int64) []int64 {
		var out []int64
		for id := from; id <= to; id++ {
			out = append(out, id)
		}
		return out
	}
	for _, c := range []struct {
		sh   post.Shown
		want string
	}{
		{post.Shown{Post: post.Post{ID: 5}}, "none come after #5"},
		{post.Shown{Post: post.Post{ID: 4}, Later: 1, After: ids(5, 5)}, "1 comes after #4: #5"},
		{post.Shown{Post: post.Post{ID: 1}, Later: 8, After: ids(2, 9)}, "8 come after #1: #2 #3 #4 #5 #6 #7 #8 #9"},
		{post.Shown{Post: post.Post{ID: 1}, Later: 9, After: ids(2, 10)}, "9 come after #1"},
	} {
		if got := comeAfter(c.sh); got != c.want {
			t.Errorf("comeAfter(%d after #%d) = %q, want %q", c.sh.Later, c.sh.Post.ID, got, c.want)
		}
	}
}
