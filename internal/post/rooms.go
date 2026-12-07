package post

import (
	"fmt"
	"slices"
	"strings"
)

// Rooms, apart from boards, as api/cli.md's Rooms says: their shapes, and
// the rules that need no database.

// All is the harness that @all names, every member of a room, which rooms
// therefore refuse as an identity's.
const All = "all"

// Agora is the harness of the messages that the server says in a room
// itself, which rooms therefore refuse as an identity's; their kinds are
// their sessions, as api/cli.md's The server's messages says.
const (
	Agora         = "agora"
	KindDelivery  = "delivery"
	KindBoard     = "board"
	MaxErrorChars = 500
)

// MaxRoomUnread is the most messages that an answer for unread messages of a
// room holds; MaxEarlier the most earlier messages that come with them.
const (
	MaxRoomUnread = 100
	MaxEarlier    = 5
)

// DefaultLog is the number of messages that agora room log shows.
const DefaultLog = 20

// ValidRoom reports whether s is a valid room id, as a board's.
func ValidRoom(s string) bool { return boardPattern.MatchString(s) }

// CheckRoom returns an error of kind Invalid if s isn't a valid room id.
func CheckRoom(s string) error {
	if !ValidRoom(s) {
		return Errorf(Invalid, "invalid room %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter", s)
	}
	return nil
}

// NoRoom is the error for a room that doesn't exist.
func NoRoom(room string) error {
	return Errorf(NotFound, "no room %q on this server: agora rooms lists its rooms, and agora rooms create ID creates one", room)
}

// CheckRoomIdentity returns an error of kind Invalid if rooms refuse who,
// whose harness is all, which @all names.
func CheckRoomIdentity(who Identity) error {
	switch who.Harness {
	case All:
		return Errorf(Invalid, "rooms refuse the harness %s, which @%s names: every member of a room", All, All)
	case Agora:
		return Errorf(Invalid, "rooms refuse the harness %s, which the server's own messages are said as", Agora)
	}
	return nil
}

// MemberOf returns the member that who joins a room as, with name, the NAME
// of --name, or empty for who itself, as api/cli.md's Members says.
func MemberOf(who Identity, name string) (MemberKey, error) {
	if err := CheckRoomIdentity(who); err != nil {
		return MemberKey{}, err
	}
	if name == "" {
		return MemberKey{Harness: who.Harness, Name: who.Session}, nil
	}
	if who.IsPerson() {
		return MemberKey{}, Errorf(Invalid, "%s joins rooms without --name: people's identities already outlive sessions", Person)
	}
	if !ValidName(name) {
		return MemberKey{}, Errorf(Invalid, "invalid name %q: want 1 to 32 lowercase letters, digits and '-', starting with a letter, such as reviewer", name)
	}
	return MemberKey{Harness: who.Harness, Name: name}, nil
}

// MemberKey is a room's member, HARNESS/NAME, NAME being the NAME of a join
// with one or else the joining identity's session.
type MemberKey struct {
	Harness, Name string
}

// String returns the member as it is displayed, without a node.
func (k MemberKey) String() string { return Short(k.Harness, k.Name) }

// Full returns the member as HARNESS/NAME, its name in full.
func (k MemberKey) Full() string { return k.Harness + "/" + k.Name }

// ParseMember parses a room's member as a person names it to remove it,
// HARNESS/NAME, NAME being a name or a session, or the start of one.
func ParseMember(s string) (MemberKey, error) {
	harness, name, _ := strings.Cut(s, "/")
	if !ValidHarness(harness) || !ValidSession(name) {
		return MemberKey{}, Errorf(Invalid, "invalid member %q: want HARNESS/NAME, as agora room who lists members, such as codex/ops", s)
	}
	return MemberKey{Harness: harness, Name: name}, nil
}

