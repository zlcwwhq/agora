package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/zlcwwhq/agora/internal/post"
)

func TestMarkCommands(t *testing.T) {
	e := newEnv(t)
	e.serve(t)
	e.vars["CODEX_THREAD_ID"] = "019a2b3c-codex"
	e.vars["AGORA_MODEL"] = "gpt-5.5-codex"
	e.ok(t, "boards", "create", "proj")
	e.vars["AGORA_BOARD"] = "proj"
	e.ok(t, "post", "--title", "Plan", "-m", "a plan")
	for range 3 {
		e.ok(t, "reply", "1", "-m", "more")
	}
	for cmd, says := range map[string]string{
		"marks": "no marks", "steps": "no steps", "types": "no types: agora types set ID defines one", "stages": "no stages: agora stages set ID defines one",
	} {
		if out := e.ok(t, cmd); !strings.Contains(out, says) {
			t.Errorf("%s:\n%s", cmd, out)
		}
		var none []any
		if e.json(t, &none, cmd); none == nil || len(none) != 0 {
			t.Errorf("%s --json = %v", cmd, none)
		}
	}

	// Types and stages.
	var pit post.Type
	e.json(t, &pit, "types", "set", "pit", "--name", "Pits", "--color", "red", "--shape", "diamond", "--role", "warn", "--text", "Read first.")
	if pit.Board != "proj" || pit.ID != "pit" || pit.Name != "Pits" || pit.Color != "red" || pit.Shape != "diamond" || pit.Role != "warn" || pit.Text != "Read first." ||
		pit.Given.Author != "codex/019a2b3c@testbox" || pit.Given.Model != "gpt-5.5-codex" || pit.Given.ID == 0 || pit.Ended != nil {
		t.Errorf("types set = %+v", pit)
	}
	e.json(t, &pit, "types", "set", "pit", "--text", "", "--as", "human/alice")
	if pit.Name != "Pits" || pit.Text != "" || pit.Given.Author != "human/alice@testbox" {
		t.Errorf("types set --text '' = %+v", pit)
	}
	if out := e.ok(t, "types", "set", "gain"); !strings.Contains(out, "set the type gain: gain · gray circle") {
		t.Errorf("types set:\n%s", out)
	}
	if out := e.ok(t, "stages", "set", "mem", "--name", "Memory clocks?", "--text", "Too little."); !strings.Contains(out, "set the stage mem: Memory clocks? — Too little.") {
		t.Errorf("stages set:\n%s", out)
	}

	// Marks.
	var m post.Marked
	e.json(t, &m, "mark", "#3", "succeed:#2", "stage:mem", "status:active")
	if m.ID != 3 || m.Thread != 1 || len(m.Marks) != 3 || m.Marks[0].Mark != "succeed:#2" || m.Marks[0].To == nil || *m.Marks[0].To != 2 || m.Marks[1].Word != "mem" {
		t.Errorf("mark = %+v", m)
	}
	out := e.ok(t, "mark", "3", "cat:pit", "--title", "The counter lags", "--text", "By up to 100 ms (#2).")
	if !strings.Contains(out, "marked #3 cat:pit  http") || !strings.Contains(out, "mark: succeed:#2\nmark: stage:mem\nmark: status:active\nmark: cat:pit “The counter lags” — By up to 100 ms (#2).\n") {
		t.Errorf("mark:\n%s", out)
	}
	e.ok(t, "mark", "3", "cat:pit", "--title", "Another")
	e.ok(t, "mark", "4", "skip", "--text", "only a notice", "--as", "human/alice")
	out = e.ok(t, "mark", "3", "status", "stage:mem", "--undo", "--as", "human/alice")
	if !strings.Contains(out, "#3 no longer has status stage:mem  http") || strings.Contains(out, "status:active") {
		t.Errorf("mark --undo:\n%s", out)
	}
	out = e.ok(t, "marks")
	for _, want := range []string{
		"#3      succeed:#2\n        codex/019a2b3c@testbox · gpt-5.5-codex · 20",
		"#3      cat:pit “The counter lags” — By up to 100 ms (#2).\n",
		"#4      skip — only a notice\n        human/alice@testbox · ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("marks lacks %q:\n%s", want, out)
		}
	}
	if out := e.ok(t, "marks", "4"); strings.Contains(out, "#3") || !strings.Contains(out, "skip") {
		t.Errorf("marks 4:\n%s", out)
	}
	if out := e.ok(t, "marks", "--all"); !strings.Contains(out, "#3      status:active\n") || !strings.Contains(out, " · ended by human/alice@testbox · ") {
		t.Errorf("marks --all:\n%s", out)
	}
	var ms []post.Mark
	if e.json(t, &ms, "marks", "3", "--all"); len(ms) != 5 || ms[1].Ended == nil || ms[1].Ended.Author != "human/alice@testbox" || ms[3].Refs[0] != 2 {
		t.Errorf("marks 3 --all = %+v", ms)
	}
	if out := e.ok(t, "types"); !strings.Contains(out, "pit     Pits · red diamond · warn · 2 marks\n") || !strings.Contains(out, "gain    gain · gray circle · 0 marks\n") {
		t.Errorf("types:\n%s", out)
	}
	if out := e.ok(t, "types", "--all"); !strings.Contains(out, " — Read first.\n") || strings.Count(out, "pit ") != 2 {
		t.Errorf("types --all:\n%s", out)
	}
	if out := e.ok(t, "stages"); !strings.Contains(out, "mem     Memory clocks? · 0 marks — Too little.\n") {
		t.Errorf("stages:\n%s", out)
	}

	// Steps.
	if out := e.ok(t, "step", "2"); !strings.Contains(out, "#2 has no step") {
		t.Errorf("step 2:\n%s", out)
	}
	var st post.Stepped
	e.json(t, &st, "step", "2", "--title", "Can it be set?", "--text", "Yes (#3).")
	if st.ID != 2 || st.Thread != 1 || st.Step == nil || st.Step.Title != "Can it be set?" || !slices.Equal(st.Step.Refs, []int64{3}) {
		t.Errorf("step = %+v", st)
	}
	if out := e.ok(t, "step", "2"); !strings.Contains(out, "#2      Can it be set? — Yes (#3).\n") {
		t.Errorf("step 2:\n%s", out)
	}
	if out := e.ok(t, "step", "2", "--text", ""); !strings.Contains(out, "#2      Can it be set?\n") {
		t.Errorf("step 2 --text '':\n%s", out)
	}
	if out := e.ok(t, "steps"); strings.Count(out, "#2") != 1 || !strings.Contains(out, "Can it be set?\n") {
		t.Errorf("steps:\n%s", out)
	}
	if out := e.ok(t, "steps", "--all"); strings.Count(out, "#2") != 2 {
		t.Errorf("steps --all:\n%s", out)
	}

	// show prints them, with the post.
	out = e.ok(t, "show", "1", "--full-thread")
	if !strings.Contains(out, "step: Can it be set?\n") || !strings.Contains(out, "mark: succeed:#2\nmark: cat:pit “The counter lags” — By up to 100 ms (#2).\nmark: cat:pit “Another”\n") ||
		!strings.Contains(out, "mark: skip — only a notice\n") {
		t.Errorf("show:\n%s", out)
	}
	var show post.Show
	if e.json(t, &show, "show", "1", "--full-thread"); len(show.Posts[2].Marks) != 3 || show.Posts[1].Step == nil || show.Posts[0].Step != nil || show.Posts[0].Marks == nil {
		t.Errorf("show --json = %+v", show)
	}
	if out := e.ok(t, "step", "2", "--clear"); !strings.Contains(out, "#2 has no step") {
		t.Errorf("step --clear:\n%s", out)
	}
	e.json(t, &st, "step", "2", "--clear")
	if st.Step != nil {
		t.Errorf("step --clear again = %+v", st)
	}

	if out := e.ok(t, "types", "remove", "gain"); !strings.Contains(out, "removed the type gain") {
		t.Errorf("types remove:\n%s", out)
	}
	var stage post.Stage
	if e.json(t, &stage, "stages", "remove", "mem"); stage.ID != "mem" || stage.Ended == nil {
		t.Errorf("stages remove = %+v", stage)
	}

	long := strings.Repeat("x", 281)
	for _, c := range []struct {
		code int
		err  string
		args []string
	}{
		{1, "several marks", []string{"mark", "3", "cat:pit", "--undo"}},
		{1, "no post #9", []string{"mark", "9", "skip"}},
		{1, "no post #9", []string{"mark", "3", "informs:#9"}},
		{1, "earlier post", []string{"mark", "3", "succeed:#4"}},
		{1, "earlier post", []string{"mark", "3", "part:#3"}},
		{1, "another post", []string{"mark", "3", "reviews:#3"}},
		{1, "no type", []string{"mark", "3", "cat:gain"}},
		{1, "no stage", []string{"mark", "3", "stage:mem"}},
		{1, "more than 40", []string{"mark", "3", "cat:pit", "--title", long[:41]}},
		{1, "more than 280", []string{"mark", "3", "cat:pit", "--text", long}},
		{1, "no post #9", []string{"marks", "9"}},
		{1, "no post #9", []string{"step", "9"}},
		{1, "no post #9", []string{"step", "9", "--title", "x"}},
		{1, "no post #9", []string{"step", "9", "--clear"}},
		{1, "needs a title", []string{"step", "4", "--text", "x"}},
		{1, "title is empty", []string{"step", "4", "--title", ""}},
		{1, "more than 40", []string{"step", "4", "--title", long[:41]}},
		{1, "2 marks have it", []string{"types", "remove", "pit"}},
		{1, "no type", []string{"types", "remove", "gain"}},
		{1, "no stage", []string{"stages", "remove", "mem"}},
		{1, "more than 40", []string{"types", "set", "pit", "--name", long[:41]}},
		{2, "usage", []string{"mark", "3"}},
		{2, "usage", []string{"mark"}},
		{2, "invalid", []string{"mark", "x", "skip"}},
		{2, "invalid mark", []string{"mark", "3", "pit"}},
		{2, "invalid mark", []string{"mark", "3", "nope:#1"}},
		{2, "is a post", []string{"mark", "3", "succeed:pit"}},
		{2, "needs a value", []string{"mark", "3", "status"}},
		{2, "a status is", []string{"mark", "3", "status:open"}},
		{2, "skip has no value", []string{"mark", "3", "skip:#1"}},
		{2, "invalid type", []string{"mark", "3", "cat:#1"}},
		{2, "at most one part", []string{"mark", "3", "part:#1", "part:#2"}},
		{2, "has a title", []string{"mark", "3", "succeed:#1", "--title", "x"}},
		{2, "has a title", []string{"mark", "3", "cat:pit", "skip", "--title", "x"}},
		{2, "has a title", []string{"mark", "3", "skip", "--title", "x"}},
		{2, "has a sentence", []string{"mark", "3", "succeed:#1", "--text", ""}},
		{2, "doesn't name a mark", []string{"mark", "3", "cat:pit", "--text", "x", "--undo"}},
		{2, "usage", []string{"marks", "1", "2"}},
		{2, "invalid", []string{"marks", "x"}},
		{2, "can't be combined", []string{"step", "2", "--clear", "--title", "x"}},
		{2, "can't be combined", []string{"step", "2", "--clear", "--text", ""}},
		{2, "usage", []string{"step"}},
		{2, "usage", []string{"steps", "2"}},
		{2, "usage", []string{"types", "set"}},
		{2, "usage", []string{"types", "pit"}},
		{2, "usage", []string{"types", "remove", "pit", "gain"}},
		{2, "invalid type", []string{"types", "set", "Pit"}},
		{2, "invalid type", []string{"types", "remove", "1"}},
		{2, "invalid color", []string{"types", "set", "new", "--color", "blue"}},
		{2, "invalid shape", []string{"types", "set", "new", "--shape", ""}},
		{2, "invalid role", []string{"types", "set", "new", "--role", "bad"}},
		{2, "--name is for", []string{"types", "--name", "x"}},
		{2, "--color is for", []string{"types", "remove", "pit", "--color", "red"}},
		{2, "--all is for", []string{"types", "set", "pit", "--all"}},
		{2, "--all is for", []string{"stages", "remove", "mem", "--all"}},
		{2, "not defined", []string{"stages", "set", "mem", "--color", "red"}},
		{2, "invalid stage", []string{"stages", "set", "A"}},
		{2, "usage", []string{"stages", "mem"}},
		{2, "--text is for", []string{"stages", "--text", "x"}},
	} {
		for _, args := range [][]string{c.args, append(slices.Clone(c.args), "--json")} {
			r := e.run(args...)
			if r.code != c.code || !strings.Contains(r.err, c.err) || r.out != "" {
				t.Errorf("agora %q: status %d, want %d with %q: %s%s", args, r.code, c.code, c.err, r.err, r.out)
			}
		}
	}
	// Without an identity, they only read.
	delete(e.vars, "CODEX_THREAD_ID")
	for _, args := range [][]string{{"mark", "3", "skip"}, {"step", "3", "--title", "x"}, {"step", "3", "--clear"}, {"types", "set", "a"}, {"types", "remove", "pit"}, {"stages", "set", "a"}, {"stages", "remove", "a"}} {
		if r := e.run(args...); r.code != 1 || !strings.Contains(r.err, "no identity") {
			t.Errorf("agora %q without an identity: %+v", args, r)
		}
	}
	for _, args := range [][]string{{"marks"}, {"marks", "3"}, {"step", "3"}, {"steps"}, {"types"}, {"stages"}} {
		e.ok(t, args...)
	}
}
