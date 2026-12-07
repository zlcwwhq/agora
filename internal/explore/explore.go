// Package explore works out a board's map, as api/explore.md says, from its
// posts, and its marks, steps, types, and stages. What it gives depends on
// these alone.
package explore

import (
	"cmp"
	"slices"

	"github.com/zlcwwhq/agora/internal/post"
)

// Map returns the map that follows from x, at post at, or now if at is 0.
func Map(x post.Exploration, at int64) (post.Map, error) {
	has := x.Has()
	if at != 0 && !has(at) {
		return post.Map{}, post.NoPost(x.Board, at)
	}
	g := newGraph(x, has, at)
	m := post.Map{Board: x.Board, Types: append([]post.Type{}, x.Types...)}
	if at != 0 {
		m.At = &at
	}
	m.Stages, m.Steps = g.mapStages(), g.mapSteps()
	if n := g.now; n != nil {
		m.Now = &n.id
	}
	g.findings(&m)
	g.others(&m)
	return m, nil
}

// step is a step of the map.
type step struct {
	// i is its place among the steps, which are in the order of their ids.
	i          int
	id, thread int64
	named      bool
	title      string
	posts      []int64
	stage      *stage
	status     string
	// origins are the steps that it goes on from, in their order, and from
	// all that it comes from.
	origins []*origin
	from    bits
	// rest are the origins that aren't said already. It hangs on one of
	// them, or on none, if that is nil, and candidates are those that it
	// could hang on, that one first.
	rest, candidates []*origin
	on               *step
	// next are the steps that have it as a remaining origin, and hang the
	// number of those that hang on it.
	next []*step
	hang int
	way  bool
	// uses are the steps that its posts but the first go on from, and
	// informs those that its posts inform.
	uses, informs []*step
	relations     []post.Relation
	words         []post.MapWord
}

// origin is a step that another goes on from, at a post.
type origin struct {
	*step
	post  int64
	shown string
}

// stage is a stage of the map. The stages make a tree: each but the first
// goes on from one that began before it, at a step of that one.
type stage struct {
	// i is its place among the stages, which are in the order that they
	// began in.
	i     int
	id    string
	steps []*step
	way   []*step
	// from is the stage that it goes on from, at the step at, by the origin
	// by of its way's first step, or by nothing if that is nil: then it goes
	// on from the stage that began before it, at that one's end. All three
	// are nil for the first stage.
	from *stage
	at   *step
	by   *origin
	// main is whether it is on the main line, and exit, for one on it but
	// the last, where its way ends: the step that the next one goes on from.
	main bool
	exit *step
}

// graph is the map while it is worked out.
type graph struct {
	x   post.Exploration
	has func(int64) bool
	// posts are those of the map.
	posts []post.ExploredPost
	// marks are those that count, by post, and titles the steps' titles.
	marks  map[int64][]post.Mark
	titles map[int64]post.Step
	steps  []*step
	// home is the step that a post is in.
	home map[int64]*step
	// by is the post of the succeed by which rule 4 placed a post, and kept
	// the step that a step's first post would be in without its title, if
	// the step goes on from that one.
	by       map[int64]int64
	kept     map[int64]*step
	unplaced []post.ExploredPost
	skipped  []post.ExploredPost
	stages   []*stage
	now      *step
	// last and lastOf are the last posts that each step and each stage has
	// now, if the map looks back.
	last   map[int64]int64
	lastOf map[string]int64
}

func newGraph(x post.Exploration, has func(int64) bool, at int64) *graph {
	g := &graph{x: x, has: has}
	g.place(at)
	if at != 0 {
		full := &graph{x: x, has: has}
		full.place(0)
		full.origins()
		full.assignStages()
		g.last, g.lastOf = map[int64]int64{}, map[string]int64{}
		for _, n := range full.steps {
			last := n.posts[len(n.posts)-1]
			g.last[n.id] = last
			g.lastOf[n.stage.id] = max(g.lastOf[n.stage.id], last)
		}
	}
	g.origins()
	g.assignStages()
	g.lines()
	g.ways()
	g.relate()
	g.show()
	return g
}

