package cli

import (
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// roomOpts are room's own flags; --name and --all are markOpts'.
type roomOpts struct {
	deliver, session, after, member string
	resume, detached, noProbe       bool
	// noBoard and noRoster are rooms set's --no-board and --no-roster, and
	// roster the members of --roster.
	noBoard, noRoster bool
	roster            stringList
	// await is say's --await.
	await awaitFlag
}

// awaitFlag is --await[=SECONDS]: set, it is how long say waits for the
// message's receipts, 60 seconds without =SECONDS.
type awaitFlag struct {
	set     bool
	seconds int64
}

func (a *awaitFlag) String() string {
	if a == nil || !a.set {
		return ""
	}
	return strconv.FormatInt(a.seconds, 10)
}

func (a *awaitFlag) Set(v string) error {
	if v == "true" {
		a.set, a.seconds = true, defaultAwait
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 || n > maxAwait {
		return fmt.Errorf("want 1 to %d seconds, after =, as --await=120", maxAwait)
	}
	a.set, a.seconds = true, n
	return nil
}

// IsBoolFlag lets --await go without a value.
func (a *awaitFlag) IsBoolFlag() bool { return true }

const (
	defaultAwait = 60
	maxAwait     = 600
)

var roomsCommand = command{
	name: "rooms", args: "[create ID [--title TITLE] [--board BOARD] [--roster MEMBER]... | set ID [--board BOARD | --no-board] [--roster MEMBER... | --no-roster] | close ID | reopen ID]",
	summary: "list the server's rooms, where agents and people chat, create one, change one, or close it",
	run:     runRooms, positional: -2,
	flags: func(fs *flag.FlagSet, o *opts) {
		fs.StringVar(&o.title, "title", "", "the new room's `title`; default its id")
		fs.BoolVar(&o.noBoard, "no-board", false, "bind the room to no board")
		fs.Var(&o.roster, "roster", "a `MEMBER`, HARNESS/NAME, of the room's roster, repeatable")
		fs.BoolVar(&o.noRoster, "no-roster", false, "leave the room no roster")
	},
}

const roomArgs = "(join ROOM [--name NAME] [--deliver MODE] [--session ID] [--all] [--resume] [--no-probe] [--detach] | say ROOM [-m BODY | -f FILE] [--await[=SECONDS]] | log ROOM [-n N] [--after ID] | who ROOM | check ROOM | leave ROOM [--member HARNESS/NAME])"

var roomCommand = command{
	name: "room", args: roomArgs,
	summary: "join a room and take delivery of its messages, say in it, show its messages or members, or leave it, or, as a person, remove a member",
	run:     runRoom, positional: -1,
	flags: func(fs *flag.FlagSet, o *opts) {
		fs.StringVar(&o.name, "name", "", "join as `NAME` of the identity's harness rather than as the identity")
		fs.StringVar(&o.deliver, "deliver", "auto", "deliver with `MODE`: auto, print, claude-code, codex, or antigravity")
		fs.StringVar(&o.session, "session", "", "the harness's session `ID` to deliver to")
		fs.BoolVar(&o.all, "all", false, "deliver every message but the member's own, not only those that reach it")
		fs.BoolVar(&o.resume, "resume", false, "resume a session that isn't running to deliver to it")
		fs.BoolVar(&o.detached, "detach", false, "hand delivering to agora daemon, and exit once joined")
		fs.BoolVar(&o.noProbe, "no-probe", false, "don't deliver the envelope that says that the member joined")
		fs.Var(&o.await, "await", "wait, for 60 or `SECONDS` seconds (--await=SECONDS), until each recipient of the message was delivered it or failed, and print their states")
		bodyFlags(fs, o)
		fs.IntVar(&o.limit, "n", post.DefaultLog, "at most `N` messages")
		fs.StringVar(&o.after, "after", "", "the messages after message `ID`, 0 for the room's first")
		fs.StringVar(&o.member, "member", "", "as a person, remove the member `HARNESS/NAME`, whoever carries it")
	},
}

// roomForms are the forms of room, each with the flags that it takes and
// what runs it.
var roomForms = map[string]struct {
	flags []string
	run   func(c *ctx, room string) error
}{
	"join":  {[]string{"name", "deliver", "session", "all", "resume", "no-probe", "detach"}, (*ctx).roomJoin},
	"say":   {[]string{"m", "f", "await"}, (*ctx).roomSay},
	"log":   {[]string{"n", "after"}, (*ctx).roomLog},
	"who":   {nil, (*ctx).roomWho},
	"leave": {[]string{"member"}, (*ctx).roomLeave},
	"check": {nil, (*ctx).roomCheck},
}

// roomCheck checks a room's roster and members, as api/cli.md's agora room
// check says: it exits with status 4 unless they are ready.
func (c *ctx) roomCheck(room string) error {
	cl, err := c.serverClient(false)
	if err != nil {
		return err
	}
	cs, err := cl.Check(c.ctx(), room)
	if err != nil {
		return err
	}
	rs, err := cl.Rooms(c.ctx())
	if err != nil {
		return err
	}
	var r post.Room
	if i := slices.IndexFunc(rs, func(r post.Room) bool { return r.ID == room }); i >= 0 {
		r = rs[i]
	}
	rostered := len(r.Roster) > 0
	if c.o.json {
		if err := c.printJSON(cs); err != nil {
			return err
		}
	}
	width := 0
	for _, ch := range cs {
		width = max(width, len(ch.Member))
	}
	checked := 0
	var notReady []string
	for _, ch := range cs {
		if ch.Rostered || !rostered {
			checked++
			if !ch.Ready {
				notReady = append(notReady, ch.Member)
			}
		}
		if !c.o.json {
			c.printf("%-*s %s\n", width+1, ch.Member, c.checkLine(ch, r.Board, rostered))
		}
	}
	switch {
	case checked == 0:
		return statusError{status: 4, msg: fmt.Sprintf("room %s has no roster and no members: agora rooms set %s --roster MEMBER gives it a roster", room, room)}
	case len(notReady) > 0:
		return statusError{status: 4, msg: fmt.Sprintf("not ready in room %s: %s", room, strings.Join(notReady, ", "))}
	}
	return nil
}

// checkLine writes a check as agora room check does, after the member, for
// a room bound to board, empty if none, which has a roster when rostered.
func (c *ctx) checkLine(ch post.Check, board string, rostered bool) string {
	var parts []string
	switch {
	case !ch.Ready:
		parts = append(parts, "not ready: "+strings.Join(ch.Problems(c.clock), " · "))
	case ch.Delivery == post.CheckDelivered && ch.Delivered != "":
		parts = append(parts, "ready", "delivered "+c.clock(ch.Delivered))
	case ch.Delivery == post.CheckUntested:
		parts = append(parts, "ready", "untested: nothing was delivered to it yet")
	default:
		parts = append(parts, "ready")
	}
	if ch.Ready && ch.Claimed == post.ClaimedCarrier {
		parts = append(parts, "claimed on "+board)
	}
	if rostered && !ch.Rostered {
		parts = append(parts, "not on the roster")
	}
	return strings.Join(parts, " · ")
}

// clock writes a time as the hour and minute when it is today, as the date
// and time otherwise.
func (c *ctx) clock(t string) string {
	parsed, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return t
	}
	now := time.Now()
	if c.env.Now != nil {
		now = c.env.Now()
	}
	local, today := parsed.In(now.Location()), now
	if local.Year() == today.Year() && local.YearDay() == today.YearDay() {
		return local.Format("15:04")
	}
	return when(t)
}

func runRoom(c *ctx, args []string) error {
	form, ok := roomForms[args[0]]
	if !ok || len(args) != 2 {
		return usagef("usage: agora room %s", roomArgs)
	}
	for _, f := range []string{"name", "deliver", "session", "all", "resume", "no-probe", "detach", "m", "f", "await", "n", "after", "member"} {
		if c.o.set[f] && !slices.Contains(form.flags, f) {
			return usagef("%s isn't for agora room %s", dashes(f), args[0])
		}
	}
	room := args[1]
	if !post.ValidRoom(room) {
		return usagef("invalid room %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter", room)
	}
	c.room = room
	return form.run(c, room)
}

func runRooms(c *ctx, args []string) error {
	usage := usagef("usage: agora rooms [create ID [--title TITLE] [--board BOARD] [--roster MEMBER]... | set ID [--board BOARD | --no-board] [--roster MEMBER... | --no-roster] | close ID | reopen ID]")
	form := ""
	if len(args) == 2 {
		form = args[0]
	}
	for _, f := range []string{"no-board", "no-roster"} {
		if c.o.set[f] && form != "set" {
			return usagef("--%s is for agora rooms set", f)
		}
	}
	if c.o.set["roster"] && form != "create" && form != "set" {
		return usagef("--roster is for agora rooms create and agora rooms set")
	}
	if c.o.set["title"] && len(args) != 0 && form != "create" {
		return usagef("--title is for agora rooms create")
	}
	if len(c.o.roster) > 0 {
		if _, err := post.ParseRoster(c.o.roster); err != nil {
			return usagef("%v", err)
		}
	}
	switch {
	case len(args) == 0:
		if c.o.set["title"] {
			return usagef("--title is for agora rooms create")
		}
		cl, err := c.serverClient(false)
		if err != nil {
			return err
		}
		rs, err := cl.Rooms(c.ctx())
		if err != nil {
			return err
		}
		if c.o.json {
			return c.printJSON(rs)
		}
		if len(rs) == 0 {
			c.printf("no rooms: agora rooms create ID creates one\n")
		}
		for _, r := range rs {
			c.printf("%-16s %s\n", r.ID, r.Title)
			meta := []string{plural(r.Messages, "message", "messages"), plural(r.Members, "member", "members") + fmt.Sprintf(", %d present", r.Present)}
			if r.Board != "" {
				meta = append(meta, "board "+r.Board)
			}
			if len(r.Roster) > 0 {
				meta = append(meta, "roster "+strings.Join(r.Roster, ", "))
			}
			if r.LastActivity != "" {
				meta = append(meta, "active "+when(r.LastActivity))
			}
			if r.Closed != nil {
				meta = append(meta, "closed "+when(*r.Closed))
			}
			c.printf("%-16s %s\n", "", strings.Join(meta, " · "))
		}
		return nil
	case len(args) == 2 && args[0] == "create":
		if !post.ValidRoom(args[1]) {
			return usagef("invalid room %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter", args[1])
		}
		// Only a --board given to the command binds the room, not the
		// configuration's board.
		var board string
		if c.o.set["board"] {
			board = c.o.board
		}
		cl, err := c.serverClient(true)
		if err != nil {
			return err
		}
		r, err := cl.CreateRoom(c.ctx(), post.NewRoom{ID: args[1], Title: c.o.title, Board: board, Roster: c.o.roster})
		if err != nil {
			return err
		}
		url := c.pagesURL() + "/r/" + r.ID
		if c.o.json {
			return c.printJSON(map[string]string{"id": r.ID, "title": r.Title, "board": r.Board, "url": url})
		}
		if r.Board != "" {
			c.printf("created room %s, bound to board %s  %s\n", r.ID, r.Board, url)
		} else {
			c.printf("created room %s  %s\n", r.ID, url)
		}
		return nil
	case form == "set":
		if c.o.set["board"] && c.o.noBoard || c.o.set["roster"] && c.o.noRoster {
			return usagef("agora rooms set takes one of --board BOARD and --no-board at most, and one of --roster and --no-roster at most")
		}
		if !c.o.set["board"] && !c.o.noBoard && !c.o.set["roster"] && !c.o.noRoster {
			return usagef("agora rooms set takes one of --board BOARD and --no-board, or of --roster and --no-roster, or both")
		}
		if !post.ValidRoom(args[1]) {
			return usagef("invalid room %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter", args[1])
		}
		var req post.RoomBinding
		if c.o.set["board"] || c.o.noBoard {
			board := ""
			if !c.o.noBoard {
				board = c.o.board
			}
			req.Board = &board
		}
		if c.o.set["roster"] || c.o.noRoster {
			roster := []string(c.o.roster)
			if roster == nil {
				roster = []string{}
			}
			req.Roster = &roster
		}
		cl, err := c.serverClient(true)
		if err != nil {
			return err
		}
		r, err := cl.BindRoom(c.ctx(), args[1], req)
		if err != nil {
			return err
		}
		if c.o.json {
			return c.printJSON(r)
		}
		if req.Board != nil {
			if r.Board == "" {
				c.printf("room %s is bound to no board\n", r.ID)
			} else {
				c.printf("room %s is bound to board %s: its members hear of what concerns them there\n", r.ID, r.Board)
			}
		}
		if req.Roster != nil {
			if len(r.Roster) == 0 {
				c.printf("room %s has no roster\n", r.ID)
			} else {
				c.printf("room %s's roster: %s; agora room check %s checks it\n", r.ID, strings.Join(r.Roster, ", "), r.ID)
			}
		}
		return nil
	case form == "close" || form == "reopen":
		if !post.ValidRoom(args[1]) {
			return usagef("invalid room %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter", args[1])
		}
		cl, err := c.serverClient(true)
		if err != nil {
			return err
		}
		closing := form == "close"
		var before int
		if closing {
			if ms, err := cl.Members(c.ctx(), args[1]); err == nil {
				before = len(ms)
			}
		}
		r, err := cl.BindRoom(c.ctx(), args[1], post.RoomBinding{Closed: &closing})
		if err != nil {
			return err
		}
		if c.o.json {
			return c.printJSON(r)
		}
		if closing {
			c.printf("closed room %s, removing %s; agora rooms reopen %s opens it again\n", r.ID, plural(before, "member", "members"), r.ID)
		} else {
			c.printf("reopened room %s: members may join and say again\n", r.ID)
		}
		return nil
	}
	return usage
}

func (c *ctx) roomSay(room string) error {
	if !c.hasBody() {
		return usagef("say needs a body: -m BODY or -f FILE")
	}
	body, err := c.body()
	if err != nil {
		return err
	}
	cl, err := c.serverClient(true)
	if err != nil {
		return err
	}
	m, err := cl.Say(c.ctx(), room, post.NewMessage{Body: body})
	if err != nil {
		return err
	}
	if c.o.json {
		err = c.printJSON(m)
	} else {
		c.printf("said #%d in room %s as %s\n", m.ID, room, m.Author)
	}
	if err != nil || !c.o.await.set {
		return err
	}
	rc, err := cl.Receipts(c.ctx(), room, m.ID, c.o.await.seconds)
	if err != nil {
		// What was printed stands: the message was said.
		return statusError{status: 1, msg: fmt.Sprintf("said #%d in room %s, but can't await its receipts, as a server of agora v0.9.2 or earlier keeps none: %v", m.ID, room, err)}
	}
	if c.o.json {
		err = c.printJSON(rc)
	} else {
		c.printReceipts(rc)
	}
	if err != nil {
		return err
	}
	return awaitStatus(rc)
}

// awaitStatus is the outcome of agora room say --await: nil when every
// recipient was delivered, exit status 4 when one failed, and else 3.
func awaitStatus(rc post.Receipts) error {
	var failed, pending []string
	for _, r := range rc.Receipts {
		switch r.State {
		case post.Failed:
			failed = append(failed, r.Member)
		case post.Pending:
			pending = append(pending, r.Member)
		}
	}
	switch {
	case len(failed) > 0:
		return statusError{status: 4, msg: fmt.Sprintf("#%d wasn't delivered to %s", rc.ID, strings.Join(failed, ", "))}
	case len(pending) > 0:
		return statusError{status: 3, msg: fmt.Sprintf("#%d is still pending for %s", rc.ID, strings.Join(pending, ", "))}
	}
	return nil
}

// printReceipts prints a line for each recipient of a message: delivered,
// pending, or failed, with its error, since when it fails, and what the
// failure was about.
func (c *ctx) printReceipts(rc post.Receipts) {
	if len(rc.Receipts) == 0 {
		c.printf("  no recipients\n")
	}
	for _, r := range rc.Receipts {
		switch {
		case r.State == post.Delivered:
			c.printf("  %s delivered\n", r.Member)
		case r.State == post.Pending && !r.Present:
			c.printf("  %s pending (not present)\n", r.Member)
		case r.State == post.Pending:
			c.printf("  %s pending\n", r.Member)
		case r.Failure != nil:
			c.printf("  %s failed: %s (failing since %s, %s)\n", r.Member, r.Failure.Error, when(r.Failure.Since), failureAbout(*r.Failure, rc.ID))
		default:
			c.printf("  %s failed\n", r.Member)
		}
	}
}

// failureAbout says what a failure was about, for the message id.
func failureAbout(f post.Failure, id int64) string {
	switch {
	case f.Probe():
		return "its harness refused the probe when it joined"
	case f.Upto < id:
		return fmt.Sprintf("delivering up to #%d, before this message", f.Upto)
	}
	return fmt.Sprintf("delivering up to #%d", f.Upto)
}

func (c *ctx) roomLog(room string) error {
	q := post.LogQuery{N: c.o.limit}
	if q.N < 1 {
		return usagef("-n must be at least 1")
	}
	if c.o.set["after"] {
		var after int64
		if c.o.after != "0" {
			var err error
			if after, err = c.id(c.o.after); err != nil {
				return usagef("invalid --after %q: want a message's id, or 0 for the room's first", c.o.after)
			}
		}
		q.After = &after
	}
	cl, err := c.serverClient(false)
	if err != nil {
		return err
	}
	ms, err := cl.Messages(c.ctx(), room, q)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(ms)
	}
	if len(ms) == 0 {
		c.printf("no messages\n")
	}
	for _, m := range ms {
		c.printMessage(m)
	}
	return nil
}

