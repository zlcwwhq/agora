package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// Rooms, their messages, and their members, as api/cli.md's Rooms says. A
// request's identity resolves, in a room, to the actor that it acts as: the
// member that it carries, a member that it names from that member's
// carrier's session, or itself.

// presentFor is how long a member stays present after its carrier's latest
// request to the room.
const presentFor = time.Minute

// presence is what the server keeps in memory of rooms' carriers: the
// requests that wait for their members' messages, and the time of each
// one's latest request to its room.
type presence struct {
	mu      sync.Mutex
	waiting map[string]int
	active  map[string]time.Time
}

func memberCarrierKey(room, harness, session string) string {
	return room + "\x00" + harness + "\x00" + session
}

// hold counts a request of a carrier that waits, until the function that it
// returns.
func (p *presence) hold(key string) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.waiting == nil {
		p.waiting = map[string]int{}
	}
	p.waiting[key]++
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.waiting[key]--; p.waiting[key] == 0 {
			delete(p.waiting, key)
		}
	}
}

// touch records a request of a carrier at now, and forgets those too old to
// count.
func (p *presence) touch(key string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active == nil {
		p.active = map[string]time.Time{}
	}
	for k, t := range p.active {
		if now.Sub(t) >= presentFor {
			delete(p.active, k)
		}
	}
	p.active[key] = now
}

// state reports whether a carrier waits, and whether it is present at now.
func (p *presence) state(key string, now time.Time) (waiting, present bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	waiting = p.waiting[key] > 0
	t, ok := p.active[key]
	return waiting, waiting || ok && now.Sub(t) < presentFor
}

// checkRoom fails unless the room exists.
func checkRoom(ctx context.Context, q querier, room string) error {
	_, err := roomClosed(ctx, q, room)
	return err
}

// roomClosed returns when the room was closed, empty while it is open, and
// fails unless it exists.
func roomClosed(ctx context.Context, q querier, room string) (string, error) {
	if err := post.CheckRoom(room); err != nil {
		return "", err
	}
	var closed string
	err := q.QueryRowContext(ctx, "SELECT closed FROM rooms WHERE id = ?", room).Scan(&closed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", post.NoRoom(room)
	}
	return closed, err
}

// checkOpen fails unless the room exists and is open, with an error of kind
// Gone for a closed one.
func checkOpen(ctx context.Context, q querier, room string) error {
	closed, err := roomClosed(ctx, q, room)
	if err == nil && closed != "" {
		err = post.Errorf(post.Gone, "room %s is closed: it takes no messages or members; agora rooms reopen %s opens it again", room, room)
	}
	return err
}

// CreateRoom creates a room. created is false when the request repeats the
// one that created the room, with its nonce, which created nothing.
func (s *Store) CreateRoom(ctx context.Context, who post.Identity, req post.NewRoom) (r post.Room, created bool, err error) {
	if err := post.CheckRoomIdentity(who); err != nil {
		return r, false, err
	}
	if err := post.CheckRoom(req.ID); err != nil {
		return r, false, err
	}
	title, err := post.BoardTitle(req.Title, req.ID)
	if err != nil {
		return r, false, err
	}
	if !post.ValidNonce(req.Nonce) {
		return r, false, post.Errorf(post.Invalid, "invalid nonce %q: want 1 to 128 ASCII letters, digits, '_' and '-'", req.Nonce)
	}
	if req.Board != "" {
		if err := post.CheckBoard(req.Board); err != nil {
			return r, false, err
		}
	}
	roster, err := post.ParseRoster(req.Roster)
	if err != nil {
		return r, false, err
	}
	var idem any
	if req.Nonce != "" {
		parts := []string{"room", who.Header(), req.Nonce, req.ID, title}
		if req.Board != "" || len(roster) > 0 {
			// As the key was before rooms had boards and rosters, without.
			parts = append(parts, req.Board)
		}
		if len(roster) > 0 {
			parts = append(parts, strings.Join(req.Roster, " "))
		}
		sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
		idem = hex.EncodeToString(sum[:])
	}
	var board any
	if req.Board != "" {
		board = req.Board
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if req.Board != "" {
			if err := checkBoard(ctx, tx, req.Board); err != nil {
				return err
			}
		}
		var taken sql.NullString
		err := tx.QueryRowContext(ctx, "SELECT idem FROM rooms WHERE id = ?", req.ID).Scan(&taken)
		switch {
		case err == nil && idem != nil && taken.Valid && taken.String == idem:
			// The request that created the room, sent again.
		case err == nil:
			return post.Errorf(post.Conflict, "room %q exists", req.ID)
		case !errors.Is(err, sql.ErrNoRows):
			return err
		default:
			if _, err := tx.ExecContext(ctx, "INSERT INTO rooms (id, title, created, harness, session, node, idem, board) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
				req.ID, title, s.stamp(), who.Harness, who.Session, who.Node, idem, board); err != nil {
				return err
			}
			if err := setRoster(ctx, tx, req.ID, roster); err != nil {
				return err
			}
			created = true
		}
		rs, err := s.rooms(ctx, tx, "WHERE r.id = ?", req.ID)
		if err == nil {
			r = rs[0]
		}
		return err
	})
	return r, created, err
}