// value returns the post that is a mark's value, or 0.
func value(m post.Mark) int64 {
	if m.To == nil {
		return 0
	}
	return *m.To
}

// first returns the first mark of key that post p has, or nil.
func (g *graph) first(p int64, key string) *post.Mark {
	for i, m := range g.marks[p] {
		if m.Key == key {
			return &g.marks[p][i]
		}
	}
	return nil
}

// firstIn returns the step that the post of p's first mark of key whose post
// is in one is in, and that post, or nil.
func (g *graph) firstIn(p int64, key string) (*step, int64) {
	for _, m := range g.marks[p] {
		if m.Key == key && g.home[value(m)] != nil {
			return g.home[value(m)], value(m)
		}
	}
	return nil, 0
}

// place puts the posts up to at, or all if it is 0, into steps.
func (g *graph) place(at int64) {
	g.posts = slices.Clone(g.x.Posts)
	slices.SortFunc(g.posts, func(a, b post.ExploredPost) int { return cmp.Compare(a.ID, b.ID) })
	if at != 0 {
		g.posts = slices.DeleteFunc(g.posts, func(p post.ExploredPost) bool { return p.ID > at })
	}
	g.marks, g.titles = map[int64][]post.Mark{}, map[int64]post.Step{}
	here := make(map[int64]bool, len(g.posts))
	for _, p := range g.posts {
		here[p.ID] = true
	}
	for _, m := range g.x.Marks {
		// Assignments say whose a post's work is, not what the exploration
		// found: the map neither shows them nor lists them.
		if post.KeyOfWork(m.Key) {
			continue
		}
		if here[m.Post] && (m.To == nil || here[*m.To]) {
			g.marks[m.Post] = append(g.marks[m.Post], m)
		}
	}
	for _, s := range g.x.Steps {
		if here[s.Post] {
			g.titles[s.Post] = s
		}
	}
	g.home, g.by, g.kept = map[int64]*step{}, map[int64]int64{}, map[int64]*step{}
	thread := map[int64]*step{} // the step that a thread is at
	for _, p := range g.posts {
		if g.first(p.ID, post.KeySkip) != nil {
			g.skipped = append(g.skipped, p)
			continue
		}
		s, named := g.titles[p.ID]
		succeeds, _ := g.firstIn(p.ID, post.KeySucceed)
		part, _ := g.firstIn(p.ID, post.KeyPart)
		if named || (p.ID == p.Thread && succeeds != nil && part == nil) {
			n := &step{i: len(g.steps), id: p.ID, thread: p.Thread, named: named, title: p.Heading, posts: []int64{p.ID}}
			if named {
				n.title = s.Title
				if succeeds == nil && g.first(p.ID, post.KeyStage) == nil {
					if in := g.without(p, part, thread); in != nil {
						g.kept[p.ID] = in
						n.origins = []*origin{{step: in, post: in.posts[len(in.posts)-1]}}
					}
				}
			}
			g.steps = append(g.steps, n)
			g.home[p.ID], thread[p.Thread] = n, n
			continue
		}
		n := g.without(p, part, thread)
		if n == nil {
			g.unplaced = append(g.unplaced, p)
			continue
		}
		n.posts = append(n.posts, p.ID)
		g.home[p.ID] = n
		if thread[p.Thread] == nil {
			thread[p.Thread] = n
		}
	}
}

// without returns the step that rule 4 puts a post in, which is what its
// post is in without a step's title, or nil. part is the one that its part's
// post is in, or nil.
func (g *graph) without(p post.ExploredPost, part *step, thread map[int64]*step) *step {
	if part != nil {
		return part
	}
	if n := thread[p.Thread]; n != nil {
		return n
	}
	n, by := g.firstIn(p.ID, post.KeySucceed)
	if n != nil {
		g.by[p.ID] = by
	}
	return n
}

