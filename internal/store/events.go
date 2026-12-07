package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/zlcwwhq/agora/internal/post"
)

// Board events in the rooms bound to a board, as api/cli.md's Board events
// says.

// eventRef is what a board event is about: post n of board, its version,
// as history numbers them, and its edit_n when the event was said.
type eventRef struct {
	board         string
	post, version int64
	editN         int64
}

// readerOf returns the reader on board of a room's member m: the board's
// name of m's harness and name, else the name that m's carrier carries or
// that adopted it, else the carrier itself.
func readerOf(ctx context.Context, q querier, board string, m memberRow) (post.Actor, error) {
	asName := func(name string) (post.Actor, error) {
		a := post.Actor{Identity: post.Identity{Harness: m.harness, Session: name, Node: m.node}, Name: true}
		var err error
		a.Adopted, err = adoptedBy(ctx, q, board, m.harness, name)
		return a, err
	}
	if named, err := isName(ctx, q, board, m.harness, m.name); err != nil || named {
		if err != nil {
			return post.Actor{}, err
		}
		return asName(m.name)
	}
	c, carries, err := currentClaim(ctx, q, board, m.harness, m.session)
	if err != nil {
		return post.Actor{}, err
	}
	if carries {
		return asName(c.name)
	}
	by, err := adopter(ctx, q, board, m.harness, m.session)
	if err != nil {
		return post.Actor{}, err
	}
	if by != "" {
		return asName(strings.TrimPrefix(by, m.harness+"/"))
	}
	return post.Actor{Identity: post.Identity{Harness: m.harness, Session: m.session, Node: m.node}}, nil
}

// forReaderSQL is the condition that p is for the reader r, as rule 1 of
// Board events says: not r's own, and replying to a post of r's or to one
// with an assignee mark that names r, mentioning r, or in a thread that r
// started; for the room's creator's member, also in any thread that holds a
// post of r's.
func forReaderSQL(r post.Actor, creator bool) (string, []any) {
	ownO, ownArgs := ownSQL(r, "o")
	mentions, mentionArgs := mentionsMeSQL(r)
	assigned, assignArgs := assignsSQL(r, "k")
	or := []string{
		"EXISTS (SELECT 1 FROM posts o WHERE o.pk = p.reply_to AND " + ownO + ")",
		"EXISTS (SELECT 1 FROM marks k WHERE k.post = p.reply_to AND " + assigned + ")",
		"EXISTS (SELECT 1 FROM posts o WHERE o.pk = coalesce(p.thread, p.pk) AND " + ownO + ")",
		mentions,
	}
	args := append(append(append(append([]any{}, ownArgs...), assignArgs...), ownArgs...), mentionArgs...)
	if creator {
		or = append(or, "EXISTS (SELECT 1 FROM posts o WHERE (o.pk = coalesce(p.thread, p.pk) OR o.thread = coalesce(p.thread, p.pk)) AND "+ownO+")")
		args = append(args, ownArgs...)
	}
	own, ownP := ownSQL(r, "p")
	return "NOT " + own + " AND (" + strings.Join(or, " OR ") + ")", append(ownP, args...)
}

// newPostSQL is the condition that the new post p is for the reader r: by
// rule 1, or, for the room's creator's member, as a new thread that isn't
// r's own, by rule 3.
func newPostSQL(r post.Actor, creator bool) (string, []any) {
	cond, args := forReaderSQL(r, creator)
	if !creator {
		return cond, args
	}
	own, ownArgs := ownSQL(r, "p")
	return "((" + cond + ") OR (p.thread IS NULL AND NOT " + own + "))", append(args, ownArgs...)
}