// setRoster gives a room the roster, in place of the one that it had.
func setRoster(ctx context.Context, tx *sql.Tx, room string, roster []post.MemberKey) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM room_roster WHERE room = ?", room); err != nil {
		return err
	}
	for _, k := range roster {
		if _, err := tx.ExecContext(ctx, "INSERT INTO room_roster (room, harness, name) VALUES (?, ?, ?)", room, k.Harness, k.Name); err != nil {
			return err
		}
	}
	return nil
}

// rosterOf returns a room's roster, in its order.
func rosterOf(ctx context.Context, q querier, room string) ([]post.MemberKey, error) {
	rs, err := q.QueryContext(ctx, "SELECT harness, name FROM room_roster WHERE room = ? ORDER BY rowid", room)
	if err != nil {
		return nil, err
	}
	var out []post.MemberKey
	for rs.Next() {
		var k post.MemberKey
		if err := rs.Scan(&k.Harness, &k.Name); err != nil {
			_ = rs.Close()
			return nil, err
		}
		out = append(out, k)
	}
	return out, rs.Close()
}

// BindRoom changes a room, as api/cli.md's agora rooms set, agora rooms
// close, and agora rooms reopen say: binds it to a board, or to none, gives
// it a roster, or none, and closes or reopens it. Only its creator, matched
// by harness and session, and people may. Closing removes every member, so
// that their joins stop.
func (s *Store) BindRoom(ctx context.Context, who post.Identity, room string, req post.RoomBinding) (post.Room, error) {
	// Requests that wait for a closed room's messages answer that it is.
	defer s.roomWaits.notify()
	var out post.Room
	if req.Board == nil && req.Roster == nil && req.Closed == nil {
		return out, post.Errorf(post.Invalid, "changing a room needs board, a board's id or empty for none, roster, or closed")
	}
	if req.Board != nil && *req.Board != "" {
		if err := post.CheckBoard(*req.Board); err != nil {
			return out, err
		}
	}
	var roster []post.MemberKey
	if req.Roster != nil {
		var err error
		if roster, err = post.ParseRoster(*req.Roster); err != nil {
			return out, err
		}
	}
	if err := post.CheckRoomIdentity(who); err != nil {
		return out, err
	}
	what := "bind it to a board"
	switch {
	case req.Closed != nil && *req.Closed:
		what = "close it"
	case req.Closed != nil:
		what = "reopen it"
	case req.Roster != nil:
		what = "give it a roster"
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		closed, err := roomClosed(ctx, tx, room)
		if err != nil {
			return err
		}
		creator, ok, err := manages(ctx, tx, who, room)
		if err != nil {
			return err
		}
		if !ok {
			return post.Errorf(post.Forbidden, "only room %s's creator, %s, and people (%s/...) may %s, and %s is neither", room, creator, post.Person, what, who.Author())
		}
		if req.Board != nil {
			var bound any
			if board := *req.Board; board != "" {
				if err := checkBoard(ctx, tx, board); err != nil {
					return err
				}
				bound = board
			}
			if _, err := tx.ExecContext(ctx, "UPDATE rooms SET board = ? WHERE id = ?", bound, room); err != nil {
				return err
			}
		}
		if req.Roster != nil {
			if err := setRoster(ctx, tx, room, roster); err != nil {
				return err
			}
		}
		switch {
		case req.Closed == nil:
		case *req.Closed && closed == "":
			if err := s.closeRoom(ctx, tx, room); err != nil {
				return err
			}
		case !*req.Closed && closed != "":
			if _, err := tx.ExecContext(ctx, "UPDATE rooms SET closed = '' WHERE id = ?", room); err != nil {
				return err
			}
		}
		rs, err := s.rooms(ctx, tx, "WHERE r.id = ?", room)
		if err == nil {
			out = rs[0]
		}
		return err
	})
	return out, err
}

// closeRoom closes a room, removing every member, as api/cli.md's Closing
// says.
func (s *Store) closeRoom(ctx context.Context, tx *sql.Tx, room string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM room_members WHERE room = ?", room); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE rooms SET closed = ? WHERE id = ?", s.stamp(), room)
	return err
}

// Rooms returns every room, by last activity, newest first, then rooms
// without messages by id.
func (s *Store) Rooms(ctx context.Context) ([]post.Room, error) {
	return s.rooms(ctx, s.db, "")
}

