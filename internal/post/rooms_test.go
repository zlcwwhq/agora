package post

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRoomIDs(t *testing.T) {
	for _, in := range []string{"dev", "a", "r-2", strings.Repeat("a", 32)} {
		if !ValidRoom(in) || CheckRoom(in) != nil {
			t.Errorf("ValidRoom(%q) = false", in)
		}
	}
	for _, in := range []string{"", "Dev", "2dev", "d_v", strings.Repeat("a", 33), "d/v"} {
		if ValidRoom(in) || KindOf(CheckRoom(in)) != Invalid {
			t.Errorf("ValidRoom(%q) = true", in)
		}
	}
	if KindOf(NoRoom("dev")) != NotFound || !strings.Contains(NoRoom("dev").Error(), "agora rooms") {
		t.Errorf("NoRoom = %v", NoRoom("dev"))
	}
}

func TestMemberOf(t *testing.T) {
	agent := Identity{Harness: "claude-code", Session: "95d3e5c1-1111", Node: "laptop"}
	person := Identity{Harness: Person, Session: "alice", Node: "laptop"}
	for _, c := range []struct {
		who  Identity
		name string
		want MemberKey
	}{
		{agent, "", MemberKey{"claude-code", "95d3e5c1-1111"}},
		{agent, "reviewer", MemberKey{"claude-code", "reviewer"}},
		{person, "", MemberKey{Person, "alice"}},
	} {
		if got, err := MemberOf(c.who, c.name); err != nil || got != c.want {
			t.Errorf("MemberOf(%v, %q) = %v, %v; want %v", c.who, c.name, got, err, c.want)
		}
	}
	for _, c := range []struct {
		who  Identity
		name string
	}{
		{person, "bob"},
		{agent, "Reviewer"},
		{agent, "9ops"},
		{agent, strings.Repeat("a", 33)},
		{Identity{Harness: All, Session: "x", Node: "n"}, ""},
		{Identity{Harness: All, Session: "x", Node: "n"}, "ops"},
	} {
		if _, err := MemberOf(c.who, c.name); KindOf(err) != Invalid {
			t.Errorf("MemberOf(%v, %q) = %v, want an Invalid error", c.who, c.name, err)
		}
	}
	if CheckRoomIdentity(agent) != nil || KindOf(CheckRoomIdentity(Identity{Harness: All, Session: "x"})) != Invalid {
		t.Error("CheckRoomIdentity doesn't refuse the harness all alone")
	}
	if got := (MemberKey{"claude-code", "95d3e5c1-1111"}).String(); got != "claude-code/95d3e5c1" {
		t.Errorf("String = %q", got)
	}
}

func TestReaches(t *testing.T) {
	reviewer := MemberKey{"claude-code", "reviewer"}
	session := MemberKey{"claude-code", "95d3e5c1-1111"}
	ops := MemberKey{"codex", "ops"}
	ops2 := MemberKey{"codex", "ops-2"}
	thread := MemberKey{"codex", "019a2b3c-0000"}
	alice := MemberKey{Person, "alice"}
	members := []MemberKey{reviewer, session, ops, ops2, thread, alice}
	stranger := MemberKey{"codex", "elsewhere"}
	for _, c := range []struct {
		body   string
		author MemberKey
		want   []MemberKey
	}{
		{"hello", alice, nil},
		{"@all standup in 5", alice, []MemberKey{reviewer, session, ops, ops2, thread}},
		{"@all from someone who isn't a member", stranger, members},
		{"@all/x reaches none", alice, nil},
		{"@claude-code look", alice, []MemberKey{reviewer, session}},
		{"@claude-code look, from one of them", reviewer, []MemberKey{session}},
		// A member that the room has takes the mention alone.
		{"@codex/ops can you check?", alice, []MemberKey{ops}},
		// Else the members whose names start with it.
		{"@codex/op can you check?", alice, []MemberKey{ops, ops2}},
		{"@codex/019a joined without --name", alice, []MemberKey{thread}},
		{"@claude-code/95d3 too", alice, []MemberKey{session}},
		{"@human/alice and @codex/ops", reviewer, []MemberKey{ops, alice}},
		{"`@all` in code doesn't count", alice, nil},
		{"@nobody/x nor this", alice, nil},
		{"@codex/ops talks to itself", ops, nil},
	} {
		mentions := Mentions(c.body)
		var got []MemberKey
		for _, k := range members {
			if Reaches(c.author, mentions, k, members) {
				got = append(got, k)
			}
		}
		if !equalKeys(got, c.want) {
			t.Errorf("%q by %v reaches %v, want %v", c.body, c.author, got, c.want)
		}
		// With all, every message but the member's own is for it.
		for _, k := range members {
			if ForMember(c.author, mentions, k, members, true) != (k != c.author) {
				t.Errorf("%q by %v for %v with all = %v", c.body, c.author, k, !(k != c.author))
			}
			if ForMember(c.author, mentions, k, members, false) != Reaches(c.author, mentions, k, members) {
				t.Errorf("%q by %v for %v without all isn't Reaches", c.body, c.author, k)
			}
		}
	}
	for _, s := range []string{"all", "codex", "codex/ops", "all/x"} {
		m := ParseMention(s)
		if m.String() != s {
			t.Errorf("ParseMention(%q) = %+v", s, m)
		}
	}
}