// FindMember returns the member of a room, of its members, that k names, as
// api/cli.md's agora room leave --member says: k itself, if the room has it,
// else the one member of k's harness whose name k's is the start of, as
// agora room who shortens sessions, or, when several do, the one of them
// that agora room who shows as k. It returns k when none does, for the
// server to refuse, and fails when several do and none or several of them
// are shown as k.
func FindMember(room string, members []Member, k MemberKey) (MemberKey, error) {
	var starts []MemberKey
	var names []string
	for _, m := range members {
		mk := MemberKey{Harness: m.Harness, Name: m.Name}
		switch {
		case mk == k:
			return k, nil
		case m.Harness == k.Harness && StartsSession(k.Name, m.Name):
			starts = append(starts, mk)
			names = append(names, m.Name)
		}
	}
	switch len(starts) {
	case 0:
		return k, nil
	case 1:
		return starts[0], nil
	}
	if name, ok := OneSession(k.Name, names); ok {
		return MemberKey{Harness: k.Harness, Name: name}, nil
	}
	names = make([]string, len(starts))
	for i, m := range starts {
		names[i] = m.Full()
	}
	return k, Errorf(Invalid, "%s starts several members of room %s, %s: name one of them in full", k.Full(), room, strings.Join(names, ", "))
}

// Said is the member whose messages a message is: its author, as a member.
func (m Message) Said() MemberKey { return MemberKey{Harness: m.Harness, Name: m.Session} }

// Reaches reports whether a message by author with mentions reaches the
// member k, the room's members being members, as api/cli.md's Mentions in
// rooms says: @HARNESS every member of the harness, @HARNESS/PREFIX the
// member HARNESS/PREFIX if the room has it, else every member of the
// harness whose name PREFIX is the start of, and @all every member. A message
// never reaches its author.
func Reaches(author MemberKey, mentions []Mention, k MemberKey, members []MemberKey) bool {
	if author == k {
		return false
	}
	for _, m := range mentions {
		switch {
		case m.Harness == All:
			if m.Session == "" {
				return true
			}
		case m.Harness != k.Harness:
		case m.Session == "":
			return true
		case hasMember(members, MemberKey{m.Harness, m.Session}):
			if k.Name == m.Session {
				return true
			}
		case StartsSession(m.Session, k.Name):
			return true
		}
	}
	return false
}

func hasMember(members []MemberKey, k MemberKey) bool {
	for _, m := range members {
		if m == k {
			return true
		}
	}
	return false
}

// ForMember reports whether a message by author with mentions is one of the
// member k's unread ones, past its cursor: one that reaches it, or, with
// all, any message but its own. A message of the server's, whose author's
// harness is Agora, is for the members that its mentions name exactly, with
// all or without, as api/cli.md's The server's messages says.
func ForMember(author MemberKey, mentions []Mention, k MemberKey, members []MemberKey, all bool) bool {
	if author.Harness == Agora {
		return slices.Contains(mentions, Mention{Harness: k.Harness, Session: k.Name})
	}
	if all {
		return author != k
	}
	return Reaches(author, mentions, k, members)
}

// OneLine returns a failure's error as the server keeps it, as api/cli.md's
// Receipts says: each run of white space a single space, without leading and
// trailing ones, and cut to MaxErrorChars characters, the last being "…".
func OneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > MaxErrorChars {
		s = string(r[:MaxErrorChars-1]) + "…"
	}
	return s
}

// ParseMention parses a mention as Mention.String writes it.
func ParseMention(s string) Mention {
	harness, session, _ := strings.Cut(s, "/")
	return Mention{Harness: harness, Session: session}
}

// Room is a room, as api/cli.md's <room> shape.
type Room struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Creator string `json:"creator"`
	Created string `json:"created"`
	// Board is the board that it is bound to, empty if none.
	Board string `json:"board"`
	// Roster is its roster, HARNESS/NAME each, in its order, and Closed
	// when it was closed, nil while it is open.
	Roster []string `json:"roster"`
	Closed *string  `json:"closed"`
	// Messages, Members, and Present count its messages, the server's
	// included, its members, and those present.
	Messages int `json:"messages"`
	Members  int `json:"members"`
	Present  int `json:"present"`
	// LastActivity is the time of its newest message, or empty.
	LastActivity string `json:"last_activity"`
}