func (s *Store) rooms(ctx context.Context, q querier, where string, args ...any) ([]post.Room, error) {
	rs, err := q.QueryContext(ctx, `SELECT r.id, r.title, r.created, r.harness, r.session, r.node, coalesce(r.board, ''), r.closed,
		(SELECT count(*) FROM room_messages m WHERE m.room = r.id),
		(SELECT count(*) FROM room_members b WHERE b.room = r.id),
		coalesce((SELECT m.created FROM room_messages m WHERE m.room = r.id ORDER BY m.n DESC LIMIT 1), ''),
		(SELECT max(m.pk) FROM room_messages m WHERE m.room = r.id) AS last
		FROM rooms r `+where+` ORDER BY last IS NULL, last DESC, r.id`, args...)
	if err != nil {
		return nil, err
	}
	out := []post.Room{}
	for rs.Next() {
		var r post.Room
		var harness, session, node, closed string
		var last sql.NullInt64
		if err := rs.Scan(&r.ID, &r.Title, &r.Created, &harness, &session, &node, &r.Board, &closed, &r.Messages, &r.Members, &r.LastActivity, &last); err != nil {
			_ = rs.Close()
			return nil, err
		}
		r.Creator = post.Author(harness, session, node)
		if closed != "" {
			r.Closed = &closed
		}
		out = append(out, r)
	}
	if err := rs.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		roster, err := rosterOf(ctx, q, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Roster = []string{}
		for _, k := range roster {
			out[i].Roster = append(out[i].Roster, k.Full())
		}
		ms, err := s.members(ctx, q, out[i].ID)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			if m.Present {
				out[i].Present++
			}
		}
	}
	return out, nil
}

// memberRow is a row of room_members.
type memberRow struct {
	harness, name, session, node string
	joined, lastActive           string
	cursor                       int64
	displaced                    string
	// start is the cursor that it joined with, and takesAll whether its
	// carrier's latest request for unread messages asked for every one.
	start    int64
	takesAll bool
	// Its receipts, as api/cli.md's Receipts says.
	lastDelivered, failed, failedError, failingSince string
	failedUpto                                       int64
}

func (m memberRow) key() post.MemberKey { return post.MemberKey{Harness: m.harness, Name: m.name} }

// undeliverable reports whether the member is, and probeFailed whether its
// failure is then the probe's, after which nothing delivers to it.
func (m memberRow) undeliverable() bool { return m.failingSince != "" }
func (m memberRow) probeFailed() bool   { return m.undeliverable() && m.failedUpto == 0 }

const memberSelect = `SELECT harness, name, session, node, joined, last_active, delivered, displaced,
	start, takes_all, last_delivered, failed, failed_upto, failed_error, failing_since FROM room_members `

func scanMember(sc scanner) (memberRow, error) {
	var m memberRow
	err := sc.Scan(&m.harness, &m.name, &m.session, &m.node, &m.joined, &m.lastActive, &m.cursor, &m.displaced,
		&m.start, &m.takesAll, &m.lastDelivered, &m.failed, &m.failedUpto, &m.failedError, &m.failingSince)
	return m, err
}

// memberWhere returns the member of a room that the condition selects, if
// any.
func memberWhere(ctx context.Context, q querier, room, cond string, args ...any) (memberRow, bool, error) {
	m, err := scanMember(q.QueryRowContext(ctx, memberSelect+"WHERE room = ? AND "+cond, append([]any{room}, args...)...))
	if errors.Is(err, sql.ErrNoRows) {
		return m, false, nil
	}
	return m, err == nil, err
}

// carried returns the member of a room that harness/session carries, if
// any.
func carried(ctx context.Context, q querier, room, harness, session string) (memberRow, bool, error) {
	return memberWhere(ctx, q, room, "harness = ? AND session = ?", harness, session)
}

// memberNamed returns the member harness/name of a room, if it has it.
func memberNamed(ctx context.Context, q querier, room, harness, name string) (memberRow, bool, error) {
	return memberWhere(ctx, q, room, "harness = ? AND name = ?", harness, name)
}

// roomActor resolves who, the identity of a request to a room, as
// api/cli.md's Members says, with what post.ViaOf(ctx) adds.
func roomActor(ctx context.Context, q querier, room string, who post.Identity) (post.RoomActor, error) {
	via := post.ViaOf(ctx)
	a := post.RoomActor{Identity: who, Model: via.Model}
	if who.IsZero() {
		return a, nil
	}
	m, carries, err := carried(ctx, q, room, who.Harness, who.Session)
	if err != nil {
		return a, err
	}
	if carries {
		a.Identity = post.Identity{Harness: m.harness, Session: m.name, Node: who.Node}
		a.Member, a.Carrier = true, who.Session
		return a, nil
	}
	m, named, err := memberNamed(ctx, q, room, who.Harness, who.Session)
	if err != nil {
		return a, err
	}
	if named {
		a.Member = true
		if via.Carrier != "" && via.Carrier == m.session {
			a.Carrier = m.session
		} else {
			a.Holder = post.Author(m.harness, m.session, m.node)
		}
		return a, nil
	}
	m, lost, err := memberWhere(ctx, q, room, "harness = ? AND displaced = ?", who.Harness, who.Session)
	if err != nil || !lost {
		return a, err
	}
	a.Displaced = m.harness + "/" + m.name
	a.TakenBy = post.Author(m.harness, m.session, m.node)
	return a, nil
}

// carrierKey returns the key of the actor's carrier in presence, if it acts
// as a member.
func (a roomAct) carrierKey() string {
	if !a.Member || a.Carrier == "" {
		return ""
	}
	return memberCarrierKey(a.room, a.Harness, a.Carrier)
}

