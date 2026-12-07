package cli

import (
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// markOpts are the flags of mark, marks, step, steps, types, stages, and
// status.
type markOpts struct {
	text, name, color, shape, role string
	all, clear                     bool
	// mine and assignee are status's.
	mine     bool
	assignee string
}

func textFlag(fs *flag.FlagSet, o *opts, usage string) {
	fs.StringVar(&o.text, "text", "", usage)
}

func allFlag(fs *flag.FlagSet, o *opts, usage string) {
	fs.BoolVar(&o.all, "all", false, usage)
}

var markCommand = command{
	name: "mark", args: "ID MARK... [--title TITLE] [--text TEXT] [--undo]",
	summary: "mark a post with KEY:VALUE, such as succeed:#13, cat:pit, status:done, or assignee:codex/ops, or take marks back",
	run:     runMark, positional: -1,
	flags: func(fs *flag.FlagSet, o *opts) {
		fs.StringVar(&o.title, "title", "", "the `title` of a single cat mark")
		textFlag(fs, o, "the `sentence` of a single cat or skip mark")
		fs.BoolVar(&o.undo, "undo", false, "take the marks back")
	},
}

var marksCommand = command{
	name: "marks", args: "[ID] [--all]", summary: "list the marks of the board's posts, or of one", run: runMarks, positional: -2,
	flags: func(fs *flag.FlagSet, o *opts) {
		allFlag(fs, o, "also those that were taken back or replaced")
	},
}

var statusCommand = command{
	name: "status", args: "[ID] [--mine | --assignee HARNESS/SESSION] [--all]",
	summary: "show the work that assignee and due marks assign, with what each assignee did since", run: runStatus, positional: -2,
	help: `A post's work is assigned with agora mark ID assignee:HARNESS/SESSION,
any number of them, and due:TIME, an RFC 3339 time or +DURATION, such as
due:+2h. It is finished once the post has status:done or status:dropped,
or its thread is resolved, and overdue once its due's time has come.`,
	flags: func(fs *flag.FlagSet, o *opts) {
		fs.BoolVar(&o.mine, "mine", false, "only the posts with an assignee that names this reader")
		fs.StringVar(&o.assignee, "assignee", "", "only the posts with the assignee `HARNESS/SESSION`")
		allFlag(fs, o, "also the posts whose work is finished")
	},
}

var stepCommand = command{
	name: "step", args: "ID [--title TITLE] [--text TEXT] [--clear]", summary: "show a post's step, its place in the exploration, or set or clear it", run: runStep, positional: 1,
	flags: func(fs *flag.FlagSet, o *opts) {
		fs.StringVar(&o.title, "title", "", "the step's `title`")
		textFlag(fs, o, "the step's `sentence`")
		fs.BoolVar(&o.clear, "clear", false, "remove the step")
	},
}

var stepsCommand = command{
	name: "steps", args: "[--all]", summary: "list the board's steps", run: runSteps,
	flags: func(fs *flag.FlagSet, o *opts) {
		allFlag(fs, o, "also those that were cleared or replaced")
	},
}

var typesCommand = command{
	name: "types", args: "[--all] | set ID [--name NAME] [--color COLOR] [--shape SHAPE] [--role ROLE] [--text TEXT] | remove ID",
	summary: "list the board's types, the values of cat marks, or define, change, or remove one", run: runTypes, positional: -2,
	flags: func(fs *flag.FlagSet, o *opts) {
		allFlag(fs, o, "also what they were before, and removed ones")
		fs.StringVar(&o.name, "name", "", "the type's `name`; default its id")
		fs.StringVar(&o.color, "color", "", "its `color`: red, green, violet, amber, or gray, the default")
		fs.StringVar(&o.shape, "shape", "", "its `shape`: circle, the default, diamond, or square")
		fs.StringVar(&o.role, "role", "", "its `role`: warn, keep, wait, or none, the default")
		textFlag(fs, o, "its `sentence`")
	},
}

var stagesCommand = command{
	name: "stages", args: "[--all] | set ID [--name NAME] [--text TEXT] | remove ID",
	summary: "list the board's stages, the values of stage marks, or define, change, or remove one", run: runStages, positional: -2,
	flags: func(fs *flag.FlagSet, o *opts) {
		allFlag(fs, o, "also what they were before, and removed ones")
		fs.StringVar(&o.name, "name", "", "the stage's `name`; default its id")
		textFlag(fs, o, "its `sentence`")
	},
}

// given returns the value of a flag, or nil if it wasn't given.
func (c *ctx) given(name, value string) *string {
	if !c.o.set[name] {
		return nil
	}
	return &value
}

func runMark(c *ctx, args []string) error {
	if len(args) < 2 {
		return usagef("usage: agora mark ID MARK... [--title TITLE] [--text TEXT] [--undo]")
	}
	id, err := c.id(args[0])
	if err != nil {
		return err
	}
	req := post.MarkRequest{Marks: args[1:], Title: c.given("title", c.o.title), Text: c.given("text", c.o.text), Undo: c.o.undo}
	ms, err := req.Parse()
	if err != nil {
		return usageError{err.Error()}
	}
	cl, err := c.client(true)
	if err != nil {
		return err
	}
	marked, err := cl.Mark(c.ctx(), id, req)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(marked)
	}
	var names []string
	for _, m := range ms {
		names = append(names, m.String())
	}
	verb := "marked #%d %s  %s\n"
	if req.Undo {
		verb = "#%d no longer has %s  %s\n"
	}
	c.printf(verb, marked.ID, strings.Join(names, " "), c.postURL(marked.Thread, marked.ID))
	c.printMarks(marked.Marks)
	return nil
}