func equalKeys(a, b []MemberKey) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRoomActor(t *testing.T) {
	a := RoomActor{Identity: Identity{Harness: "codex", Session: "ops", Node: "gpu"}, Member: true, Holder: "codex/019a2b3c@gpu"}
	if err := a.MayAct(); KindOf(err) != Forbidden || !strings.Contains(err.Error(), "codex/019a2b3c@gpu") {
		t.Errorf("MayAct = %v", err)
	}
	a.Holder, a.Carrier = "", "019a2b3c-0000"
	if a.MayAct() != nil || a.Key() != (MemberKey{"codex", "ops"}) {
		t.Errorf("a member's carrier may act: %v", a.MayAct())
	}
}

func TestParseMember(t *testing.T) {
	for in, want := range map[string]MemberKey{
		"codex/ops":                 {"codex", "ops"},
		"claude-code/95d3e5c1-1111": {"claude-code", "95d3e5c1-1111"},
		"claude-code/95d3e5c1":      {"claude-code", "95d3e5c1"},
		"human/alice":               {Person, "alice"},
	} {
		if got, err := ParseMember(in); err != nil || got != want || got.Full() != in {
			t.Errorf("ParseMember(%q) = %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "codex", "codex/", "/ops", "Codex/ops", "codex/ops/x", "codex/o p", "codex/ops@gpu", "@codex/ops"} {
		if _, err := ParseMember(in); KindOf(err) != Invalid {
			t.Errorf("ParseMember(%q) = %v, want an Invalid error", in, err)
		}
	}
}

func TestFindMember(t *testing.T) {
	members := []Member{
		{Harness: "codex", Name: "ops"},
		{Harness: "codex", Name: "ops-2"},
		{Harness: "claude-code", Name: "95d3e5c1-1111"},
		{Harness: "claude-code", Name: "95d3e5c1-2222"},
		{Harness: "claude-code", Name: "723b30e3-0000"},
	}
	for _, c := range []struct{ in, want string }{
		// A member exactly, though others start with it.
		{"codex/ops", "codex/ops"},
		// The one member of the harness that starts with it, as agora room
		// who shortens sessions.
		{"codex/ops-", "codex/ops-2"},
		{"claude-code/723b30e3", "claude-code/723b30e3-0000"},
		// None: as it is, for the server to refuse.
		{"codex/nope", "codex/nope"},
		{"antigravity/ops", "antigravity/ops"},
	} {
		got, err := FindMember("dev", members, MemberKey{Harness: strings.Split(c.in, "/")[0], Name: strings.Split(c.in, "/")[1]})
		if err != nil || got.Full() != c.want {
			t.Errorf("FindMember(%q) = %v, %v; want %s", c.in, got, err, c.want)
		}
	}
	_, err := FindMember("dev", members, MemberKey{Harness: "claude-code", Name: "95d3e5c1"})
	if KindOf(err) != Invalid || !strings.Contains(err.Error(), "claude-code/95d3e5c1-1111, claude-code/95d3e5c1-2222") {
		t.Errorf("FindMember of a start of several = %v", err)
	}
}

// A message of the server's is for the members that its mentions name
// exactly, with all or without.
func TestForMemberServer(t *testing.T) {
	lead, ops := MemberKey{"claude-code", "lead"}, MemberKey{"codex", "ops"}
	members := []MemberKey{lead, ops}
	server := MemberKey{Agora, KindDelivery}
	for _, c := range []struct {
		mentions []Mention
		k        MemberKey
		all      bool
		want     bool
	}{
		{[]Mention{{"claude-code", "lead"}}, lead, false, true},
		{[]Mention{{"claude-code", "lead"}}, lead, true, true},
		{[]Mention{{"claude-code", "lead"}}, ops, true, false},
		{nil, ops, true, false},
		{[]Mention{{"claude-code", ""}}, lead, false, false},
		{[]Mention{{All, ""}}, ops, true, false},
	} {
		if got := ForMember(server, c.mentions, c.k, members, c.all); got != c.want {
			t.Errorf("ForMember(%v, %s, all %v) = %v", c.mentions, c.k, c.all, got)
		}
	}
}

func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		" \n\t":                  "",
		"exit status 1":          "exit status 1",
		"  a\n\tb  \r\n c ":      "a b c",
		strings.Repeat("x", 500): strings.Repeat("x", 500),
		strings.Repeat("é", 501): strings.Repeat("é", 499) + "…",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEventBody(t *testing.T) {
	got := EventBody([]MemberKey{{Harness: "claude-code", Name: "lead"}, {Harness: "codex", Name: "ops"}}, "research", 14, "codex/gpt-b", "reply to #12",
		Opening("Two of the five citations in section 3 don't support the claim, and one is missing."))
	want := "@claude-code/lead @codex/ops board research: #14 by codex/gpt-b, reply to #12 · “Two of the five citations in section 3 don't support the claim, …”\n" +
		"agora show 14 --board research · if it needs an answer: agora reply 14 --board research"
	if got != want {
		t.Errorf("EventBody = %q\nwant %q", got, want)
	}
}

func TestRoomBindingJSON(t *testing.T) {
	var b RoomBinding
	if err := json.Unmarshal([]byte(`{}`), &b); err != nil || b.Board != nil {
		t.Errorf("{} = %+v, %v", b, err)
	}
	if err := json.Unmarshal([]byte(`{"board": ""}`), &b); err != nil || b.Board == nil || *b.Board != "" {
		t.Errorf(`{"board": ""} = %+v, %v`, b, err)
	}
	data, err := json.Marshal(Room{ID: "dev"})
	if err != nil || !strings.Contains(string(data), `"board":""`) {
		t.Errorf("<room> = %s, %v", data, err)
	}
}
