package post

import "strings"

// Rooms, apart from boards, as api/cli.md's Rooms says: their shapes, and
// the rules that need no database.

// All is the harness that @all names, every member of a room, which rooms
// therefore refuse as an identity's.
const All = "all"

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
	if who.Harness == All {
		return Errorf(Invalid, "rooms refuse the harness %s, which @%s names: every member of a room", All, All)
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
// all, any message but its own.
func ForMember(author MemberKey, mentions []Mention, k MemberKey, members []MemberKey, all bool) bool {
	if all {
		return author != k
	}
	return Reaches(author, mentions, k, members)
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
	// Messages, Members, and Present count its messages, its members, and
	// those present.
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
	Nonce string `json:"nonce,omitempty"`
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
	// Mentions are the body's, as Mention.String writes them, all for @all.
	Mentions []string `json:"mentions"`
}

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