// roomAct is an actor in its room.
type roomAct struct {
	post.RoomActor
	room string
}

// asMember resolves who in a room and returns the member that it acts as,
// failing as api/http.md's Rooms says if it carries none: with an error of
// kind Forbidden for a member that another session carries, Conflict if
// another identity took its member from it, and NotFound otherwise.
func asMember(ctx context.Context, q querier, room string, who post.Identity) (roomAct, memberRow, error) {
	if err := post.CheckRoomIdentity(who); err != nil {
		return roomAct{}, memberRow{}, err
	}
	if err := checkOpen(ctx, q, room); err != nil {
		return roomAct{}, memberRow{}, err
	}
	a, err := roomActor(ctx, q, room, who)
	if err != nil {
		return roomAct{}, memberRow{}, err
	}
	if err := a.MayAct(); err != nil {
		return roomAct{}, memberRow{}, err
	}
	act := roomAct{RoomActor: a, room: room}
	switch {
	case a.Member:
		m, _, err := memberNamed(ctx, q, room, a.Harness, a.Session)
		return act, m, err
	case a.Displaced != "":
		return act, memberRow{}, post.Errorf(post.Conflict, "this identity no longer carries %s in room %s: %s took it; %s takes it back",
			a.Displaced, room, a.TakenBy, rejoin(room, a.Displaced))
	}
	return act, memberRow{}, post.Errorf(post.NotFound, "%s carries no member of room %s: agora room join %s makes it one",
		who.Author(), room, room)
}

// rejoin returns the command that joins room as member, HARNESS/NAME.
func rejoin(room, member string) string {
	harness, name, _ := strings.Cut(member, "/")
	if harness == post.Person || !post.ValidName(name) {
		return "agora room join " + room
	}
	return "agora room join " + room + " --name " + name
}

// ResolveRoom returns the actor that who acts as in a room, and, for the
// carrier of a member, renews its last activity and its presence. A room
// that doesn't exist resolves who as itself.
func (s *Store) ResolveRoom(ctx context.Context, room string, who post.Identity) (post.RoomActor, error) {
	var a post.RoomActor
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkRoom(ctx, tx, room); err != nil {
			a = post.RoomActor{Identity: who, Model: post.ViaOf(ctx).Model}
			return nil
		}
		var err error
		if a, err = roomActor(ctx, tx, room, who); err != nil {
			return err
		}
		return s.renewMember(ctx, tx, roomAct{RoomActor: a, room: room})
	})
	return a, err
}

// renewMember renews the last activity and the presence of the member that
// the actor's carrier carries, if it acts as one.
func (s *Store) renewMember(ctx context.Context, q querier, a roomAct) error {
	key := a.carrierKey()
	if key == "" {
		return nil
	}
	s.presence.touch(key, s.clock())
	_, err := q.ExecContext(ctx, "UPDATE room_members SET last_active = ? WHERE room = ? AND harness = ? AND name = ? AND session = ?",
		s.stamp(), a.room, a.Harness, a.Session, a.Carrier)
	return err
}

// clock returns the time that presence counts by.
func (s *Store) clock() time.Time {
	if s.presenceNow != nil {
		return s.presenceNow()
	}
	return time.Now()
}

// Join makes who a member of a room, or req.Name's member of its harness, as
// api/cli.md's agora room join says. created says whether it joined anew,
// rather than carrying the member already or taking it over.
func (s *Store) Join(ctx context.Context, who post.Identity, room string, req post.JoinRequest) (out post.Member, created bool, err error) {
	// Requests that wait for messages wake once it is done: one of a
	// carrier that lost its member answers so.
	defer s.roomWaits.notify()
	k, err := post.MemberOf(who, req.Name)
	if err != nil {
		return out, false, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkOpen(ctx, tx, room); err != nil {
			return err
		}
		cur, carries, err := carried(ctx, tx, room, who.Harness, who.Session)
		if err != nil {
			return err
		}
		if carries && cur.name != k.Name {
			return post.Errorf(post.Invalid, "%s carries %s in room %s, and an identity carries at most one member of a room: agora room leave %s lets it go first",
				who.Author(), post.MemberKey{Harness: cur.harness, Name: cur.name}, room, room)
		}
		now := s.stamp()
		// The identity joins again: no member was taken from it since.
		if _, err := tx.ExecContext(ctx, "UPDATE room_members SET displaced = '' WHERE room = ? AND harness = ? AND displaced = ?",
			room, who.Harness, who.Session); err != nil {
			return err
		}
		m, exists, err := memberNamed(ctx, tx, room, k.Harness, k.Name)
		switch {
		case err != nil:
			return err
		case exists && m.session == who.Session:
			_, err = tx.ExecContext(ctx, "UPDATE room_members SET node = ?, last_active = ? WHERE room = ? AND harness = ? AND name = ?",
				who.Node, now, room, k.Harness, k.Name)
		case exists:
			// A takeover: the receipts were the earlier carrier's, and its
			// failing streak ends without telling anyone.
			_, err = tx.ExecContext(ctx, `UPDATE room_members SET session = ?, node = ?, last_active = ?, displaced = ?,
				last_delivered = '', failed = '', failed_upto = 0, failed_error = '', failing_since = ''
				WHERE room = ? AND harness = ? AND name = ?`,
				who.Session, who.Node, now, m.session, room, k.Harness, k.Name)
			if err == nil {
				err = forgetTold(ctx, tx, room, k)
			}
		default:
			_, err = tx.ExecContext(ctx, `INSERT INTO room_members (room, harness, name, session, node, joined, last_active, delivered, start)
				SELECT ?, ?, ?, ?, ?, ?, ?, last_n, last_n FROM rooms WHERE id = ?`, room, k.Harness, k.Name, who.Session, who.Node, now, now, room)
			created = true
		}
		if err != nil {
			return err
		}
		s.presence.touch(memberCarrierKey(room, k.Harness, who.Session), s.clock())
		m, _, err = memberNamed(ctx, tx, room, k.Harness, k.Name)
		if err != nil {
			return err
		}
		out = s.memberInfo(room, m)
		return nil
	})
	return out, created, err
}