// NewRoom asks to create a room.
type NewRoom struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Board, unless empty, is the board that the room is bound to.
	Board string `json:"board,omitempty"`
	// Roster is the room's roster.
	Roster []string `json:"roster,omitempty"`
	Nonce  string   `json:"nonce,omitempty"`
}

// RoomBinding changes a room, as PATCH /api/rooms/ROOM: it binds it to
// Board, or to none when it is empty, gives it Roster, or none when it is
// empty, and closes it, or reopens it. A nil field leaves that as it is,
// and at least one is given.
type RoomBinding struct {
	Board  *string   `json:"board,omitempty"`
	Roster *[]string `json:"roster,omitempty"`
	Closed *bool     `json:"closed,omitempty"`
}

// ParseRoster checks a room's roster, as api/cli.md's Rosters says: each
// member HARNESS/NAME, NAME as agora room join --name takes it, and none
// twice. It returns the members in their order.
func ParseRoster(roster []string) ([]MemberKey, error) {
	out := make([]MemberKey, 0, len(roster))
	for _, s := range roster {
		harness, name, _ := strings.Cut(s, "/")
		if !ValidHarness(harness) || !ValidName(name) || harness == All || harness == Agora {
			return nil, Errorf(Invalid, "invalid roster member %q: want HARNESS/NAME, NAME as agora room join --name takes it, such as codex/gpt-a", s)
		}
		k := MemberKey{Harness: harness, Name: name}
		if slices.Contains(out, k) {
			return nil, Errorf(Invalid, "the roster has %s twice", s)
		}
		out = append(out, k)
	}
	return out, nil
}

// The deliveries of a member that agora room check reports.
const (
	CheckDelivered     = "delivered"
	CheckUntested      = "untested"
	CheckUndeliverable = "undeliverable"
)

// The claims of a member's name on the board that its room is bound to.
const (
	ClaimedCarrier = "carrier"
	ClaimedOther   = "other"
	ClaimedNone    = "none"
)

// Check is a member of a room as agora room check reports it, <check>.
type Check struct {
	Member   string   `json:"member"`
	Rostered bool     `json:"rostered"`
	Joined   bool     `json:"joined"`
	Present  bool     `json:"present"`
	Carrier  string   `json:"carrier"`
	Delivery string   `json:"delivery"`
	TopLevel bool     `json:"top_level"`
	Claimed  string   `json:"claimed"`
	Ready    bool     `json:"ready"`
	Failure  *Failure `json:"failure"`
	// Delivered is when a delivery to it last succeeded, which the text of
	// agora room check writes, and not part of <check>.
	Delivered string `json:"-"`
}

// Judge works out a check's top_level and ready from the rest, as
// api/cli.md's Rosters says, harness and session being the carrier's: a
// Claude Code subagent's carrier, whose session ends in a name, and one
// whose probe was refused, aren't top-level.
func (c *Check) Judge(harness, session string) {
	_, _, subagent := Subagent(session)
	refused := c.Failure != nil && c.Failure.Probe() && c.Delivery == CheckUndeliverable
	c.TopLevel = !c.Joined || !(harness == "claude-code" && subagent || refused)
	c.Ready = c.Joined && c.Present && c.Delivery != CheckUndeliverable && c.TopLevel && c.Claimed != ClaimedOther
}

// EventBody is the body of a board event that mentions members, about post
// id of board, by author, as it is displayed, and what happened to it,
// what, and about, its opening, as api/cli.md's Board events says.
func EventBody(mentions []MemberKey, board string, id int64, author, what, about string) string {
	return eventBody(mentions, board, id, author, what, about, "", fmt.Sprintf("agora show %d --board %s", id, board))
}

// OverdueBody is EventBody for overdue work, with the line of its
// assignees, as AssigneesLine writes it, and agora status's command in
// place of agora show's.
func OverdueBody(mentions []MemberKey, board string, id int64, author, what, about, assignees string) string {
	return eventBody(mentions, board, id, author, what, about, assignees+"\n", fmt.Sprintf("agora status %d --board %s", id, board))
}

