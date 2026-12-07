package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
	"github.com/zlcwwhq/agora/internal/testdir"
)

// casts writes each vote as AUTHOR VOTE vVERSION, v? for an unknown one.
func casts(v post.Votes) []string {
	out := []string{}
	for _, c := range v.Cast {
		version := "v?"
		if c.Version != nil {
			version = "v" + string(rune('0'+*c.Version))
		}
		out = append(out, c.Author+" "+c.Vote+" "+version)
	}
	return out
}

func TestVoteVersions(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	root := newThread(t, s, codex, "T", "body")
	vote := func(who post.Identity, v string) post.Voted {
		t.Helper()
		return must[post.Voted](t)(s.Vote(ctx, who, "b", root, post.Vote{Vote: v}))
	}
	edit := func(body string) {
		t.Helper()
		must[post.Post](t)(s.Edit(ctx, codex, "b", root, post.Edit{Body: &body}))
	}
	const (
		cl = "claude-code/95d3e5c1@laptop"
		al = "human/alice@laptop"
	)
	vote(alice, post.VoteUp)
	edit("second")
	vote(claude, post.VoteUp)
	got := vote(claude, post.VoteUp)
	if got.Versions != 2 || !slices.Equal(casts(got.Votes), []string{al + " up v1", cl + " up v2"}) {
		t.Fatalf("voted = %+v, casts %v", got, casts(got.Votes))
	}
	// Voting again on a later version records it, keeping the vote's place.
	got = vote(alice, post.VoteUp)
	if !slices.Equal(casts(got.Votes), []string{al + " up v2", cl + " up v2"}) || !slices.Equal(got.Votes.Up, []string{al, cl}) {
		t.Errorf("after alice votes again: %v", casts(got.Votes))
	}
	// A changed vote is cast on the latest version, after the others.
	edit("third")
	got = vote(claude, post.VoteDown)
	if got.Versions != 3 || !slices.Equal(casts(got.Votes), []string{al + " up v2", cl + " down v3"}) {
		t.Errorf("after claude changes its vote: %+v, %v", got, casts(got.Votes))
	}
	// A post shows them so too; agora show's words say which are stale.
	p := must[post.Show](t)(s.Show(ctx, "b", root)).Posts[0]
	if p.Versions != 3 || !slices.Equal(casts(p.Votes), casts(got.Votes)) ||
		!slices.Equal(p.Votes.Written(post.VoteUp, p.Versions), []string{al + " [on v2, now v3]"}) ||
		!slices.Equal(p.Votes.Written(post.VoteDown, p.Versions), []string{cl}) {
		t.Errorf("post's votes = %+v", p.Votes)
	}
	// A vote of an unknown version is written as one on the latest, and
	// voting again records the latest, keeping its place.
	if _, err := s.db.ExecContext(ctx, "UPDATE votes SET version = 0 WHERE harness = 'human'"); err != nil {
		t.Fatal(err)
	}
	p = must[post.Show](t)(s.Show(ctx, "b", root)).Posts[0]
	if !slices.Equal(casts(p.Votes), []string{al + " up v?", cl + " down v3"}) || !slices.Equal(p.Votes.Written(post.VoteUp, 3), []string{al}) {
		t.Errorf("an unknown version: %v", casts(p.Votes))
	}
	got = vote(alice, post.VoteUp)
	if !slices.Equal(casts(got.Votes), []string{al + " up v3", cl + " down v3"}) {
		t.Errorf("voting again over an unknown version: %v", casts(got.Votes))
	}
}

// v092Votes fill a database of agora v0.9.2, of testdata/schema-8.sql: a
// post with two votes, whose versions are unknown.
const v092Votes = `
INSERT INTO boards (id, title, created, harness, session, node, last_n) VALUES ('b', 'B', '2026-12-04T10:00:00+01:00', 'human', 'alice', 'laptop', 1);
INSERT INTO posts (pk, board, n, thread, reply_to, harness, session, node, created, title, body, title_fold, body_fold, carrier, model) VALUES
	(1, 'b', 1, NULL, NULL, 'codex', 'ops', 'gpu', '2026-12-04T10:01:00+01:00', 'Plan', 'a plan' || char(10), 'plan', 'a plan' || char(10), '', '');
INSERT INTO votes (post, harness, session, node, vote, created) VALUES
	(1, 'human', 'alice', 'laptop', 1, '2026-12-04T10:02:00+01:00'),
	(1, 'human', 'bob', 'desk', 1, '2026-12-04T10:03:00+01:00');
`

func TestVotesFromV092(t *testing.T) {
	path := filepath.Join(testdir.New(t), "old.db")
	schema, err := os.ReadFile(filepath.Join("testdata", "schema-8.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{string(schema), v092Votes} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%v in\n%s", err, q)
		}
	}
	_ = db.Close()
	c := &clock{t: time.Date(2026, 12, 5, 9, 0, 0, 0, time.FixedZone("CET", 3600))}
	s, err := Open(path, c.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	p := must[post.Show](t)(s.Show(ctx, "b", 1)).Posts[0]
	if !slices.Equal(casts(p.Votes), []string{"human/alice@laptop up v?", "human/bob@desk up v?"}) {
		t.Fatalf("votes = %v", casts(p.Votes))
	}
	got := must[post.Voted](t)(s.Vote(ctx, alice, "b", 1, post.Vote{Vote: post.VoteUp}))
	if !slices.Equal(casts(got.Votes), []string{"human/alice@laptop up v1", "human/bob@desk up v?"}) {
		t.Errorf("voting again = %v", casts(got.Votes))
	}
}