// origins works out what the steps go on from, and which of that is said
// already.
func (g *graph) origins() {
	outs := make([][]*step, len(g.steps)) // the steps that have each as an origin
	for _, n := range g.steps {
		for _, m := range g.marks[n.id] {
			f := g.home[value(m)]
			if m.Key != post.KeySucceed || f == nil {
				continue
			}
			if i := slices.IndexFunc(n.origins, func(o *origin) bool { return o.step == f }); i >= 0 {
				n.origins[i].post = max(n.origins[i].post, value(m))
			} else {
				n.origins = append(n.origins, &origin{step: f, post: value(m)})
			}
		}
		n.from = newBits(len(g.steps))
		for _, o := range n.origins {
			n.from.add(o.step.from)
			n.from.set(o.i)
		}
		for _, o := range n.origins {
			said := slices.ContainsFunc(outs[o.i], func(m *step) bool {
				return n.from.has(m.i) && m.origin(o.step).post >= o.post
			})
			if said {
				o.shown = post.ShownSaid
			} else {
				n.rest = append(n.rest, o)
				o.next = append(o.next, n)
			}
		}
		for _, o := range n.origins {
			outs[o.i] = append(outs[o.i], n)
		}
	}
}

// origin returns n's origin f, or nil.
func (n *step) origin(f *step) *origin {
	for _, o := range n.origins {
		if o.step == f {
			return o
		}
	}
	return nil
}

// assignStages gives the steps their stages, and each step its status.
func (g *graph) assignStages() {
	byID := map[string]*stage{}
	for _, n := range g.steps {
		if m := g.first(n.id, post.KeyStatus); m != nil {
			n.status = m.Word
		}
		mark := g.first(n.id, post.KeyStage)
		switch {
		case mark != nil:
			n.stage = byID[mark.Word]
		case len(n.origins) > 0:
			n.stage = n.origins[0].stage
		case len(g.stages) > 0:
			n.stage = g.stages[len(g.stages)-1]
		}
		if n.stage == nil {
			n.stage = &stage{i: len(g.stages)}
			if mark != nil {
				n.stage.id = mark.Word
			}
			byID[n.stage.id] = n.stage
			g.stages = append(g.stages, n.stage)
		}
		n.stage.steps = append(n.stage.steps, n)
	}
}

// lines works out what each step hangs on.
func (g *graph) lines() {
	for _, n := range g.steps {
		var own []*origin
		for _, o := range n.rest {
			if o.stage == n.stage {
				own = append(own, o)
			}
		}
		for _, o := range own {
			if slices.ContainsFunc(own, func(f *origin) bool { return f.from.has(o.i) }) {
				o.shown = post.ShownLater
			} else {
				n.candidates = append(n.candidates, o)
			}
		}
		if len(n.candidates) > 0 {
			n.candidates[0].shown = post.ShownLine
			n.on = n.candidates[0].step
			n.on.hang++
		}
	}
}

// resting reports whether a step's status says that nothing is done there.
func resting(n *step) bool {
	return n.status == "paused" || n.status == "dropped" || n.status == "done"
}

// end returns the last step of a stage's way, for the last stage and those
// that nothing leads out of.
func (s *stage) end() *step {
	var active *step
	for _, n := range s.steps {
		if n.status == "active" {
			active = n
		}
	}
	if active == nil {
		return s.steps[len(s.steps)-1]
	}
	end := active
	for _, n := range s.steps {
		if n.i > end.i && n.from.has(active.i) && !resting(n) {
			end = n
		}
	}
	return end
}

// ways works out the ways, what each stage goes on from, the main line, and
// now: the main line from its end back, then the forks.
func (g *graph) ways() {
	if len(g.stages) == 0 {
		return
	}
	last := g.stages[len(g.stages)-1]
	for _, n := range g.steps {
		if n.status == "active" {
			last = n.stage
		}
	}
	for s, end := last, last.end(); ; {
		s.main = true
		g.walk(s, end)
		p := s.from
		if p == nil {
			break
		}
		p.exit = s.at
		if p.exit == nil {
			p.exit = p.end()
		}
		s, end = p, p.exit
	}
	for _, s := range g.stages {
		if !s.main {
			g.walk(s, s.end())
		}
	}
	for _, s := range g.stages {
		if s.from != nil && s.at == nil {
			s.at = s.from.way[len(s.from.way)-1]
		}
	}
	if way := last.way; !resting(way[len(way)-1]) {
		g.now = way[len(way)-1]
	}
}

