package post

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var cet = time.FixedZone("CET", 3600)

func TestParseAssignmentMarks(t *testing.T) {
	for _, c := range []struct {
		in   string
		want MarkArg
		out  string
	}{
		{"assignee:codex/ops", MarkArg{KeyAssignee, 0, "codex/ops", true}, "assignee:codex/ops"},
		{"assignee:@codex/019a", MarkArg{KeyAssignee, 0, "codex/019a", true}, "assignee:codex/019a"},
		{"assignee:claude-code/1a2b.haiku-a", MarkArg{KeyAssignee, 0, "claude-code/1a2b.haiku-a", true}, "assignee:claude-code/1a2b.haiku-a"},
		{"due:2026-12-07T15:40:00+01:00", MarkArg{KeyDue, 0, "2026-12-07T15:40:00+01:00", true}, "due:2026-12-07T15:40:00+01:00"},
		{"due:+25m", MarkArg{KeyDue, 0, "+25m", true}, "due:+25m"},
	} {
		got, err := ParseMark(c.in, false)
		if err != nil || got != c.want || got.String() != c.out {
			t.Errorf("ParseMark(%q) = %+v (%s), %v", c.in, got, got, err)
		}
	}
	for _, c := range []struct{ in, err string }{
		{"assignee", "want assignee:HARNESS/SESSION"}, {"due", "want due:TIME"},
		{"assignee:codex", "never a harness alone"}, {"assignee:@codex", "never a harness alone"},
		{"assignee:codex/", "invalid assignee"}, {"assignee:codex/ops.", "invalid assignee"}, {"assignee:@@codex/ops", "invalid assignee"},
		{"assignee:Codex/ops", "invalid assignee"}, {"assignee:codex/ops/x", "invalid assignee"}, {"assignee:#13", "invalid assignee"},
		{"due:tomorrow", "want an RFC 3339 time"}, {"due:+", "+DURATION"}, {"due:+5", "+DURATION"}, {"due:-5m", "RFC 3339"},
		{"due:2026-12-07", "RFC 3339"}, {"due:2026-12-07 15:40", "RFC 3339"},
	} {
		if _, err := ParseMark(c.in, false); KindOf(err) != Invalid || !strings.Contains(err.Error(), c.err) {
			t.Errorf("ParseMark(%q) = %v, want %q", c.in, err, c.err)
		}
	}
	// A post has one due, and any number of assignees.
	if _, err := (MarkRequest{Marks: []string{"due:+1h", "due:+2h"}}).Parse(); KindOf(err) != Invalid {
		t.Errorf("two dues = %v", err)
	}
	if args, err := (MarkRequest{Marks: []string{"assignee:codex/ops", "assignee:codex/gpt-b", "due:+1h"}}).Parse(); err != nil || len(args) != 3 {
		t.Errorf("assignees = %v, %v", args, err)
	}
	if !KeySingle(KeyDue) || KeySingle(KeyAssignee) || KeyTakesPost(KeyDue) || KeyTakesPost(KeyAssignee) {
		t.Error("KeySingle or KeyTakesPost of assignee and due")
	}
}

