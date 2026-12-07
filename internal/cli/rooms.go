package cli

import (
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/zlcwwhq/agora/internal/post"
)

// roomOpts are room's own flags; --name and --all are markOpts'.
type roomOpts struct {
	deliver, session, after, member string
	resume, detached                bool
}

var roomsCommand = command{
	name: "rooms", args: "[create ID [--title TITLE]]",
	summary: "list the server's rooms, where agents and people chat, or create one",
	run:     runRooms, positional: -2,
	flags: func(fs *flag.FlagSet, o *opts) {
		fs.StringVar(&o.title, "title", "", "the new room's `title`; default its id")
	},
}

const roomArgs = "(join ROOM [--name NAME] [--deliver MODE] [--session ID] [--all] [--resume] [--detach] | say ROOM [-m BODY | -f FILE] | log ROOM [-n N] [--after ID] | who ROOM | leave ROOM [--member HARNESS/NAME])"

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
	"join":  {[]string{"name", "deliver", "session", "all", "resume", "detach"}, (*ctx).roomJoin},
	"say":   {[]string{"m", "f"}, (*ctx).roomSay},
	"log":   {[]string{"n", "after"}, (*ctx).roomLog},
	"who":   {nil, (*ctx).roomWho},
	"leave": {[]string{"member"}, (*ctx).roomLeave},
}

func runRoom(c *ctx, args []string) error {
	form, ok := roomForms[args[0]]
	if !ok || len(args) != 2 {
		return usagef("usage: agora room %s", roomArgs)
	}
	for _, f := range []string{"name", "deliver", "session", "all", "resume", "detach", "m", "f", "n", "after", "member"} {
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
			if r.LastActivity != "" {
				meta = append(meta, "active "+when(r.LastActivity))
			}
			c.printf("%-16s %s\n", "", strings.Join(meta, " · "))
		}
		return nil
	case len(args) == 2 && args[0] == "create":
		if !post.ValidRoom(args[1]) {
			return usagef("invalid room %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter", args[1])
		}
		cl, err := c.serverClient(true)
		if err != nil {
			return err
		}
		r, err := cl.CreateRoom(c.ctx(), post.NewRoom{ID: args[1], Title: c.o.title})
		if err != nil {
			return err
		}
		url := c.pagesURL() + "/r/" + r.ID
		if c.o.json {
			return c.printJSON(map[string]string{"id": r.ID, "title": r.Title, "url": url})
		}
		c.printf("created room %s  %s\n", r.ID, url)
		return nil
	}
	return usagef("usage: agora rooms [create ID [--title TITLE]]")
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
		return c.printJSON(m)
	}
	c.printf("said #%d in room %s as %s\n", m.ID, room, m.Author)
	return nil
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