// Leave removes the member that who carries in a room, with its cursor.
func (s *Store) Leave(ctx context.Context, who post.Identity, room string) (post.Member, error) {
	// A request that waits for the member's messages answers that it left.
	defer s.roomWaits.notify()
	var out post.Member
	err := s.tx(ctx, func(tx *sql.Tx) error {
		_, m, err := asMember(ctx, tx, room, who)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM room_members WHERE room = ? AND harness = ? AND name = ?", room, m.harness, m.name); err != nil {
			return err
		}
		out = s.memberInfo(room, m)
		return nil
	})
	return out, err
}

// RemoveMember removes the member k of a room, whoever carries it, with its
// cursor, as if its carrier had left, as api/cli.md's agora room leave
// --member says: who must be a person or the room's creator, or it fails
// with an error of kind Forbidden, whatever the member.
func (s *Store) RemoveMember(ctx context.Context, who post.Identity, room string, k post.MemberKey) (post.Member, error) {
	// A request that waits for the member's messages answers that it is
	// gone.
	defer s.roomWaits.notify()
	var out post.Member
	if err := post.CheckRoomIdentity(who); err != nil {
		return out, err
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkRoom(ctx, tx, room); err != nil {
			return err
		}
		creator, ok, err := manages(ctx, tx, who, room)
		if err != nil {
			return err
		}
		if !ok {
			return post.Errorf(post.Forbidden, "only people (%s/...) remove a room's members, and room %s's creator, %s; %s is neither: agora room leave %s lets the member that it carries go",
				post.Person, room, creator, who.Author(), room)
		}
		m, ok, err := memberNamed(ctx, tx, room, k.Harness, k.Name)
		if err != nil {
			return err
		}
		if !ok {
			return post.Errorf(post.NotFound, "room %s has no member %s: agora room who %s lists its members", room, k.Full(), room)
		}
		out = s.memberInfo(room, m)
		return removeMember(ctx, tx, room, m)
	})
	return out, err
}

// removeMember removes the member m of a room, with its cursor.
func removeMember(ctx context.Context, tx *sql.Tx, room string, m memberRow) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM room_members WHERE room = ? AND harness = ? AND name = ?", room, m.harness, m.name)
	return err
}

// manages reports whether who is a person or the room's creator, matched by
// harness and session, who alone manage the room, and returns the creator as
// errors write it.
func manages(ctx context.Context, q querier, who post.Identity, room string) (creator string, ok bool, err error) {
	var harness, session string
	if err := q.QueryRowContext(ctx, "SELECT harness, session FROM rooms WHERE id = ?", room).Scan(&harness, &session); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, post.NoRoom(room)
		}
		return "", false, err
	}
	creator = post.Short(harness, session)
	return creator, who.IsPerson() || (who.Harness == harness && who.Session == session), nil
}

// Members returns a room's members, in the order in which they joined.
func (s *Store) Members(ctx context.Context, room string) ([]post.Member, error) {
	var out []post.Member
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkRoom(ctx, tx, room); err != nil {
			return err
		}
		var err error
		out, err = s.members(ctx, tx, room)
		return err
	})
	return out, err
}

func (s *Store) members(ctx context.Context, q querier, room string) ([]post.Member, error) {
	rs, err := q.QueryContext(ctx, memberSelect+"WHERE room = ? ORDER BY rowid", room)
	if err != nil {
		return nil, err
	}
	out := []post.Member{}
	for rs.Next() {
		m, err := scanMember(rs)
		if err != nil {
			_ = rs.Close()
			return nil, err
		}
		out = append(out, s.memberInfo(room, m))
	}
	return out, rs.Close()
}

// memberInfo returns a member's <member>.
func (s *Store) memberInfo(room string, m memberRow) post.Member {
	waiting, present := s.presence.state(memberCarrierKey(room, m.harness, m.session), s.clock())
	return post.Member{
		Room: room, Member: post.Short(m.harness, m.name), Harness: m.harness, Name: m.name,
		Carrier: post.Author(m.harness, m.session, m.node), Session: m.session, Node: m.node,
		Joined: m.joined, LastActive: m.lastActive, Present: present, Waiting: waiting, Cursor: m.cursor,
		All: m.takesAll, Delivered: m.lastDelivered, Undeliverable: m.undeliverable(), Failure: m.failure(),
	}
}