// said adds a title and a sentence, either of which may be empty, to what
// has them.
func said(s, title, text string) string {
	if title != "" {
		s += " “" + title + "”"
	}
	if text != "" {
		s += " — " + text
	}
	return s
}

// printMarks prints a post's marks, a line each.
func (c *ctx) printMarks(ms []post.Mark) {
	for _, m := range ms {
		c.printf("mark: %s\n", said(m.Mark, m.Title, m.Text))
	}
}

// printStep prints a post's step on a line, if it has one.
func (c *ctx) printStep(st *post.Step) {
	if st != nil {
		c.printf("step: %s\n", said(st.Title, "", st.Text))
	}
}

// changes says who gave, and when, and who ended, and when, what a list
// shows.
func changes(given post.Change, ended *post.Change) string {
	one := func(c post.Change) string {
		return strings.Join(append(append([]string{c.Author}, via(c.Carrier, c.Model)...), when(c.Time)), " · ")
	}
	s := one(given)
	if ended != nil {
		s += " · ended by " + one(*ended)
	}
	return s
}

// printRow prints what a list shows, and below it who gave and ended it.
func (c *ctx) printRow(id, what string, given post.Change, ended *post.Change) {
	c.printf("%-7s %s\n        %s\n", id, what, changes(given, ended))
}

func runMarks(c *ctx, args []string) error {
	var id int64
	var err error
	switch len(args) {
	case 0:
	case 1:
		if id, err = c.id(args[0]); err != nil {
			return err
		}
	default:
		return usagef("usage: agora marks [ID] [--all]")
	}
	cl, err := c.client(false)
	if err != nil {
		return err
	}
	ms, err := cl.Marks(c.ctx(), id, c.o.all)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(ms)
	}
	if len(ms) == 0 {
		c.printf("no marks\n")
	}
	for _, m := range ms {
		c.printRow(fmt.Sprintf("#%d", m.Post), said(m.Mark, m.Title, m.Text), m.Given, m.Ended)
	}
	return nil
}

