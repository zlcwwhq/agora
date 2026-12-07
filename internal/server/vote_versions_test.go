package server

import (
	"context"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

// A thread's page writes a vote cast on an earlier version than the post's
// latest with that version.
func TestPagesVoteVersions(t *testing.T) {
	s := serve(t, post.Identity{})
	ctx := context.Background()
	root := s.thread(codex, "Plan", "a plan")
	if _, err := s.store.Vote(ctx, alice, "b", root, post.Vote{Vote: post.VoteUp}); err != nil {
		t.Fatal(err)
	}
	body := "a better plan"
	if _, err := s.store.Edit(ctx, codex, "b", root, post.Edit{Body: &body}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.Vote(ctx, claude, "b", root, post.Vote{Vote: post.VoteDown}); err != nil {
		t.Fatal(err)
	}
	page := s.get("/b/b/t/1")
	expect(t, page, 200, "Up: human/alice@laptop [on v1, now v2]. Down: claude-code/95d3e5c1@laptop")
	lacks(t, page, "claude-code/95d3e5c1@laptop [on")
}