// failure returns the member's last failure, or nil.
func (m memberRow) failure() *post.Failure {
	if m.failed == "" {
		return nil
	}
	return &post.Failure{Time: m.failed, Error: m.failedError, Upto: m.failedUpto, Since: m.failingSince}
}

// memberKeys returns the members of a room, as mentions reach them.
func memberKeys(ctx context.Context, q querier, room string) ([]post.MemberKey, error) {
	rs, err := q.QueryContext(ctx, "SELECT harness, name FROM room_members WHERE room = ? ORDER BY rowid", room)
	if err != nil {
		return nil, err
	}
	var out []post.MemberKey
	for rs.Next() {
		var k post.MemberKey
		if err := rs.Scan(&k.Harness, &k.Name); err != nil {
			_ = rs.Close()
			return nil, err
		}
		out = append(out, k)
	}
	return out, rs.Close()
}

// Say says a message in a room, as the member that who carries there, or
// else as who. created is false when the request repeats an earlier one's
// nonce, which said nothing.
func (s *Store) Say(ctx context.Context, who post.Identity, room string, req post.NewMessage) (out post.Message, created bool, err error) {
	// Requests that wait for messages wake once it is done, whatever it did.
	defer s.roomWaits.notify()
	if err := post.CheckRoomIdentity(who); err != nil {
		return out, false, err
	}
	body, err := post.Body(req.Body)
	if err != nil {
		return out, false, err
	}
	if strings.TrimSpace(body) == "" {
		return out, false, post.Errorf(post.Invalid, "a message needs a body")
	}
	if !post.ValidNonce(req.Nonce) {
		return out, false, post.Errorf(post.Invalid, "invalid nonce %q: want 1 to 128 ASCII letters, digits, '_' and '-'", req.Nonce)
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkOpen(ctx, tx, room); err != nil {
			return err
		}
		a, err := roomActor(ctx, tx, room, who)
		if err != nil {
			return err
		}
		if err := a.MayAct(); err != nil {
			return err
		}
		var idem any
		if req.Nonce != "" {
			sum := sha256.Sum256([]byte(strings.Join([]string{"message", room, who.Header(), req.Nonce, body}, "\x00")))
			key := hex.EncodeToString(sum[:])
			ms, err := s.messages(ctx, tx, "WHERE m.idem = ?", key)
			if err != nil {
				return err
			}
			if len(ms) > 0 {
				out = ms[0]
				return nil
			}
			idem = key
		}
		var n int64
		if err := tx.QueryRowContext(ctx, "UPDATE rooms SET last_n = last_n + 1 WHERE id = ? RETURNING last_n", room).Scan(&n); err != nil {
			return err
		}
		carrier := ""
		if a.Member && a.Carrier != a.Session {
			carrier = a.Carrier
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO room_messages (room, n, harness, session, node, carrier, model, created, body, idem)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, room, n, a.Harness, a.Session, a.Node, carrier, a.Model, s.stamp(), body, idem)
		if err != nil {
			return err
		}
		pk, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for i, m := range post.Mentions(body) {
			if _, err := tx.ExecContext(ctx, "INSERT INTO room_mentions (message, pos, harness, session) VALUES (?, ?, ?, ?)", pk, i, m.Harness, m.Session); err != nil {
				return err
			}
		}
		ms, err := s.messages(ctx, tx, "WHERE m.pk = ?", pk)
		if err != nil {
			return err
		}
		out, created = ms[0], true
		return s.tellProbeFailed(ctx, tx, room, out)
	})
	return out, created, err
}

// messageSelect selects the columns that messages reads, of room_messages as
// m.
const messageSelect = `SELECT m.pk, m.room, m.n, m.harness, m.session, m.node, m.carrier, m.model, m.created, m.body,
	m.kind, coalesce(m.board, ''), m.post, m.version FROM room_messages m `

// messages returns the messages that a query of messageSelect selects, with
// their mentions.
func (s *Store) messages(ctx context.Context, q querier, where string, args ...any) ([]post.Message, error) {
	rs, err := q.QueryContext(ctx, messageSelect+where, args...)
	if err != nil {
		return nil, err
	}
	var pks []int64
	out := []post.Message{}
	for rs.Next() {
		var pk int64
		var m post.Message
		var carrier string
		var postID, version sql.NullInt64
		if err := rs.Scan(&pk, &m.Room, &m.ID, &m.Harness, &m.Session, &m.Node, &carrier, &m.Model, &m.Created, &m.Body,
			&m.Kind, &m.Board, &postID, &version); err != nil {
			_ = rs.Close()
			return nil, err
		}
		if postID.Valid {
			m.Post = &postID.Int64
		}
		if version.Valid {
			m.Version = &version.Int64
		}
		m.Author = post.Author(m.Harness, m.Session, m.Node)
		if m.Server() {
			// The server's messages have no node, so no @.
			m.Author = post.Short(m.Harness, m.Session)
		}
		if carrier != "" {
			m.Carrier = post.Author(m.Harness, carrier, m.Node)
		}
		pks = append(pks, pk)
		out = append(out, m)
	}
	if err := rs.Close(); err != nil {
		return nil, err
	}
	for i, pk := range pks {
		ms, err := column[string](ctx, q, "SELECT CASE WHEN session = '' THEN harness ELSE harness || '/' || session END FROM room_mentions WHERE message = ? ORDER BY pos", pk)
		if err != nil {
			return nil, err
		}
		out[i].Mentions = ms
	}
	return out, nil
}