func runStep(c *ctx, args []string) error {
	id, err := c.id(args[0])
	if err != nil {
		return err
	}
	req := post.StepChange{Title: c.given("title", c.o.title), Text: c.given("text", c.o.text)}
	set := req.Title != nil || req.Text != nil
	if set && c.o.clear {
		return usagef("--clear can't be combined with --title or --text")
	}
	cl, err := c.client(set || c.o.clear)
	if err != nil {
		return err
	}
	var st post.Stepped
	switch {
	case set:
		st, err = cl.SetStep(c.ctx(), id, req)
	case c.o.clear:
		st, err = cl.ClearStep(c.ctx(), id)
	default:
		st, err = cl.Step(c.ctx(), id)
	}
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(st)
	}
	if st.Step == nil {
		c.printf("#%d has no step  %s\n", st.ID, c.postURL(st.Thread, st.ID))
		return nil
	}
	c.printRow(fmt.Sprintf("#%d", st.ID), said(st.Step.Title, "", st.Step.Text), st.Step.Given, nil)
	c.printf("        %s\n", c.postURL(st.Thread, st.ID))
	return nil
}

func runSteps(c *ctx, _ []string) error {
	cl, err := c.client(false)
	if err != nil {
		return err
	}
	sts, err := cl.Steps(c.ctx(), c.o.all)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(sts)
	}
	if len(sts) == 0 {
		c.printf("no steps\n")
	}
	for _, st := range sts {
		c.printRow(fmt.Sprintf("#%d", st.Post), said(st.Title, "", st.Text), st.Given, st.Ended)
	}
	return nil
}

// defArgs checks the arguments and the flags of types or stages, and returns
// what the command does, list, set, or remove, and the id that it names.
func (c *ctx) defArgs(command, noun string, args []string) (verb, id string, err error) {
	usage := usagef("usage: agora %s [--all] | set ID [--name NAME]... | remove ID; see agora %s -h", command, command)
	switch {
	case len(args) == 0:
		verb = "list"
	case len(args) == 2 && (args[0] == "set" || args[0] == "remove"):
		verb, id = args[0], args[1]
	default:
		return "", "", usage
	}
	for _, f := range []string{"name", "color", "shape", "role", "text"} {
		if c.o.set[f] && verb != "set" {
			return "", "", usagef("--%s is for agora %s set", f, command)
		}
	}
	if c.o.all && verb != "list" {
		return "", "", usagef("--all is for agora %s without set or remove", command)
	}
	if verb != "list" {
		if err := post.CheckDefID(noun, id); err != nil {
			return "", "", usageError{err.Error()}
		}
	}
	return verb, id, nil
}

func runTypes(c *ctx, args []string) error {
	verb, id, err := c.defArgs("types", "type", args)
	if err != nil {
		return err
	}
	req := post.TypeChange{Name: c.given("name", c.o.name), Color: c.given("color", c.o.color), Shape: c.given("shape", c.o.shape),
		Role: c.given("role", c.o.role), Text: c.given("text", c.o.text)}
	if err := req.Check(); err != nil {
		return usageError{err.Error()}
	}
	cl, err := c.client(verb != "list")
	if err != nil {
		return err
	}
	var ts []post.Type
	var t post.Type
	switch verb {
	case "set":
		t, err = cl.SetType(c.ctx(), id, req)
	case "remove":
		t, err = cl.RemoveType(c.ctx(), id)
	default:
		ts, err = cl.Types(c.ctx(), c.o.all)
	}
	return printDefs(c, verb, "type", err, t, ts, func(t post.Type) defLine {
		what := t.Name + " · " + t.Color + " " + t.Shape
		if t.Role != post.DefaultRole {
			what += " · " + t.Role
		}
		return defLine{t.ID, what, t.Text, t.Marks, t.Given, t.Ended}
	})
}

