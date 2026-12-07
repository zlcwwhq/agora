package explore

import "testing"

// The marks of assignments say whose a post's work is, not what the
// exploration found: the map neither shows them nor lists them without
// effect.
func TestMapIgnoresAssignments(t *testing.T) {
	b := newBoard(t, "1 2/1 3 4/3").step(1, 3)
	before := posts(b.now()) + " " + tree(b.now())
	b.mark(2, "assignee:codex/ops", "due:2026-12-24T18:00:00+01:00").mark(4, "assignee:@claude-code/lead").mark(1, "due:+2h")
	m := b.now()
	want(t, "marks without effect", idle(m), "")
	want(t, "the map", posts(m)+" "+tree(m), before)
}
