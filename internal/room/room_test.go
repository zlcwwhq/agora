package room

import (
	"slices"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

func msg(id int64, harness, session, body string) post.Message {
	return post.Message{Room: "dev", ID: id, Harness: harness, Session: session, Node: "laptop",
		Author: post.Author(harness, session, "laptop"), Body: body}
}

// The envelope of api/cli.md's example, exactly: the context isn't in it.
func TestEnvelope(t *testing.T) {
	u := post.RoomUnread{
		Room: "dev", Member: "claude-code/reviewer", Cursor: 38, Upto: 42,
		Earlier: []post.Message{msg(39, "codex", "ops", "the upgrade runs in one transaction\n")},
		Messages: []post.Message{
			msg(41, "human", "alice", "@all standup in 5\n"),
			msg(42, "codex", "ops", "@claude-code/reviewer can you check upgrade-7.sql?\nIt adds four tables.\n"),
		},
	}
	want := "[agora dev] from human/alice #41: @all standup in 5\n" +
		"[agora dev] from codex/ops #42: @claude-code/reviewer can you check upgrade-7.sql?\n" +
		"It adds four tables."
	if got := Envelope(u); got != want {
		t.Errorf("Envelope =\n%s\nwant\n%s", got, want)
	}
}

func TestEnvelopeWithoutContext(t *testing.T) {
	u := post.RoomUnread{
		Room: "ops-2", Member: "codex/019a2b3c", Upto: 7,
		Messages: []post.Message{
			// Authors are displayed without a node, sessions shortened;
			// further lines, empty ones too, are as they are, and only the
			// final newline adds no line.
			msg(7, "claude-code", "95d3e5c1-1111", "first\n\nthird\n\n"),
			msg(8, "human", "bob", "no newline"),
		},
	}
	want := "[agora ops-2] from claude-code/95d3e5c1 #7: first\n" +
		"\n" +
		"third\n" +
		"\n" +
		"[agora ops-2] from human/bob #8: no newline"
	if got := Envelope(u); got != want {
		t.Errorf("Envelope =\n%q\nwant\n%q", got, want)
	}
}

func ids(ms []post.Message) []int64 {
	var out []int64
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

func TestMerge(t *testing.T) {
	first := post.RoomUnread{Room: "dev", Member: "codex/ops", Cursor: 10, Upto: 12,
		Earlier:  []post.Message{msg(8, "human", "bob", "x\n"), msg(9, "human", "bob", "y\n")},
		Messages: []post.Message{msg(11, "human", "alice", "@codex a\n"), msg(12, "human", "alice", "@codex b\n")}}
	// What arrived meanwhile goes with them.
	then := post.RoomUnread{Room: "dev", Member: "codex/ops", Cursor: 10, Upto: 15,
		Earlier:  []post.Message{msg(9, "human", "bob", "y\n")},
		Messages: []post.Message{msg(11, "human", "alice", "@codex a\n"), msg(12, "human", "alice", "@codex b\n"), msg(14, "human", "alice", "@codex c\n")}}
	u := Merge(first, then)
	if u.Room != "dev" || u.Member != "codex/ops" || u.Cursor != 10 || u.Upto != 15 ||
		!slices.Equal(ids(u.Messages), []int64{11, 12, 14}) || !slices.Equal(ids(u.Earlier), []int64{8, 9}) {
		t.Errorf("Merge = %+v", u)
	}
	if got := Span(u); got != "3 messages, #11 to #14" {
		t.Errorf("Span = %q", got)
	}

	// The later answer may lack messages, as when another request marked
	// them meanwhile: none is lost, and the cursor is the latest.
	gone := post.RoomUnread{Room: "dev", Member: "codex/ops", Cursor: 12, Upto: 13, Messages: []post.Message{}, Earlier: []post.Message{}}
	u = Merge(first, gone)
	if u.Cursor != 12 || u.Upto != 13 || !slices.Equal(ids(u.Messages), []int64{11, 12}) || !slices.Equal(ids(u.Earlier), []int64{8, 9}) {
		t.Errorf("Merge with an empty answer = %+v", u)
	}
	if got := Span(post.RoomUnread{Messages: u.Messages[:1]}); got != "1 message, #11" {
		t.Errorf("Span = %q", got)
	}

	// The context is that of the answer whose messages start first, before
	// them all.
	early := post.RoomUnread{Room: "dev", Member: "codex/ops", Cursor: 5, Upto: 12,
		Earlier:  []post.Message{msg(4, "human", "bob", "z\n")},
		Messages: []post.Message{msg(6, "human", "alice", "@codex z\n")}}
	if u := Merge(first, early); !slices.Equal(ids(u.Messages), []int64{6, 11, 12}) || !slices.Equal(ids(u.Earlier), []int64{4}) {
		t.Errorf("Merge = %+v", u)
	}
	if u := Merge(gone); len(u.Messages) != 0 || u.Messages == nil || u.Earlier == nil || Span(u) != "no messages" {
		t.Errorf("Merge of nothing = %+v", u)
	}
}
