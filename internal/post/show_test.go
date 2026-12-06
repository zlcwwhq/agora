package post

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestWords(t *testing.T) {
	for in, want := range map[string]int{
		"":               0,
		" \n\t ":         0,
		"agora show":     2,
		"帖子太长":           4,
		"用agora看":        3,
		"  a\n\n  b,c  ": 2,
		"ひらがな カタカナ 한국어":  11,
	} {
		if got := Words(in); got != want {
			t.Errorf("Words(%q) = %d, want %d", in, got, want)
		}
	}
}

// words is a body of n words, w1 to wn.
func words(n int) string {
	w := make([]string, n)
	for i := range w {
		w[i] = fmt.Sprintf("w%d", i+1)
	}
	return strings.Join(w, " ")
}

// thread is a thread whose posts, numbered from 1, have the words of sizes;
// replyTo, if any, maps a post to the post it replies to, else the first.
func thread(focus int64, replyTo map[int64]int64, sizes ...int) Show {
	s := Show{Focus: focus, Thread: Thread{ID: 1}, Backlinks: []Backlink{}}
	for i, n := range sizes {
		id := int64(i + 1)
		p := Post{ID: id, Thread: 1, Body: words(n)}
		if id > 1 {
			to := int64(1)
			if r, ok := replyTo[id]; ok {
				to = r
			}
			p.ReplyTo = &to
		}
		s.Posts = append(s.Posts, p)
	}
	return s
}

func TestOpening(t *testing.T) {
	for in, want := range map[string]string{
		"":             "“”",
		"one\n\n  two": "“one two”",
		"帖子太长了，需要看上下文和省略提示。一二三": "“帖子太长了，需要看上下文 …”",
	} {
		if got := opening(in); got != want {
			t.Errorf("opening(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIndexOf(t *testing.T) {
	s := thread(2, nil, 100, 200, 300)
	s.Posts[2].Marks = []Mark{{Mark: "skip"}}
	ix := IndexOf(s)
	if ix.Focus != 2 || len(ix.Index) != 3 || ix.Index[0].ReplyTo != nil || *ix.Index[1].ReplyTo != 1 ||
		ix.Index[2].Words != 300 || ix.Index[0].Marks == nil || len(ix.Index[2].Marks) != 1 ||
		ix.Index[0].Opening != "“w1 w2 w3 w4 w5 w6 w7 w8 w9 w10 w11 w12 …”" {
		t.Errorf("IndexOf = %+v", ix)
	}
}

func TestShownIn(t *testing.T) {
	// 3 replies to 2; 4 refers to it; 5 replies to 3 and refers to 2 in
	// code, which doesn't count; 6 does both; 7 only marks it, and 8 marks
	// another post.
	s := thread(2, map[int64]int64{3: 2, 5: 3, 6: 2, 7: 3, 8: 3}, 100, 200, 10, 20, 30, 40, 5, 5)
	two, three := int64(2), int64(3)
	s.Posts[6].Marks = []Mark{{Mark: "cat:pit"}, {Mark: "reviews:#2", Key: "reviews", To: &two}}
	s.Posts[7].Marks = []Mark{{Mark: "reviews:#3", Key: "reviews", To: &three}}
	s.Posts[3].Body = "As #2 says, " + words(16)
	s.Posts[4].Body = "`#2` " + words(29)
	s.Posts[5].Body = "Against #2: " + words(38)
	s.Backlinks = []Backlink{{ID: 9, To: 2, Thread: 8}, {ID: 9, To: 3, Thread: 8}}
	sh, ok := ShownIn(s, 2)
	if !ok || sh.Post.ID != 2 || sh.Post.Body != words(200) || sh.ThreadWords != 409 || sh.Later != 6 || !reflect.DeepEqual(sh.After, []int64{3, 4, 5, 6, 7, 8}) || sh.Thread.ID != 1 {
		t.Fatalf("ShownIn = %+v, %v", sh, ok)
	}
	type f struct {
		id            int64
		reply, refers bool
		marked        string
	}
	var got []f
	for _, x := range sh.Followups {
		got = append(got, f{x.ID, x.Reply, x.Refers, strings.Join(x.Marked, " ")})
	}
	if want := []f{{3, true, false, ""}, {4, false, true, ""}, {6, true, true, ""}, {7, false, false, "reviews:#2"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("followups = %+v, want %+v", got, want)
	}
	if sh.Followups[0].Words != 10 || sh.Followups[0].Opening == "" {
		t.Errorf("followup entry = %+v", sh.Followups[0])
	}
	if !reflect.DeepEqual(sh.Backlinks, []Backlink{{ID: 9, To: 2, Thread: 8}}) {
		t.Errorf("backlinks = %+v", sh.Backlinks)
	}
	// The first post: every reply to it follows it up.
	if sh, _ = ShownIn(s, 1); len(sh.Followups) != 2 || sh.Followups[0].ID != 2 || sh.Followups[1].ID != 4 {
		t.Errorf("first post's followups = %+v", sh.Followups)
	}
	if sh, _ = ShownIn(s, 8); sh.Later != 0 || len(sh.After) != 0 || sh.Followups == nil || len(sh.Followups) != 0 {
		t.Errorf("last post: %+v", sh)
	}
	if _, ok := ShownIn(s, 9); ok {
		t.Error("ShownIn found a post the thread doesn't have")
	}
	if sh, _ = ShownIn(thread(1, nil, 5), 1); sh.Followups == nil || sh.Backlinks == nil {
		t.Errorf("empty lists are nil: %+v", sh)
	}
}

func TestFit(t *testing.T) {
	shown := func(sizes ...int) []Shown {
		var out []Shown
		for _, n := range sizes {
			out = append(out, Shown{Post: Post{Body: words(n)}})
		}
		return out
	}
	for _, c := range []struct {
		sizes []int
		want  int
	}{
		{nil, 0},
		{[]int{5000}, 1},
		{[]int{5000, 1}, 1},
		{[]int{2000, 2000, 1}, 2},
		{[]int{1000, 3500, 10}, 1},
		{[]int{100, 200, 300}, 3},
	} {
		if got := Fit(shown(c.sizes...)); got != c.want {
			t.Errorf("Fit(%v) = %d, want %d", c.sizes, got, c.want)
		}
	}
}
