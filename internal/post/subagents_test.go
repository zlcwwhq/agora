package post

import "testing"

const (
	parent   = "95d3e5c1-1111-4000-8000-000000000001"
	subagent = parent + ".haiku-a"
	sibling  = parent + ".haiku-b"
)

func TestSubagentAuthors(t *testing.T) {
	for _, c := range []struct{ session, want string }{
		{subagent, "claude-code/95d3e5c1.haiku-a@laptop"},
		{sibling, "claude-code/95d3e5c1.haiku-b@laptop"},
		{parent, "claude-code/95d3e5c1@laptop"},
		{"e2e.reviewer", "claude-code/e2e.reviewer@laptop"},
		{"review-the-long-track.helper", "claude-code/review-the-long-track.helper@laptop"},
		{parent + ".a.reviewer", "claude-code/95d3e5c1.reviewer@laptop"},
		// Only a last part that is a name, after something, is kept.
		{parent + ".Haiku", "claude-code/95d3e5c1@laptop"},
		{parent + ".2b", "claude-code/95d3e5c1@laptop"},
		{".haiku-a-long", "claude-code/.haiku-a@laptop"},
		{"v1.2", "claude-code/v1.2@laptop"},
	} {
		if got := Author("claude-code", c.session, "laptop"); got != c.want {
			t.Errorf("Author(claude-code, %q) = %q, want %q", c.session, got, c.want)
		}
	}
}

func TestStartsSession(t *testing.T) {
	for _, c := range []struct {
		prefix, session string
		want            bool
	}{
		{"95d3e5c1.haiku-a", subagent, true},
		{"95d3.haiku-a", subagent, true},
		{parent + ".haiku-a", subagent, true},
		{"95d3e5c1.haiku-a", sibling, false},
		{"95d3e5c1.haiku-a", parent, false},
		{"95d3e5c1.haiku", subagent, false},
		{"95d3e5c2.haiku-a", subagent, false},
		{".haiku-a", subagent, false},
		// The start of a session, as before.
		{"95d3e5c1", subagent, true},
		{"95d3e5c1", parent, true},
		{"95d3e5c1-1111-4000-8000-000000000001.h", subagent, true},
		{"019a", parent, false},
	} {
		if got := StartsSession(c.prefix, c.session); got != c.want {
			t.Errorf("StartsSession(%q, %q) = %v, want %v", c.prefix, c.session, got, c.want)
		}
	}
	// Every session, as it is displayed, is the start of itself.
	for _, s := range []string{subagent, sibling, parent, parent + ".a.reviewer", "ab.cdefghij.x", "e2e", "Session_With_Caps", parent + ".Haiku"} {
		if !StartsSession(ShortSession(s), s) {
			t.Errorf("StartsSession(%q, %q) = false", ShortSession(s), s)
		}
	}
}

func TestSubagentMentionsAndMembers(t *testing.T) {
	for _, c := range []struct {
		mention, session string
		want             bool
	}{
		{"95d3e5c1.haiku-a", subagent, true},
		{"95d3e5c1.haiku-a", sibling, false},
		{"95d3e5c1.haiku-a", parent, false},
		{"95d3e5c1", subagent, true},
	} {
		if got := (Mention{"claude-code", c.mention}).Names("claude-code", c.session); got != c.want {
			t.Errorf("@claude-code/%s names %s = %v, want %v", c.mention, c.session, got, c.want)
		}
	}

	a, b, p := MemberKey{"claude-code", subagent}, MemberKey{"claude-code", sibling}, MemberKey{"claude-code", parent}
	if a.String() != "claude-code/95d3e5c1.haiku-a" || b.String() != "claude-code/95d3e5c1.haiku-b" || p.String() != "claude-code/95d3e5c1" {
		t.Errorf("members = %s, %s, %s", a, b, p)
	}
	keys := []MemberKey{a, b, p}
	alice := MemberKey{Person, "alice"}
	toA := []Mention{{"claude-code", "95d3e5c1.haiku-a"}}
	if !Reaches(alice, toA, a, keys) || Reaches(alice, toA, b, keys) || Reaches(alice, toA, p, keys) {
		t.Error("@claude-code/95d3e5c1.haiku-a doesn't reach its member alone")
	}

	members := []Member{{Harness: "claude-code", Name: subagent}, {Harness: "claude-code", Name: sibling}, {Harness: "claude-code", Name: parent}}
	if got, err := FindMember("dev", members, MemberKey{"claude-code", "95d3e5c1.haiku-b"}); err != nil || got != b {
		t.Errorf("FindMember(claude-code/95d3e5c1.haiku-b) = %v, %v", got, err)
	}
	// The parent, as agora room who shows it or in full, though its
	// subagents' names start with both.
	for _, name := range []string{"95d3e5c1", parent} {
		if got, err := FindMember("dev", members, MemberKey{"claude-code", name}); err != nil || got != p {
			t.Errorf("FindMember(claude-code/%s) = %v, %v; want %v", name, got, err, p)
		}
	}
	// Two members shown alike, and none shown as the start, are several.
	other := Member{Harness: "claude-code", Name: "95d3e5c1-2222-4000-8000-000000000002"}
	for _, name := range []string{"95d3e5c1", "95d3"} {
		if got, err := FindMember("dev", append(members, other), MemberKey{"claude-code", name}); err == nil {
			t.Errorf("FindMember(claude-code/%s) of four = %v", name, got)
		}
	}
}