// newVersionSQL is the condition that a new version of p concerns the
// reader r, by rule 2: p is r's own, or for r by rule 1, or r replied to
// it, votes on it, or gave a mark, not one that ended, whose value it is,
// or has a post with such a mark, or p has an assignee mark that names r.
func newVersionSQL(r post.Actor, creator bool) (string, []any) {
	ownP, ownPArgs := ownSQL(r, "p")
	ownO, ownOArgs := ownSQL(r, "o")
	forR, forArgs := forReaderSQL(r, creator)
	sessions := r.Sessions()
	byR := func(alias string) (string, []any) {
		args := []any{r.Harness}
		for _, s := range sessions {
			args = append(args, s)
		}
		return alias + ".harness = ? AND " + alias + ".session IN " + inList(len(sessions)), args
	}
	voted, votedArgs := byR("v")
	gave, gaveArgs := byR("c")
	assigned, assignArgs := assignsSQL(r, "k")
	or := []string{
		ownP,
		"(" + forR + ")",
		"EXISTS (SELECT 1 FROM posts o WHERE o.reply_to = p.pk AND " + ownO + ")",
		"EXISTS (SELECT 1 FROM votes v WHERE v.post = p.pk AND " + voted + ")",
		"EXISTS (SELECT 1 FROM marks k JOIN changes c ON c.id = k.given WHERE k.target = p.pk AND k.ended IS NULL AND (" + gave +
			" OR EXISTS (SELECT 1 FROM posts o WHERE o.pk = k.post AND " + ownO + ")))",
		"EXISTS (SELECT 1 FROM marks k WHERE k.post = p.pk AND " + assigned + ")",
	}
	var args []any
	for _, a := range [][]any{ownPArgs, forArgs, ownOArgs, votedArgs, gaveArgs, ownOArgs, assignArgs} {
		args = append(args, a...)
	}
	return "(" + strings.Join(or, " OR ") + ")", args
}

// boardEvent is a board event to say, about the post p of a board: a new
// post, without an editor, or a version made by editor.
type boardEvent struct {
	editor  *post.Actor
	version int64
	// changed says what a version changed: new title, new body, or new
	// title and body.
	changed string
}

// sayBoardEvents says ev, about post n of board, in each room bound to the
// board that has members that it is for, mentioning each of them, as
// api/cli.md's Board events says. The caller wakes the requests that wait
// for rooms' messages once its transaction is done.
func (s *Store) sayBoardEvents(ctx context.Context, tx *sql.Tx, board string, n int64, ev boardEvent) error {
	e := spoken{version: ev.version}
	if ev.editor != nil {
		e.what = fmt.Sprintf("version %d by %s, %s", ev.version, post.Short(ev.editor.Harness, ev.editor.Session), ev.changed)
	}
	return s.sayEvent(ctx, tx, board, n, e, func(room string, pk int64, m memberRow, creator bool) (bool, error) {
		return s.eventFor(ctx, tx, board, room, pk, m, creator, ev)
	})
}

// spoken is what a board event says of its post: its version, 0 for its
// latest, and WHAT, which is worked out for a new post if it is empty, and,
// for overdue work, the line of its assignees, which makes it one.
type spoken struct {
	version   int64
	what      string
	assignees string
}

// sayEvent says e, about post n of board, in each room bound to the board
// that has members that isFor says it is for, given the post's key and
// whether the member is the room's creator's member, mentioning each of
// them.
func (s *Store) sayEvent(ctx context.Context, tx *sql.Tx, board string, n int64, e spoken, isFor func(room string, pk int64, m memberRow, creator bool) (bool, error)) error {
	type bound struct{ id, harness, session string }
	rs, err := tx.QueryContext(ctx, "SELECT id, harness, session FROM rooms WHERE board = ? AND closed = '' ORDER BY id", board)
	if err != nil {
		return err
	}
	var rooms []bound
	for rs.Next() {
		var b bound
		if err := rs.Scan(&b.id, &b.harness, &b.session); err != nil {
			_ = rs.Close()
			return err
		}
		rooms = append(rooms, b)
	}
	if err := rs.Close(); err != nil || len(rooms) == 0 {
		return err
	}
	r, err := get(ctx, tx, board, n)
	if err != nil {
		return err
	}
	var editN int64
	if err := tx.QueryRowContext(ctx, "SELECT edit_n FROM posts WHERE pk = ?", r.pk).Scan(&editN); err != nil {
		return err
	}
	p := r.Post
	author := post.Short(p.Harness, p.Session)
	what := e.what
	switch {
	case what != "":
	case p.IsRoot():
		what = "new thread"
	case p.ReplyTo != nil:
		what = fmt.Sprintf("reply to #%d", *p.ReplyTo)
	default:
		what = "reply"
	}
	about := post.Opening(p.Body)
	if p.IsRoot() {
		about = post.Opening(p.Title)
	}
	version := e.version
	if version == 0 {
		version = int64(p.Versions)
	}
	ref := &eventRef{board: board, post: n, version: version, editN: editN}
	for _, room := range rooms {
		members, err := roomMembers(ctx, tx, room.id)
		if err != nil {
			return err
		}
		var for_ []post.MemberKey
		for _, m := range members {
			ok, err := isFor(room.id, r.pk, m, m.harness == room.harness && m.session == room.session)
			if err != nil {
				return err
			}
			if ok {
				for_ = append(for_, m.key())
			}
		}
		if len(for_) == 0 {
			continue
		}
		body := post.EventBody(for_, board, n, author, what, about)
		if e.assignees != "" {
			body = post.OverdueBody(for_, board, n, author, what, about, e.assignees)
		}
		if err := s.sayServer(ctx, tx, room.id, post.KindBoard, body, for_, ref); err != nil {
			return err
		}
	}
	return nil
}

