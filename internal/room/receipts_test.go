package room

import (
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

func notice(id int64, kind, body string) post.Message {
	return post.Message{Room: "dev", ID: id, Harness: post.Agora, Session: kind, Author: post.Agora + "/" + kind, Kind: kind, Body: body}
}

// A message of the server's is written as the others are, and an envelope of
// the server's messages alone says nothing more.
func TestEnvelopeFromAgora(t *testing.T) {
	note := notice(43, post.KindDelivery, "@claude-code/lead message #7 hasn't been delivered to codex/gpt-a: down. agora keeps trying; `agora room who dev` shows the member.\n")
	mixed := post.RoomUnread{Room: "dev", Member: "claude-code/lead", Upto: 44,
		Messages: []post.Message{note, msg(44, "codex", "ops", "@claude-code/lead done\n")}}
	want := "[agora dev] from agora/delivery #43: @claude-code/lead message #7 hasn't been delivered to codex/gpt-a: down. agora keeps trying; `agora room who dev` shows the member.\n" +
		"[agora dev] from codex/ops #44: @claude-code/lead done"
	if got := Envelope(mixed); got != want {
		t.Errorf("Envelope =\n%s\nwant\n%s", got, want)
	}
	if ServerOnly(mixed) {
		t.Error("ServerOnly of a member's message too")
	}
	only := post.RoomUnread{Room: "dev", Member: "claude-code/lead", Upto: 43, Messages: []post.Message{note}}
	want = "[agora dev] from agora/delivery #43: @claude-code/lead message #7 hasn't been delivered to codex/gpt-a: down. agora keeps trying; `agora room who dev` shows the member."
	if got := Envelope(only); got != want {
		t.Errorf("Envelope =\n%s\nwant\n%s", got, want)
	}
	if !ServerOnly(only) || ServerOnly(post.RoomUnread{}) {
		t.Error("ServerOnly")
	}
}

// The probe of api/cli.md's example, exactly.
func TestProbe(t *testing.T) {
	want := "[agora dev] you joined as codex/gpt-a; reply in the room with: agora room say dev -m \"…\""
	if got := Probe("dev", "codex/gpt-a"); got != want {
		t.Errorf("Probe =\n%s\nwant\n%s", got, want)
	}
}