// Messages returns a room's messages, in the order of their ids: the last
// q.N, or the first q.N after q.After.
func (s *Store) Messages(ctx context.Context, room string, q post.LogQuery) ([]post.Message, error) {
	if q.N < 1 {
		return nil, post.Errorf(post.Invalid, "invalid n %d: want a number of at least 1", q.N)
	}
	if q.After != nil && *q.After < 0 {
		return nil, post.Errorf(post.Invalid, "invalid after %d: want a message's id, or 0 for the room's first", *q.After)
	}
	var out []post.Message
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkRoom(ctx, tx, room); err != nil {
			return err
		}
		var err error
		if q.After != nil {
			out, err = s.messages(ctx, tx, "WHERE m.room = ? AND m.n > ? ORDER BY m.n LIMIT ?", room, *q.After, q.N)
			return err
		}
		out, err = s.messages(ctx, tx, "WHERE m.room = ? AND m.n > (SELECT last_n FROM rooms WHERE id = ?) - ? ORDER BY m.n", room, room, q.N)
		return err
	})
	return out, err
}

// WaitMessages returns a room's first n messages after message after, as
// Messages does, waiting up to wait for there to be some: woken by what is
// said, it reads the room again only then. It returns none once the time is
// up, or once ctx is done, even while it reads: the request is gone, or the
// server shuts down. It only reads, so that it makes no member present nor
// moves a cursor.
func (s *Store) WaitMessages(ctx context.Context, room string, after int64, n int, wait time.Duration) ([]post.Message, error) {
	over := time.NewTimer(wait)
	defer over.Stop()
	for {
		changed := s.roomWaits.changes()
		ms, err := s.Messages(ctx, room, post.LogQuery{After: &after, N: n})
		if requestGone(ctx, err) {
			return []post.Message{}, nil
		}
		if err != nil || len(ms) > 0 {
			return ms, err
		}
		select {
		case <-changed:
		case <-over.C:
			return ms, nil
		case <-ctx.Done():
			return ms, nil
		}
	}
}

// RoomUnread returns the unread messages of the member that who carries in
// a room, with their context, as api/cli.md's Delivery says, marking
// nothing. With req.Wait, it waits for them.
func (s *Store) RoomUnread(ctx context.Context, who post.Identity, room string, req post.RoomUnreadRequest) (post.RoomUnread, error) {
	if req.Wait < 0 || req.Wait > int64(post.MaxWait/time.Second) {
		return post.RoomUnread{}, post.Errorf(post.Invalid, "invalid wait %d: want 0 to %d seconds", req.Wait, int64(post.MaxWait/time.Second))
	}
	if req.Wait > 0 {
		return s.roomWait(ctx, who, room, req)
	}
	u, _, err := s.roomUnread(ctx, who, room, req.All)
	return u, err
}

// roomWait is RoomUnread with req.Wait: it returns what RoomUnread would
// once there is something, or nothing once req.Wait seconds are over or ctx
// is done, even while it reads or renews. While it waits, its member is
// waiting and present, and its last activity is renewed.
func (s *Store) roomWait(ctx context.Context, who post.Identity, room string, req post.RoomUnreadRequest) (post.RoomUnread, error) {
	over := time.NewTimer(time.Duration(req.Wait) * time.Second)
	defer over.Stop()
	renew := time.NewTicker(renewEvery)
	defer renew.Stop()
	var carrier string
	release := func() {}
	defer func() { release() }()
	for {
		changed := s.roomWaits.changes()
		u, a, err := s.roomUnread(ctx, who, room, req.All)
		if requestGone(ctx, err) {
			return post.RoomUnread{Room: room, Messages: []post.Message{}, Earlier: []post.Message{}}, nil
		}
		if err != nil || len(u.Messages) > 0 {
			return u, err
		}
		if key := a.carrierKey(); key != carrier {
			release()
			release, carrier = func() {}, key
			if key != "" {
				release = s.presence.hold(key)
			}
		}
		select {
		case <-changed:
		case <-renew.C:
			err := s.tx(ctx, func(tx *sql.Tx) error { return s.renewMember(ctx, tx, a) })
			if requestGone(ctx, err) {
				return u, nil
			}
			if err != nil {
				return u, err
			}
		case <-over.C:
			if err := s.tx(ctx, func(tx *sql.Tx) error { return s.renewMember(ctx, tx, a) }); err != nil && !requestGone(ctx, err) {
				return u, err
			}
			return u, nil
		case <-ctx.Done():
			return u, nil
		}
	}
}