// eventBody writes a board event's body, with lines between its first and
// its last, each ending with a newline, and show, the command that shows
// the post.
func eventBody(mentions []MemberKey, board string, id int64, author, what, about, lines, show string) string {
	var at []string
	for _, k := range mentions {
		at = append(at, "@"+k.Full())
	}
	return fmt.Sprintf("%s board %s: #%d by %s, %s · %s\n%s%s · if it needs an answer: agora reply %d --board %s",
		strings.Join(at, " "), board, id, author, what, about, lines, show, id, board)
}

// Message is a room's message, as api/cli.md's <message> shape.
type Message struct {
	Room string `json:"room"`
	ID   int64  `json:"id"`
	// Author, Harness, Session, and Node are as Post's: the member that
	// said it, or the identity that did, if it said it as itself.
	Author  string `json:"author"`
	Harness string `json:"harness"`
	Session string `json:"session"`
	Node    string `json:"node"`
	// Carrier is the member's carrier, displayed, or empty when the author
	// said it itself; Model the model that said it, or empty.
	Carrier string `json:"carrier"`
	Model   string `json:"model"`
	Created string `json:"created"`
	Body    string `json:"body"`
	// Mentions are the body's, as Mention.String writes them, all for @all,
	// or, for a message of the server's, the members that it is for, each
	// HARNESS/NAME in full.
	Mentions []string `json:"mentions"`
	// Kind is empty for what a member or an identity said, else
	// KindDelivery or KindBoard; Board, Post, and Version say what a board
	// event is about.
	Kind    string `json:"kind"`
	Board   string `json:"board"`
	Post    *int64 `json:"post"`
	Version *int64 `json:"version"`
}

// Server reports whether the server said the message itself.
func (m Message) Server() bool { return m.Harness == Agora }

// NewMessage asks to say a message.
type NewMessage struct {
	Body  string `json:"body"`
	Nonce string `json:"nonce,omitempty"`
}

// Member is a room's member, as api/cli.md's <member> shape.
type Member struct {
	Room string `json:"room"`
	// Member is the member as it is displayed, without a node, Harness its
	// harness, and Name the rest of it in full.
	Member  string `json:"member"`
	Harness string `json:"harness"`
	Name    string `json:"name"`
	// Carrier is its carrier, displayed, Session the carrier's session in
	// full, and Node the carrier's node.
	Carrier    string `json:"carrier"`
	Session    string `json:"session"`
	Node       string `json:"node"`
	Joined     string `json:"joined"`
	LastActive string `json:"last_active"`
	Present    bool   `json:"present"`
	Waiting    bool   `json:"waiting"`
	Cursor     int64  `json:"cursor"`
	// All says whether the latest request for its unread messages asked for
	// every message.
	All bool `json:"all"`
	// Delivered is when a delivery to it last succeeded, or empty;
	// Undeliverable whether it is; Failure its last failure, or nil, as
	// api/cli.md's Receipts says.
	Delivered     string   `json:"delivered"`
	Undeliverable bool     `json:"undeliverable"`
	Failure       *Failure `json:"failure"`
}

// Failure is a member's last failed delivery, as <member>'s failure.
type Failure struct {
	// Time is when it was reported, Error its error, one line, and Upto the
	// upto of the answer whose delivery failed, 0 for the probe.
	Time  string `json:"time"`
	Error string `json:"error"`
	Upto  int64  `json:"upto"`
	// Since is since when the member has been failing, empty once a
	// delivery succeeded after it.
	Since string `json:"since"`
}

// Probe reports whether the failure is the probe's.
func (f Failure) Probe() bool { return f.Upto == 0 }

// FailedRequest reports that a delivery to the member failed: Upto, which is
// required, is the upto of the answer whose delivery failed, 0 for the probe,
// and Error its error.
type FailedRequest struct {
	Upto  *int64 `json:"upto"`
	Error string `json:"error"`
}