func runStages(c *ctx, args []string) error {
	verb, id, err := c.defArgs("stages", "stage", args)
	if err != nil {
		return err
	}
	cl, err := c.client(verb != "list")
	if err != nil {
		return err
	}
	var ss []post.Stage
	var s post.Stage
	switch verb {
	case "set":
		s, err = cl.SetStage(c.ctx(), id, post.StageChange{Name: c.given("name", c.o.name), Text: c.given("text", c.o.text)})
	case "remove":
		s, err = cl.RemoveStage(c.ctx(), id)
	default:
		ss, err = cl.Stages(c.ctx(), c.o.all)
	}
	return printDefs(c, verb, "stage", err, s, ss, func(s post.Stage) defLine {
		return defLine{s.ID, s.Name, s.Text, s.Marks, s.Given, s.Ended}
	})
}

// defLine is a type or a stage as the lists show it.
type defLine struct {
	id, what, text string
	marks          int
	given          post.Change
	ended          *post.Change
}

// printDefs prints what types or stages printed: with the verb list the
// list, and one with the others, unless err is a failure.
func printDefs[T any](c *ctx, verb, noun string, err error, one T, list []T, line func(T) defLine) error {
	if err != nil {
		return err
	}
	if verb != "list" {
		if c.o.json {
			return c.printJSON(one)
		}
		done := map[string]string{"set": "set", "remove": "removed"}[verb]
		l := line(one)
		c.printf("%s the %s %s: %s\n", done, noun, l.id, said(l.what, "", l.text))
		return nil
	}
	if c.o.json {
		return c.printJSON(list)
	}
	if len(list) == 0 {
		c.printf("no %ss: agora %ss set ID defines one\n", noun, noun)
	}
	for _, t := range list {
		l := line(t)
		c.printRow(l.id, said(l.what+" · "+plural(l.marks, "mark", "marks"), "", l.text), l.given, l.ended)
	}
	return nil
}

func runStatus(c *ctx, args []string) error {
	req := post.StatusRequest{Assignee: c.o.assignee, Mine: c.o.mine, All: c.o.all}
	switch len(args) {
	case 0:
	case 1:
		var err error
		if req.Post, err = c.id(args[0]); err != nil {
			return err
		}
	default:
		return usagef("usage: agora status [ID] [--mine | --assignee HARNESS/SESSION] [--all]")
	}
	if c.o.set["assignee"] && req.Assignee == "" {
		return usagef("--assignee needs an identity, HARNESS/SESSION")
	}
	if req.Mine && req.Assignee != "" {
		return usagef("--mine and --assignee exclude each other")
	}
	req, err := req.Check()
	if err != nil {
		return usageError{err.Error()}
	}
	cl, err := c.client(req.Mine)
	if err != nil {
		return err
	}
	sts, err := cl.Status(c.ctx(), req)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(sts)
	}
	if len(sts) == 0 {
		c.printf("no work\n")
	}
	now := time.Now
	if c.env.Now != nil {
		now = c.env.Now
	}
	for _, st := range sts {
		c.printStatus(st, now())
	}
	return nil
}

// printStatus prints a post's work, as agora status writes it.
func (c *ctx) printStatus(st post.Status, now time.Time) {
	heading := st.Title
	if heading == "" {
		heading = st.Opening
	}
	row := []string{heading, st.State}
	if st.Due != nil {
		row = append(row, "due "+post.Clock(*st.Due, now))
	}
	c.printf("%-7s %s\n", fmt.Sprintf("#%d", st.ID), strings.Join(row, " · "))
	for _, a := range st.Assignees {
		c.printf("        %s\n", a.Line(now))
	}
	if len(st.Reviews) > 0 {
		var reviews []string
		for _, r := range st.Reviews {
			author, _, _ := strings.Cut(r.Author, "@")
			s := fmt.Sprintf("#%d by %s on v%d", r.Post, author, r.On)
			if r.On < st.Version {
				s += fmt.Sprintf(", now v%d", st.Version)
			}
			reviews = append(reviews, s)
		}
		c.printf("        reviews: %s\n", strings.Join(reviews, "; "))
	}
	if st.Votes.Earlier > 0 {
		c.printf("        votes: %d on an earlier version\n", st.Votes.Earlier)
	}
	c.printf("        %s\n", c.postURL(st.Thread, st.ID))
}
