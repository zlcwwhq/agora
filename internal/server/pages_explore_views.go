package server

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zlcwwhq/agora/internal/post"
)

// listsView is the value of the parameter view with which the map is in
// lists also where it could be drawn.
const listsView = "lists"

// mapView is the data of /b/BOARD/explore.
type mapView struct {
	base
	// Defs are what the board defines, for the form that marks.
	Defs defs
	// Lists, Q, and Back are the parameters view, q, and at, and Change says
	// whether there are forms that change the map: those of now alone.
	Lists  bool
	Q      string
	Back   *postLine
	Change bool
	// Choices are the board's types, with whether the parameter type has
	// them.
	Choices []typeChoice
	// Empty says that the board has no step.
	Empty   bool
	First   []findingView
	Now     *stepLink
	Waiting []findingView
	// Found are what has the words of Q, if it is set.
	Found       bool
	FoundSteps  []stepLink
	FoundThings []findingView
	Stages      []mapStageView
	Unplaced    []postLine
	Skipped     []postLine
	Idle        []markLine
	Made        []madeView
	// Draw is what the script draws, nil for a map in lists alone.
	Draw *drawView
}

// typeView is a type as the map shows it.
type typeView struct{ ID, Name, Color, Shape string }

// typeChoice is a type that the map can show the findings of alone.
type typeChoice struct {
	typeView
	On bool
}

// stepLink is a step that the map links to.
type stepLink struct {
	ID    int64
	Title string
}

// postLine is a post in a list of the map. Text is why it is left out.
type postLine struct {
	ID, Thread int64
	Heading    string
	Text       []post.RefPiece
}

// markLine is a mark in a list of the map.
type markLine struct {
	Post, Thread int64
	markView
}

// madeView is a change that the map can take back.
type madeView struct {
	ID            int64
	Counts, Given string
}

// findingView is a finding of the map. Step is the one that it is of, nil
// for one of none, or in a step's own list.
type findingView struct {
	// Page is the page that it is on, for what its template asks of it.
	Page *mapView
	typeView
	Post, Thread int64
	Title        string
	Text         []post.RefPiece
	Step         *stepLink
	Given        string
}

// mapStageView is a stage of the main line, or one that forks off another.
type mapStageView struct {
	// Page is the page that it is on, for what its template asks of it.
	Page     *mapView
	ID, Name string
	Pending  bool
	Text     []post.RefPiece
	Counts   []typeCount
	Steps    int
	// Way are the way's steps, and Beginnings those off it.
	Way, Beginnings []*mapStepView
	// At is, for a fork, the step that it goes on from, and Forks are the
	// stages that fork off it.
	At    *stepLink
	Forks []mapStageView
}

// typeCount is how many findings of a type a stage has.
type typeCount struct {
	typeView
	N int
}

// mapStepView is a step of the map.
type mapStepView struct {
	// Page is the page that it is on, for what its template asks of it.
	Page           *mapView
	ID, Thread     int64
	Title          string
	Named, Pending bool
	IsNow          bool
	Types          []typeView
	Text           []post.RefPiece
	Words          []wordView
	Findings       []findingView
	Origins, Leads []linkView
	Relations      []relationView
	Posts          []mapPostView
	// Below are the steps that hang on it and aren't on the way.
	Below []*mapStepView
}

// wordView is what the map says of a step in words.
type wordView struct {
	Phrase string
	Steps  []stepLink
	Post   int64
}

// linkView is a step that another goes on from, or leads to.
type linkView struct {
	stepLink
	Post int64
}

// relationView is a relation of a step, with the step that it is to, or, if
// Back is set, that it is from.
type relationView struct {
	Key      string
	Post, To int64
	Step     stepLink
	Back     bool
}

// mapPostView is a post of a step, and its step and its marks.
type mapPostView struct {
	ID, Thread int64
	Heading    string
	Who        who
	Created    stamp
	Step       *stepView
	Marks      []markView
}

// mapper fills a mapView.
type mapper struct {
	p     *pages
	v     *mapView
	m     post.Map
	x     post.Exploration
	has   func(int64) bool
	steps map[int64]post.MapStep
	posts map[int64]post.ExploredPost
	types map[string]typeView
	// marks and titles are what posts have, by post, and found the findings
	// that the page shows, by the step that they are of, or 0.
	marks  map[int64][]post.Mark
	titles map[int64]*post.Step
	found  map[int64][]post.Finding
	// all are all of found, in their order.
	all []post.Finding
	// below are the steps that hang on each and aren't on the way, leads
	// those that go on from it, and back the relations to it.
	below map[int64][]int64
	leads map[int64][]linkView
	back  map[int64][]relationView
	on    []string
}