// walk gives the stage s its way, which ends at end, and what it goes on
// from: the first of its way's first step's remaining origins that is in a
// stage that began earlier, else the stage that began just before it, at a
// step that ways sets once that stage's way is there.
func (g *graph) walk(s *stage, end *step) {
	for n := end; n != nil; n = n.on {
		n.way = true
		s.way = append(s.way, n)
	}
	slices.Reverse(s.way)
	for _, o := range s.way[0].rest {
		if o.stage.i < s.i {
			s.from, s.at, s.by = o.stage, o.step, o
			return
		}
	}
	if s.i > 0 {
		s.from = g.stages[s.i-1]
	}
}

// isRelation reports whether key is a relation's.
func isRelation(key string) bool { return post.KeyTakesPost(key) && !post.KeyTakesEarlier(key) }

// relate works out the relations between steps, and what steps use.
func (g *graph) relate() {
	for _, n := range g.steps {
		for i, p := range n.posts {
			for _, m := range g.marks[p] {
				f := g.home[value(m)]
				switch {
				case f == nil || f == n:
				case m.Key == post.KeySucceed && i > 0:
					n.uses = append(n.uses, f)
				case isRelation(m.Key):
					n.relations = append(n.relations, post.Relation{Key: m.Key, Post: p, To: value(m), Step: f.id})
					if m.Key == post.KeyInforms {
						n.informs = append(n.informs, f)
					}
				}
			}
		}
	}
}

// show works out how the map shows each origin, and what it says in words.
func (g *graph) show() {
	for _, n := range g.steps {
		for _, o := range n.rest {
			switch {
			case o.shown != "":
			case o.stage == n.stage && n.joins(o.step):
				o.shown = post.ShownJoin
			case n.stage.by == o:
				o.shown = post.ShownWay
			default:
				o.shown = post.ShownLeads
			}
		}
	}
	for _, n := range g.steps {
		n.words = g.say(n)
	}
}

// joins reports whether n joins f, one of its candidates that it doesn't hang
// on.
func (n *step) joins(f *step) bool {
	return n.on.on != nil && f.on == n.on.on && f.hang == 0 && !n.way && !n.on.way && !f.way
}

// say returns what the map says of a step in words.
func (g *graph) say(n *step) []post.MapWord {
	out := []post.MapWord{}
	say := func(kind string, at *int64, ids ...int64) {
		if ids == nil {
			ids = []int64{}
		}
		out = append(out, post.MapWord{Kind: kind, Steps: ids, Post: at})
	}
	if n.on == nil {
		switch {
		case len(n.rest) > 0:
			var ids []int64
			for _, o := range n.rest {
				ids = append(ids, o.id)
			}
			say(post.WordFrom, nil, ids...)
		case n.stage.way[0] != n:
			say(post.WordAnew, nil, sorted(n.informs)...)
		}
	}
	switch n.status {
	case "paused":
		say(post.WordPaused, nil)
	case "dropped":
		say(post.WordDropped, nil)
	}
	if n == g.now {
		say(post.WordNow, nil)
	} else if s := n.stage; !s.main && n == s.way[len(s.way)-1] && slices.ContainsFunc(s.steps, func(m *step) bool { return m.status == "active" }) {
		say(post.WordActive, nil)
	}
	if !n.named {
		say(post.WordUnnamed, nil)
	}
	later := slices.DeleteFunc(slices.Clone(n.rest), func(o *origin) bool { return o.shown != post.ShownLater })
	slices.SortFunc(later, func(a, b *origin) int { return cmp.Compare(a.id, b.id) })
	for _, o := range later {
		say(post.WordLater, &o.post, o.id)
	}
	if len(n.uses) > 0 {
		say(post.WordUses, nil, sorted(n.uses)...)
	}
	leads := slices.DeleteFunc(slices.Clone(n.next), func(m *step) bool { return m.origin(n).shown != post.ShownLeads })
	if len(leads) > 0 {
		say(post.WordLeads, nil, sorted(leads)...)
	}
	return out
}

// sorted returns the ids of steps, each once, in their order.
func sorted(ns []*step) []int64 {
	ids := make([]int64, 0, len(ns))
	for _, n := range ns {
		ids = append(ids, n.id)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}