func TestDueTime(t *testing.T) {
	now := time.Date(2026, 12, 7, 15, 15, 30, 500, cet)
	for in, want := range map[string]string{
		"+25m":                        "2026-12-07T15:40:30+01:00",
		"+2h":                         "2026-12-07T17:15:30+01:00",
		"+1d":                         "2026-12-08T15:15:30+01:00",
		"+0s":                         "2026-12-07T15:15:30+01:00",
		"2026-12-07T14:40:00Z":        "2026-12-07T15:40:00+01:00",
		"2026-12-07T15:40:00.9+01:00": "2026-12-07T15:40:00+01:00",
		"2020-01-01T00:00:00+01:00":   "2020-01-01T00:00:00+01:00",
	} {
		if got, err := DueTime(in, now); err != nil || got != want {
			t.Errorf("DueTime(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
}

func TestClock(t *testing.T) {
	now := time.Date(2026, 12, 7, 23, 30, 0, 0, cet)
	for in, want := range map[string]string{
		"2026-12-07T15:40:00+01:00": "15:40",
		"2026-12-06T15:40:00+01:00": "2026-12-06 15:40",
		// The day is the time's own offset's, the server's.
		"2026-12-08T00:10:00+02:00": "00:10",
		"2026-12-08T00:10:00+01:00": "2026-12-08 00:10",
		"nonsense":                  "nonsense",
	} {
		if got := Clock(in, now); got != want {
			t.Errorf("Clock(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAssigneeLines(t *testing.T) {
	now := time.Date(2026, 12, 7, 16, 0, 0, 0, cet)
	at := func(s string) *string { return &s }
	as := []Assignee{
		{Assignee: "codex/ops", Replies: []int64{9, 11}, Replied: at("2026-12-07T15:31:02+01:00"), Active: at("2026-12-07T15:31:02+01:00"), Activity: ActivityPost},
		{Assignee: "codex/gpt-b", Replies: []int64{}, Active: at("2026-12-06T14:02:40+01:00"), Activity: ActivityMessage},
		{Assignee: "codex/typo", Replies: []int64{}},
	}
	want := "assignees: codex/ops replied #11 at 15:31, active 15:31; codex/gpt-b no reply, active 2026-12-06 14:02; codex/typo no reply, inactive"
	if got := AssigneesLine(as, now); got != want {
		t.Errorf("AssigneesLine = %q\nwant %q", got, want)
	}
	if got := AssigneesLine(nil, now); got != "no assignees" {
		t.Errorf("AssigneesLine of none = %q", got)
	}
}

func TestOverdueBody(t *testing.T) {
	got := OverdueBody([]MemberKey{{Harness: "codex", Name: "ops"}, {Harness: "claude-code", Name: "lead"}}, "research", 7, "claude-code/lead",
		"overdue since 15:40", Opening("Audit the citations of section 3"), "assignees: codex/ops replied #9 at 15:31, active 15:31; codex/gpt-b no reply, active 14:02")
	want := "@codex/ops @claude-code/lead board research: #7 by claude-code/lead, overdue since 15:40 · “Audit the citations of section 3”\n" +
		"assignees: codex/ops replied #9 at 15:31, active 15:31; codex/gpt-b no reply, active 14:02\n" +
		"agora status 7 --board research · if it needs an answer: agora reply 7 --board research"
	if got != want {
		t.Errorf("OverdueBody = %q\nwant %q", got, want)
	}
}

func TestStatusRequest(t *testing.T) {
	r, err := StatusRequest{Assignee: "@codex/ops", All: true}.Check()
	if err != nil || r.Assignee != "codex/ops" || !r.All {
		t.Errorf("Check = %+v, %v", r, err)
	}
	for _, bad := range []StatusRequest{{Assignee: "codex"}, {Assignee: "codex/ops", Mine: true}, {Post: -1}} {
		if _, err := bad.Check(); KindOf(err) != Invalid {
			t.Errorf("Check(%+v) = %v", bad, err)
		}
	}
}

// <status>'s shape, as api/cli.md writes it.
func TestStatusJSON(t *testing.T) {
	data, err := json.Marshal(Status{ID: 7, Assignees: []Assignee{{Assignee: "codex/ops", Replies: []int64{}}}, Reviews: []Review{{Post: 12, On: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"id":7`, `"thread":0`, `"title":""`, `"opening":""`, `"author":""`, `"state":""`, `"due":null`,
		`"thread_state":""`, `"version":0`, `"edited":null`, `"assignee":"codex/ops"`, `"given":{`, `"replies":[]`, `"replied":null`,
		`"active":null`, `"activity":""`, `"reviews":[{"post":12,"author":"","created":"","on":2}]`, `"votes":{"up":0,"down":0,"earlier":0}`} {
		if !strings.Contains(string(data), field) {
			t.Errorf("<status> lacks %s: %s", field, data)
		}
	}
}