func newMapper(p *pages, v *mapView, m post.Map, x post.Exploration, types []string, findings []post.Finding) *mapper {
	g := &mapper{
		p: p, v: v, m: m, x: x, has: x.Has(), on: types, all: findings,
		steps: map[int64]post.MapStep{}, posts: map[int64]post.ExploredPost{}, types: map[string]typeView{},
		marks: map[int64][]post.Mark{}, titles: map[int64]*post.Step{}, found: map[int64][]post.Finding{},
		below: map[int64][]int64{}, leads: map[int64][]linkView{}, back: map[int64][]relationView{},
	}
	for _, s := range m.Steps {
		g.steps[s.ID] = s
		if s.On != nil && !s.Way {
			g.below[*s.On] = append(g.below[*s.On], s.ID)
		}
		for _, o := range s.Origins {
			g.leads[o.Step] = append(g.leads[o.Step], linkView{stepLink{s.ID, s.Title}, o.Post})
		}
		for _, r := range s.Relations {
			g.back[r.Step] = append(g.back[r.Step], relationView{r.Key, r.Post, r.To, stepLink{s.ID, s.Title}, true})
		}
	}
	for _, q := range x.Posts {
		g.posts[q.ID] = q
	}
	for _, t := range m.Types {
		g.types[t.ID] = typeView{t.ID, t.Name, t.Color, t.Shape}
	}
	for _, k := range x.Marks {
		if m.At != nil && k.To != nil && *k.To > *m.At || post.KeyOfWork(k.Key) {
			continue
		}
		k.Refs = post.RefsIn(k.Text, k.Post, g.has)
		g.marks[k.Post] = append(g.marks[k.Post], k)
	}
	for _, s := range x.Steps {
		s.Refs = post.RefsIn(s.Text, s.Post, g.has)
		g.titles[s.Post] = &s
	}
	for _, f := range findings {
		var step int64
		if f.Step != nil {
			step = *f.Step
		}
		g.found[step] = append(g.found[step], f)
	}
	return g
}

// fill fills the page.
func (g *mapper) fill() {
	v := g.v
	for _, t := range g.m.Types {
		v.Choices = append(v.Choices, typeChoice{g.types[t.ID], slices.Contains(g.on, t.ID)})
	}
	if g.m.At != nil {
		v.Back = g.line(*g.m.At)
	}
	if v.Empty = len(g.m.Steps) == 0; v.Empty {
		return
	}
	roles := map[string]string{}
	for _, t := range g.m.Types {
		roles[t.ID] = t.Role
	}
	for _, f := range g.all {
		switch roles[f.Type] {
		case "warn":
			v.First = append(v.First, g.finding(f, true))
		case "wait":
			v.Waiting = append(v.Waiting, g.finding(f, true))
		}
	}
	if g.m.Now != nil {
		l := g.link(*g.m.Now)
		v.Now = &l
	}
	g.search()
	for _, s := range g.m.Stages {
		if s.Main {
			v.Stages = append(v.Stages, g.stage(s))
		}
	}
	for _, u := range g.m.Unplaced {
		v.Unplaced = append(v.Unplaced, postLine{ID: u.ID, Thread: u.Thread, Heading: u.Heading})
	}
	for _, s := range g.m.Skipped {
		v.Skipped = append(v.Skipped, postLine{s.ID, s.Thread, s.Heading, post.SplitRefs(s.Text, post.RefsIn(s.Text, s.ID, g.has))})
	}
	for _, k := range g.m.Idle {
		v.Idle = append(v.Idle, markLine{k.Post, g.posts[k.Post].Thread, g.p.markViews([]post.Mark{k}, v.Defs)[0]})
	}
}

// line is a post as a list shows it.
func (g *mapper) line(id int64) *postLine {
	return &postLine{ID: id, Thread: g.posts[id].Thread, Heading: g.posts[id].Heading}
}

// link links to a step.
func (g *mapper) link(id int64) stepLink { return stepLink{id, g.steps[id].Title} }

// search finds what has the words that the page was asked for.
func (g *mapper) search() {
	words := strings.Fields(strings.ToLower(g.v.Q))
	if len(words) == 0 {
		return
	}
	g.v.Found = true
	has := func(text ...string) bool {
		all := strings.ToLower(strings.Join(text, "\n"))
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(all, w) })
	}
	for _, s := range g.m.Steps {
		if has(s.Title, s.Text) {
			g.v.FoundSteps = append(g.v.FoundSteps, g.link(s.ID))
		}
		for _, f := range g.found[s.ID] {
			if has(f.Name, f.Text) {
				g.v.FoundThings = append(g.v.FoundThings, g.finding(f, true))
			}
		}
	}
	for _, f := range g.found[0] {
		if has(f.Name, f.Text) {
			g.v.FoundThings = append(g.v.FoundThings, g.finding(f, true))
		}
	}
}

