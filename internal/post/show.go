package post

import (
	"slices"
	"strings"
	"unicode"
)

// LongWords is the most words of bodies that agora show prints of several
// posts, and that --full-thread prints without a note on its size: a
// harness may cut a longer output.
const LongWords = 4000

// NamedAfter is the most posts after a post that agora show names.
const NamedAfter = 8

// Entry is a post without its body: what agora show --index lists of it.
type Entry struct {
	ID      int64  `json:"id"`
	Author  string `json:"author"`
	ReplyTo *int64 `json:"reply_to"`
	Words   int    `json:"words"`
	Step    *Step  `json:"step"`
	Marks   []Mark `json:"marks"`
	// Opening is the body's first OpeningWords words, quoted, its white
	// space collapsed, for the text of agora show.
	Opening string `json:"-"`
}

// OpeningWords is the words of a body that agora show quotes.
const OpeningWords = 12

// entryOf is post p without its body.
func entryOf(p Post) Entry {
	marks := p.Marks
	if marks == nil {
		marks = []Mark{}
	}
	return Entry{ID: p.ID, Author: p.Author, ReplyTo: p.ReplyTo, Words: Words(p.Body), Step: p.Step, Marks: marks, Opening: opening(p.Body)}
}

// Opening is what board events say a post is about: its opening, as agora
// show writes it.
func Opening(s string) string { return opening(s) }

// opening quotes the first OpeningWords words of s, its white space
// collapsed, ending with … if s has more.
func opening(s string) string {
	w := wordSpans(s)
	if len(w) == 0 {
		return "“”"
	}
	n := min(len(w), OpeningWords)
	out := strings.Join(strings.Fields(s[w[0].start:w[n-1].end]), " ")
	if len(w) > n {
		out += " …"
	}
	return "“" + out + "”"
}

// Index is a thread's index, as agora show --index prints it.
type Index struct {
	Focus  int64   `json:"focus"`
	Thread Thread  `json:"thread"`
	Index  []Entry `json:"index"`
}

// IndexOf lists the posts of s, without their bodies.
func IndexOf(s Show) Index {
	out := Index{Focus: s.Focus, Thread: s.Thread, Index: []Entry{}}
	for _, p := range s.Posts {
		out.Index = append(out.Index, entryOf(p))
	}
	return out
}

// Followup is a post that replies to a post of its thread, refers to it,
// or has a mark whose value is it.
type Followup struct {
	Entry
	Reply  bool `json:"reply"`
	Refers bool `json:"refers"`
	// Marked are its marks whose value is the post, as agora mark takes
	// them.
	Marked []string `json:"marked"`
}

// Shown is a post as agora show prints it: whole, in its thread, with the
// posts of the thread that follow it up and the references to it from
// other threads.
type Shown struct {
	Post        Post   `json:"post"`
	Thread      Thread `json:"thread"`
	ThreadWords int    `json:"thread_words"`
	// Later is how many posts of the thread come after the post, and
	// After their ids.
	Later     int        `json:"later"`
	After     []int64    `json:"-"`
	Followups []Followup `json:"followups"`
	Backlinks []Backlink `json:"backlinks"`
}

// ShownIn is post id of thread s as agora show prints it, and false if s
// has no post id.
func ShownIn(s Show, id int64) (Shown, bool) {
	i := slices.IndexFunc(s.Posts, func(p Post) bool { return p.ID == id })
	if i < 0 {
		return Shown{}, false
	}
	out := Shown{Post: s.Posts[i], Thread: s.Thread, ThreadWords: ThreadWords(s), Later: len(s.Posts) - 1 - i, Followups: []Followup{}, Backlinks: []Backlink{}}
	for _, p := range s.Posts[i+1:] {
		out.After = append(out.After, p.ID)
	}
	for _, p := range s.Posts {
		if p.ID == id {
			continue
		}
		reply := p.ReplyTo != nil && *p.ReplyTo == id
		refers := slices.Contains(Refs(p.Body), id)
		marked := []string{}
		for _, m := range p.Marks {
			if m.To != nil && *m.To == id {
				marked = append(marked, m.Mark)
			}
		}
		if reply || refers || len(marked) > 0 {
			out.Followups = append(out.Followups, Followup{entryOf(p), reply, refers, marked})
		}
	}
	for _, b := range s.Backlinks {
		if b.To == id {
			out.Backlinks = append(out.Backlinks, b)
		}
	}
	return out, true
}

// Fit is how many of shown, from the first, agora show prints: the first
// however long, then each whose body keeps the words of the bodies
// printed within LongWords, up to the first that doesn't.
func Fit(shown []Shown) int {
	words := 0
	for i, sh := range shown {
		words += Words(sh.Post.Body)
		if i > 0 && words > LongWords {
			return i
		}
	}
	return len(shown)
}

// ThreadWords counts the words of the bodies of the posts of s.
func ThreadWords(s Show) int {
	n := 0
	for _, p := range s.Posts {
		n += Words(p.Body)
	}
	return n
}

// wordSpan is a word's bytes in a body: [start, end).
type wordSpan struct{ start, end int }

// wordSpans splits a body into its words: runs of characters that are not
// white space, each Han, Hiragana, Katakana, or Hangul character being a
// word of its own.
func wordSpans(s string) []wordSpan {
	var out []wordSpan
	start := -1
	for i, r := range s {
		switch {
		case unicode.IsSpace(r):
			if start >= 0 {
				out = append(out, wordSpan{start, i})
				start = -1
			}
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			if start >= 0 {
				out = append(out, wordSpan{start, i})
				start = -1
			}
			out = append(out, wordSpan{i, i + len(string(r))})
		case start < 0:
			start = i
		}
	}
	if start >= 0 {
		out = append(out, wordSpan{start, len(s)})
	}
	return out
}

// Words counts a text's words, as agora show does.
func Words(s string) int { return len(wordSpans(s)) }