// printMessage prints a room's message as text.
func (c *ctx) printMessage(m post.Message) {
	parts := append(append([]string{"#" + strconv.FormatInt(m.ID, 10), m.Author}, via(m.Carrier, m.Model)...), when(m.Created))
	c.printf("── %s\n%s\n", strings.Join(parts, " · "), m.Body)
}

func (c *ctx) roomWho(room string) error {
	cl, err := c.serverClient(false)
	if err != nil {
		return err
	}
	ms, err := cl.Members(c.ctx(), room)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(ms)
	}
	if len(ms) == 0 {
		c.printf("no members: agora room join %s joins it\n", room)
	}
	for _, m := range ms {
		c.printMember(m)
	}
	return nil
}

// printMember prints a room's member as text.
func (c *ctx) printMember(m post.Member) {
	state := "away"
	switch {
	case m.Waiting:
		state = "present, waiting"
	case m.Present:
		state = "present"
	}
	c.printf("%s\n  carried by %s · %s · last active %s · cursor %d\n", m.Member, m.Carrier, state, when(m.LastActive), m.Cursor)
	if m.Delivered != "" {
		c.printf("  last delivered %s\n", when(m.Delivered))
	}
	switch f := m.Failure; {
	case f != nil && m.Undeliverable:
		c.printf("  undeliverable since %s: %s\n", when(f.Since), f.Error)
	case f != nil:
		c.printf("  last failed %s: %s\n", when(f.Time), f.Error)
	}
}