// batch is how many messages the store reads at a time while it looks for
// those for a member.
const batch = 200

// roomUnread is RoomUnread without waiting, and returns the actor that who
// acts as.
func (s *Store) roomUnread(ctx context.Context, who post.Identity, room string, all bool) (post.RoomUnread, roomAct, error) {
	out := post.RoomUnread{Room: room, Messages: []post.Message{}, Earlier: []post.Message{}}
	var a roomAct
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var m memberRow
		var err error
		if a, m, err = asMember(ctx, tx, room, who); err != nil {
			return err
		}
		k := m.key()
		out.Member, out.Cursor = k.String(), m.cursor
		if m.takesAll != all {
			if _, err := tx.ExecContext(ctx, "UPDATE room_members SET takes_all = ? WHERE room = ? AND harness = ? AND name = ?", all, room, m.harness, m.name); err != nil {
				return err
			}
		}
		members, err := memberKeys(ctx, tx, room)
		if err != nil {
			return err
		}
		forMember := func(msg post.Message) bool {
			return post.ForMember(msg.Said(), messageMentions(msg), k, members, all)
		}
		if err := tx.QueryRowContext(ctx, "SELECT last_n FROM rooms WHERE id = ?", room).Scan(&out.Upto); err != nil {
			return err
		}
		for after := m.cursor; len(out.Messages) < post.MaxRoomUnread; {
			ms, err := s.messages(ctx, tx, "WHERE m.room = ? AND m.n > ? ORDER BY m.n LIMIT ?", room, after, batch)
			if err != nil {
				return err
			}
			if len(ms) == 0 {
				break
			}
			for _, msg := range ms {
				if forMember(msg) {
					out.Messages = append(out.Messages, msg)
				}
				if len(out.Messages) == post.MaxRoomUnread {
					out.Upto = msg.ID
					break
				}
			}
			after = ms[len(ms)-1].ID
		}
		if len(out.Messages) == 0 || all {
			return nil
		}
		// The context: the last messages before the first unread one that
		// are neither for the member, nor its own, nor the server's, after
		// its cursor, so that each is context at most once; until the cursor
		// first moved after the member joined, also from before it.
		after := m.cursor
		if m.cursor <= m.start {
			after = 0
		}
		for before := out.Messages[0].ID; len(out.Earlier) < post.MaxEarlier; {
			ms, err := s.messages(ctx, tx, "WHERE m.room = ? AND m.n < ? AND m.n > ? ORDER BY m.n DESC LIMIT ?", room, before, after, batch)
			if err != nil {
				return err
			}
			if len(ms) == 0 {
				break
			}
			for _, msg := range ms {
				if msg.Said() != k && !msg.Server() && !forMember(msg) && len(out.Earlier) < post.MaxEarlier {
					out.Earlier = append(out.Earlier, msg)
				}
			}
			before = ms[len(ms)-1].ID
		}
		slices.Reverse(out.Earlier)
		return nil
	})
	return out, a, err
}

// messageMentions returns a message's mentions.
func messageMentions(m post.Message) []post.Mention {
	out := make([]post.Mention, len(m.Mentions))
	for i, s := range m.Mentions {
		out[i] = post.ParseMention(s)
	}
	return out
}

// Seen moves the cursor of the member that who carries in a room to
// req.Upto, never back, as api/cli.md's Delivery says, and records a delivery
// that succeeded, which ends the member's failing streak, as its Receipts
// says.
func (s *Store) Seen(ctx context.Context, who post.Identity, room string, req post.SeenRequest) (post.Member, error) {
	// Requests that wait for receipts, or for the notices that the end of a
	// streak says, wake once it is done.
	defer s.roomWaits.notify()
	var out post.Member
	if req.Upto == nil {
		return out, post.Errorf(post.Invalid, "seen needs upto, the upto of the unread messages that were delivered")
	}
	upto := *req.Upto
	err := s.tx(ctx, func(tx *sql.Tx) error {
		_, m, err := asMember(ctx, tx, room, who)
		if err != nil {
			return err
		}
		var last int64
		if err := tx.QueryRowContext(ctx, "SELECT last_n FROM rooms WHERE id = ?", room).Scan(&last); err != nil {
			return err
		}
		if upto < 0 || upto > last {
			return post.Errorf(post.Invalid, "invalid upto %d: want 0 to %d, the room's newest message", upto, last)
		}
		if err := handleEvents(ctx, tx, room, m, m.cursor, upto); err != nil {
			return err
		}
		m.cursor = max(m.cursor, upto)
		m.lastDelivered = s.stamp()
		if m.undeliverable() {
			if err := s.endStreak(ctx, tx, room, m); err != nil {
				return err
			}
			m.failingSince = ""
		}
		if _, err := tx.ExecContext(ctx, "UPDATE room_members SET delivered = ?, last_delivered = ?, failing_since = '' WHERE room = ? AND harness = ? AND name = ?",
			m.cursor, m.lastDelivered, room, m.harness, m.name); err != nil {
			return err
		}
		out = s.memberInfo(room, m)
		return nil
	})
	return out, err
}