// eventFor reports whether ev, about the post pk of board, is for the
// member m of room, creator saying whether m is the room's creator's
// member.
func (s *Store) eventFor(ctx context.Context, tx *sql.Tx, board, room string, pk int64, m memberRow, creator bool, ev boardEvent) (bool, error) {
	r, err := readerOf(ctx, tx, board, m)
	if err != nil {
		return false, err
	}
	cond, args := newPostSQL(r, creator)
	if ev.editor != nil {
		// Its own edits say nothing to it.
		if ev.editor.Harness == r.Harness && slices.Contains(r.Sessions(), ev.editor.Session) {
			return false, nil
		}
		// Nor does a version while an event about the post waits for it.
		var waits bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM room_messages x JOIN room_mentions mm ON mm.message = x.pk
			JOIN posts p ON p.pk = ? WHERE x.room = ? AND x.kind = 'board' AND x.board = ? AND x.post = p.n AND x.n > ?
			AND mm.harness = ? AND mm.session = ?)`, pk, room, board, m.cursor, m.harness, m.name).Scan(&waits); err != nil || waits {
			return false, err
		}
		cond, args = newVersionSQL(r, creator)
	}
	var ok bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM posts p WHERE p.pk = ? AND "+cond+")", append([]any{pk}, args...)...).Scan(&ok)
	return ok, err
}

// roomMembers returns a room's members, in the order in which they joined.
func roomMembers(ctx context.Context, q querier, room string) ([]memberRow, error) {
	rs, err := q.QueryContext(ctx, memberSelect+"WHERE room = ? ORDER BY rowid", room)
	if err != nil {
		return nil, err
	}
	var out []memberRow
	for rs.Next() {
		m, err := scanMember(rs)
		if err != nil {
			_ = rs.Close()
			return nil, err
		}
		out = append(out, m)
	}
	return out, rs.Close()
}

// handleEvents handles, for the member m of room, the board events after
// from up to to that mention it, as marking them delivered does: each
// post, or version, becomes seen for the member's reader on the event's
// board, with the edits made until the event was said, never making a later
// one unseen. A post that is gone is ignored.
func handleEvents(ctx context.Context, tx *sql.Tx, room string, m memberRow, from, to int64) error {
	if to <= from {
		return nil
	}
	rs, err := tx.QueryContext(ctx, `SELECT x.board, x.post, x.edit_n FROM room_messages x JOIN room_mentions mm ON mm.message = x.pk
		WHERE x.room = ? AND x.kind = 'board' AND x.n > ? AND x.n <= ? AND mm.harness = ? AND mm.session = ? ORDER BY x.n`,
		room, from, to, m.harness, m.name)
	if err != nil {
		return err
	}
	var refs []eventRef
	for rs.Next() {
		var e eventRef
		if err := rs.Scan(&e.board, &e.post, &e.editN); err != nil {
			_ = rs.Close()
			return err
		}
		refs = append(refs, e)
	}
	if err := rs.Close(); err != nil {
		return err
	}
	readers := map[string]string{}
	for _, e := range refs {
		reader, ok := readers[e.board]
		if !ok {
			r, err := readerOf(ctx, tx, e.board, m)
			if err != nil {
				return err
			}
			reader = r.Reader()
			readers[e.board] = reader
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO seen (post, reader, edit_n) SELECT pk, ?, ? FROM posts WHERE board = ? AND n = ?
			ON CONFLICT (post, reader) DO UPDATE SET edit_n = max(seen.edit_n, excluded.edit_n)`, reader, e.editN, e.board, e.post); err != nil {
			return err
		}
	}
	return nil
}
