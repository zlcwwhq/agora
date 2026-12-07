package post

import (
	"slices"
	"testing"
)

func TestParseRoster(t *testing.T) {
	ks, err := ParseRoster([]string{"codex/gpt-a", "claude-code/rev"})
	if err != nil || !slices.Equal(ks, []MemberKey{{"codex", "gpt-a"}, {"claude-code", "rev"}}) {
		t.Errorf("ParseRoster = %v, %v", ks, err)
	}
	for _, bad := range [][]string{{""}, {"codex"}, {"codex/"}, {"/x"}, {"Codex/x"}, {"codex/X"}, {"all/x"}, {"agora/x"}, {"codex/x/y"}, {"codex/x", "codex/x"}} {
		if _, err := ParseRoster(bad); KindOf(err) != Invalid {
			t.Errorf("ParseRoster(%q) = %v, want Invalid", bad, err)
		}
	}
	if ks, err := ParseRoster(nil); err != nil || len(ks) != 0 {
		t.Errorf("ParseRoster(nil) = %v, %v", ks, err)
	}
}

// A member is ready when it is joined, present, deliverable or untested,
// top-level, and not claimed by another session.
func TestCheckJudge(t *testing.T) {
	refused := &Failure{Error: "refused", Since: "2026-12-07T14:05:00+01:00"}
	clock := func(s string) string { return s[11:16] }
	for _, c := range []struct {
		name             string
		check            Check
		harness, session string
		top, ready       bool
		problems         []string
	}{
		{"ready", Check{Member: "codex/a", Joined: true, Present: true, Delivery: CheckDelivered}, "codex", "019a", true, true, nil},
		{"untested", Check{Member: "codex/a", Joined: true, Present: true, Delivery: CheckUntested, Claimed: ClaimedCarrier}, "codex", "019a", true, true, nil},
		{"not joined", Check{Member: "codex/a"}, "", "", true, false, []string{"not joined"}},
		{"away", Check{Member: "codex/a", Joined: true, Delivery: CheckDelivered}, "codex", "019a", true, false, []string{"away"}},
		{"subagent", Check{Member: "claude-code/x", Joined: true, Present: true, Delivery: CheckUntested}, "claude-code", "95d3.haiku-a", false, false,
			[]string{"a Claude Code subagent, which room messages can't wake"}},
		{"a codex session with a dot", Check{Member: "codex/x", Joined: true, Present: true, Delivery: CheckUntested}, "codex", "95d3.haiku-a", true, true, nil},
		{"refused probe", Check{Member: "codex/b", Joined: true, Present: true, Delivery: CheckUndeliverable, Failure: refused}, "codex", "019b", false, false,
			[]string{"undeliverable since 14:05: refused", "its harness refused the probe, as for a sub-agent's thread"}},
		{"claimed by another", Check{Member: "codex/a", Joined: true, Present: true, Delivery: CheckDelivered, Claimed: ClaimedOther}, "codex", "019a", true, false,
			[]string{"another session claimed its name on the board"}},
	} {
		c.check.Judge(c.harness, c.session)
		if c.check.TopLevel != c.top || c.check.Ready != c.ready || !slices.Equal(c.check.Problems(clock), c.problems) {
			t.Errorf("%s: top-level %v, ready %v, problems %q", c.name, c.check.TopLevel, c.check.Ready, c.check.Problems(clock))
		}
	}
}