// finding is a finding, with its step if of is true.
func (g *mapper) finding(f post.Finding, of bool) findingView {
	v := findingView{Page: g.v, typeView: g.types[f.Type], Post: f.Post, Thread: f.Thread, Title: f.Name, Text: post.SplitRefs(f.Text, f.Refs), Given: g.p.given("Given", f.Given)}
	if of && f.Step != nil {
		l := g.link(*f.Step)
		v.Step = &l
	}
	return v
}

// stage is a stage, with its steps.
func (g *mapper) stage(s post.MapStage) mapStageView {
	v := mapStageView{Page: g.v, ID: s.ID, Name: s.Name, Pending: s.Pending, Steps: s.Steps}
	if !s.Main {
		at := g.link(s.From.Step)
		v.At = &at
	}
	if v.Name == "" {
		v.Name = s.ID
	}
	if v.Name == "" {
		v.Name = "Without a stage"
	}
	v.Text = post.SplitRefs(s.Text, post.RefsIn(s.Text, 0, g.has))
	counts := map[string]int{}
	for _, f := range g.all {
		if f.Stage != nil && *f.Stage == s.ID {
			counts[f.Type]++
		}
	}
	for _, t := range g.m.Types {
		if n := counts[t.ID]; n > 0 {
			v.Counts = append(v.Counts, typeCount{g.types[t.ID], n})
		}
	}
	for _, id := range s.Way {
		v.Way = append(v.Way, g.step(id))
	}
	for _, id := range s.Beginnings {
		v.Beginnings = append(v.Beginnings, g.step(id))
	}
	for _, f := range g.m.Stages {
		if !f.Main && f.From.Stage == s.ID {
			v.Forks = append(v.Forks, g.stage(f))
		}
	}
	return v
}

// step is a step of the map, with what hangs on it off the way.
func (g *mapper) step(id int64) *mapStepView {
	s := g.steps[id]
	v := &mapStepView{Page: g.v, ID: s.ID, Thread: s.Thread, Title: s.Title, Named: s.Named, Pending: s.Pending, Text: post.SplitRefs(s.Text, s.Refs)}
	for _, t := range s.Types {
		v.Types = append(v.Types, g.types[t])
	}
	for _, f := range g.found[id] {
		v.Findings = append(v.Findings, g.finding(f, false))
	}
	for _, w := range s.Words {
		v.Words = append(v.Words, g.word(w))
		v.IsNow = v.IsNow || w.Kind == post.WordNow
	}
	for _, o := range s.Origins {
		v.Origins = append(v.Origins, linkView{g.link(o.Step), o.Post})
	}
	v.Leads, v.Relations = g.leads[id], g.back[id]
	for _, r := range s.Relations {
		v.Relations = append(v.Relations, relationView{r.Key, r.Post, r.To, g.link(r.Step), false})
	}
	for _, q := range s.Posts {
		v.Posts = append(v.Posts, g.post(q))
	}
	for _, n := range g.below[id] {
		v.Below = append(v.Below, g.step(n))
	}
	return v
}

// word is what the map says of a step.
func (g *mapper) word(w post.MapWord) wordView {
	v := wordView{Phrase: phrase(w)}
	for _, s := range w.Steps {
		v.Steps = append(v.Steps, g.link(s))
	}
	if w.Post != nil {
		v.Post = *w.Post
	}
	return v
}

// phrase is what the page says for a word, before the steps that it names.
func phrase(w post.MapWord) string {
	if w.Kind == post.WordAnew && len(w.Steps) > 0 {
		return w.Phrase() + ", and informs"
	}
	return w.Phrase()
}

// post is a post of a step.
func (g *mapper) post(id int64) mapPostView {
	q := g.posts[id]
	v := mapPostView{ID: id, Thread: q.Thread, Heading: q.Heading, Who: parseWho(q.Author), Created: g.p.stamp(q.Created)}
	v.Marks = g.p.markViews(g.marks[id], g.v.Defs)
	v.Step = g.p.stepView(g.titles[id])
	return v
}

// Plural says how many steps the stage has.
func (v mapStageView) Plural() string {
	if v.Steps == 1 {
		return "1 step"
	}
	return fmt.Sprintf("%d steps", v.Steps)
}