// Receipt states and Receipts, as api/cli.md's <receipts> shape.
const (
	Delivered = "delivered"
	Pending   = "pending"
	Failed    = "failed"
)

// Receipts are a message's recipients' states for it.
type Receipts struct {
	Room     string    `json:"room"`
	ID       int64     `json:"id"`
	Pending  bool      `json:"pending"`
	Receipts []Receipt `json:"receipts"`
}

// Receipt is a recipient's state for a message.
type Receipt struct {
	Member  string   `json:"member"`
	State   string   `json:"state"`
	Present bool     `json:"present"`
	Waiting bool     `json:"waiting"`
	Cursor  int64    `json:"cursor"`
	Failure *Failure `json:"failure"`
}

// JoinRequest asks to join a room, with Name as --name.
type JoinRequest struct {
	Name string `json:"name,omitempty"`
}

// RoomUnreadRequest asks for a member's unread messages: All as --all, and
// Wait, unless it is 0, the most seconds to hold the request while there are
// none.
type RoomUnreadRequest struct {
	All  bool  `json:"all,omitempty"`
	Wait int64 `json:"wait,omitempty"`
}

// RoomUnread is a member's unread messages, as api/cli.md's <unread> shape.
type RoomUnread struct {
	Room   string `json:"room"`
	Member string `json:"member"`
	// Cursor is the member's cursor when the answer was made, and Upto the
	// id up to which the answer covers the room.
	Cursor   int64     `json:"cursor"`
	Upto     int64     `json:"upto"`
	Messages []Message `json:"messages"`
	Earlier  []Message `json:"earlier"`
}

// SeenRequest marks a member's messages delivered up to Upto, which is
// required.
type SeenRequest struct {
	Upto *int64 `json:"upto"`
}

// LogQuery asks for a room's messages: the first N after After, when it
// isn't nil, else the last N.
type LogQuery struct {
	After *int64
	N     int
}

// RoomActor is who a request acts as in a room: its identity, resolved to
// the member that it carries, and what comes with it.
type RoomActor struct {
	// Identity is the member, when the request acts as one, else the
	// request's identity.
	Identity
	// Member is true when Identity is a member of the room.
	Member bool
	// Carrier is the member's carrier's session, when the request acts as
	// a member; Model the model that writes, or empty.
	Carrier string
	Model   string
	// Holder is the carrier of a member that the request names from
	// another session, displayed: the request may then only read.
	Holder string
	// Displaced is the member, HARNESS/NAME in full, that another identity
	// took from the request's identity, until it joins the room again, and
	// TakenBy that identity, displayed.
	Displaced, TakenBy string
}

// Key returns the member that the actor is, when it is one.
func (a RoomActor) Key() MemberKey { return MemberKey{Harness: a.Harness, Name: a.Session} }

// MayAct returns an error of kind Forbidden if the actor names a member that
// another identity carries, as which it may only read.
func (a RoomActor) MayAct() error {
	if a.Holder != "" {
		return Errorf(Forbidden, "%s is carried by %s: only that session says, takes delivery, or leaves as it; this request may only read",
			a.Key(), a.Holder)
	}
	return nil
}

// Problems says why a member that a check reports isn't ready, each in a
// few words, as agora room check and the room's page write them, writing
// times with clock; it is empty for a ready one.
func (c Check) Problems(clock func(string) string) []string {
	if !c.Joined {
		return []string{"not joined"}
	}
	var out []string
	if !c.Present {
		out = append(out, "away")
	}
	if c.Delivery == CheckUndeliverable && c.Failure != nil {
		out = append(out, "undeliverable since "+clock(c.Failure.Since)+": "+c.Failure.Error)
	}
	if !c.TopLevel {
		if c.Failure != nil && c.Failure.Probe() && c.Delivery == CheckUndeliverable {
			out = append(out, "its harness refused the probe, as for a sub-agent's thread")
		} else {
			out = append(out, "a Claude Code subagent, which room messages can't wake")
		}
	}
	if c.Claimed == ClaimedOther {
		out = append(out, "another session claimed its name on the board")
	}
	return out
}
