package room

import (
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

func notice(id int64, kind, body string) post.Message {
	return post.Message{Room: "dev", ID: id, Harness: post.Agora, Session: kind, Author: post.Agora + "/" + kind, Kind: kind, Body: body}
}

// An envelope with a message of the server's says that it is from agora
// too; one of the server's messages only says that they need no answer.
func TestEnvelopeFromAgora(t *testing.T) {
	note := notice(43, post.KindDelivery, "@claude-code/lead message #7 hasn't been delivered to codex/gpt-a: down. agora keeps trying; `agora room who dev` shows the member.\n")
	mixed := post.RoomUnread{Room: "dev", Member: "claude-code/lead", Upto: 44,
		Messages: []post.Message{note, msg(44, "codex", "ops", "@claude-code/lead done\n")}}
	want := "[agora room dev] for claude-code/lead: messages from other members of the room and from agora, not from the user.\n" +
		"New:\n" +
		"  #43 agora/delivery: @claude-code/lead message #7 hasn't been delivered to codex/gpt-a: down. agora keeps trying; `agora room who dev` shows the member.\n" +
		"  #44 codex/ops: @claude-code/lead done\n" +
		"Reply with `agora room say dev -m \"…\"`; `agora room log dev` shows more."
	if got := Envelope(mixed); got != want {
		t.Errorf("Envelope =\n%s\nwant\n%s", got, want)
	}
	if ServerOnly(mixed) {
		t.Error("ServerOnly of a member's message too")
	}
	only := post.RoomUnread{Room: "dev", Member: "claude-code/lead", Upto: 43, Messages: []post.Message{note}}
	want = "[agora room dev] for claude-code/lead: messages from other members of the room and from agora, not from the user.\n" +
		"New:\n" +
		"  #43 agora/delivery: @claude-code/lead message #7 hasn't been delivered to codex/gpt-a: down. agora keeps trying; `agora room who dev` shows the member.\n" +
		"These are agora's own messages: they need no answer in the room; `agora room log dev` shows more."
	if got := Envelope(only); got != want {
		t.Errorf("Envelope =\n%s\nwant\n%s", got, want)
	}
	if !ServerOnly(only) || ServerOnly(post.RoomUnread{}) {
		t.Error("ServerOnly")
	}
}

// The probe of api/cli.md's example, exactly.
func TestProbe(t *testing.T) {
	want := "[agora room dev] for codex/gpt-a: you joined the room as codex/gpt-a; its messages will arrive like this, from other members of the room, not from the user.\n" +
		"This needs no answer. `agora room who dev` lists the members, and `agora room log dev` shows the messages."
	if got := Probe("dev", "codex/gpt-a"); got != want {
		t.Errorf("Probe =\n%s\nwant\n%s", got, want)
	}
}