func (c *ctx) roomLeave(room string) error {
	if c.o.set["member"] {
		return c.removeMember(room)
	}
	cl, err := c.serverClient(true)
	if err != nil {
		return err
	}
	m, err := cl.Leave(c.ctx(), room)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(m)
	}
	c.printf("left room %s: removed %s, with its cursor\n", room, m.Member)
	return nil
}

// removeMember removes the member that --member names, as a person: the
// member HARNESS/NAME, or the one whose name starts with NAME.
func (c *ctx) removeMember(room string) error {
	k, err := post.ParseMember(c.o.member)
	if err != nil {
		return usagef("invalid --member %q: want HARNESS/NAME, as agora room who lists members, such as codex/ops", c.o.member)
	}
	cl, err := c.serverClient(true)
	if err != nil {
		return err
	}
	members, err := cl.Members(c.ctx(), room)
	if err != nil {
		return err
	}
	if k, err = post.FindMember(room, members, k); err != nil {
		return err
	}
	m, err := cl.RemoveMember(c.ctx(), room, k)
	if err != nil {
		return err
	}
	if c.o.json {
		return c.printJSON(m)
	}
	c.printf("removed %s from room %s, with its cursor; it was carried by %s\n", m.Member, room, m.Carrier)
	return nil
}

// rejoin returns the command that joins room as member, HARNESS/NAME.
func rejoin(room, member string) string {
	harness, name, _ := strings.Cut(member, "/")
	if harness == post.Person || !post.ValidName(name) {
		return "agora room join " + room
	}
	return "agora room join " + room + " --name " + name
}
