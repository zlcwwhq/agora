package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// Receipts, failing streaks, and the delivery notices that they say, as
// api/cli.md's Receipts and The server's messages say.

// tellAfter is how long a member fails before a failure that isn't the
// probe's tells the authors of what wasn't delivered to it.
const tellAfter = 30 * time.Second

// Failed records that a delivery to the member that who carries in a room
// failed, as api/http.md's POST /api/rooms/ROOM/failed says, and says the
// delivery notices that it calls for.
func (s *Store) Failed(ctx context.Context, who post.Identity, room string, req post.FailedRequest) (post.Member, error) {
	// Requests that wait for receipts, or for the notices, wake once it is
	// done.
	defer s.roomWaits.notify()
	var out post.Member
	if req.Upto == nil {
		return out, post.Errorf(post.Invalid, "failed needs upto, the upto of the unread messages whose delivery failed, or 0 for the probe")
	}
	msg := post.OneLine(req.Error)
	if msg == "" {
		return out, post.Errorf(post.Invalid, "failed needs an error, the failure's")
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
		now := s.now()
		m.failed, m.failedUpto, m.failedError = now.Format(time.RFC3339), upto, msg
		if m.failingSince == "" {
			m.failingSince = m.failed
		}
		if _, err := tx.ExecContext(ctx, "UPDATE room_members SET failed = ?, failed_upto = ?, failed_error = ?, failing_since = ? WHERE room = ? AND harness = ? AND name = ?",
			m.failed, m.failedUpto, m.failedError, m.failingSince, room, m.harness, m.name); err != nil {
			return err
		}
		switch since, err := time.Parse(time.RFC3339, m.failingSince); {
		case upto == 0:
			// The probe's: what waits for it, up to the newest, at once.
			err = s.tell(ctx, tx, room, m, m.cursor, last)
			if err != nil {
				return err
			}
		case err == nil && now.Sub(since) >= tellAfter:
			if err := s.tell(ctx, tx, room, m, m.cursor, upto); err != nil {
				return err
			}
		}
		out = s.memberInfo(room, m)
		return nil
	})
	return out, err
}

// tellProbeFailed tells, at once, the author of msg, just said, about each
// member that it reaches through a mention whose failure is the probe's,
// after which nothing delivers to it until it joins again.
func (s *Store) tellProbeFailed(ctx context.Context, tx *sql.Tx, room string, msg post.Message) error {
	if msg.Server() {
		return nil
	}
	rs, err := tx.QueryContext(ctx, memberSelect+"WHERE room = ? AND failing_since != '' AND failed_upto = 0 ORDER BY rowid", room)
	if err != nil {
		return err
	}
	var failing []memberRow
	for rs.Next() {
		m, err := scanMember(rs)
		if err != nil {
			_ = rs.Close()
			return err
		}
		failing = append(failing, m)
	}
	if err := rs.Close(); err != nil {
		return err
	}
	for _, m := range failing {
		if err := s.tell(ctx, tx, room, m, msg.ID-1, msg.ID); err != nil {
			return err
		}
	}
	return nil
}

// tell says a delivery notice to each author of the messages after from up
// to to that reach the member m through a mention, not only through --all,
// that a member or an identity said, and that its failing streak hasn't told
// yet, in the order of their first messages, and records that the streak
// told them.
func (s *Store) tell(ctx context.Context, tx *sql.Tx, room string, m memberRow, from, to int64) error {
	if to <= from {
		return nil
	}
	members, err := memberKeys(ctx, tx, room)
	if err != nil {
		return err
	}
	told, err := toldAuthors(ctx, tx, room, m.key())
	if err != nil {
		return err
	}
	ms, err := s.messages(ctx, tx, "WHERE m.room = ? AND m.n > ? AND m.n <= ? AND m.kind = '' ORDER BY m.n", room, from, to)
	if err != nil {
		return err
	}
	var authors []post.MemberKey
	ids := map[post.MemberKey][]int64{}
	for _, msg := range ms {
		a := msg.Said()
		if told[a] || !post.Reaches(a, messageMentions(msg), m.key(), members) {
			continue
		}
		if ids[a] == nil {
			authors = append(authors, a)
		}
		ids[a] = append(ids[a], msg.ID)
	}
	for _, a := range authors {
		head, mentions, err := authorHead(ctx, tx, room, a)
		if err != nil {
			return err
		}
		body := head + " " + messagesText(ids[a]) + " " + notDelivered(len(ids[a])) + " to " + m.key().String()
		if m.probeFailed() {
			body += ", whose harness refused input when it joined: " + sentence(m.failedError) +
				" Nothing is delivered to it until it joins again; `agora room who " + room + "` shows the member."
		} else {
			body += ": " + sentence(m.failedError) + " agora keeps trying; `agora room who " + room + "` shows the member."
		}
		if err := s.sayServer(ctx, tx, room, post.KindDelivery, body, mentions, nil); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO room_told (room, harness, name, author_harness, author_session, first) VALUES (?, ?, ?, ?, ?, ?)",
			room, m.harness, m.name, a.Harness, a.Name, ids[a][0]); err != nil {
			return err
		}
	}
	return nil
}

// endStreak tells each author that the member m's failing streak told that
// it takes deliveries again, from the first message that its notice was
// about, and forgets them, as a delivery to it that succeeded ends the
// streak.
func (s *Store) endStreak(ctx context.Context, tx *sql.Tx, room string, m memberRow) error {
	rs, err := tx.QueryContext(ctx, "SELECT author_harness, author_session, first FROM room_told WHERE room = ? AND harness = ? AND name = ? ORDER BY first",
		room, m.harness, m.name)
	if err != nil {
		return err
	}
	type toldRow struct {
		author post.MemberKey
		first  int64
	}
	var rows []toldRow
	for rs.Next() {
		var t toldRow
		if err := rs.Scan(&t.author.Harness, &t.author.Name, &t.first); err != nil {
			_ = rs.Close()
			return err
		}
		rows = append(rows, t)
	}
	if err := rs.Close(); err != nil {
		return err
	}
	for _, t := range rows {
		head, mentions, err := authorHead(ctx, tx, room, t.author)
		if err != nil {
			return err
		}
		body := fmt.Sprintf("%s %s takes deliveries again; what you said to it from #%d on has been delivered.", head, m.key(), t.first)
		if err := s.sayServer(ctx, tx, room, post.KindDelivery, body, mentions, nil); err != nil {
			return err
		}
	}
	return forgetTold(ctx, tx, room, m.key())
}

// forgetTold forgets the authors that the member k's failing streak told.
func forgetTold(ctx context.Context, q querier, room string, k post.MemberKey) error {
	_, err := q.ExecContext(ctx, "DELETE FROM room_told WHERE room = ? AND harness = ? AND name = ?", room, k.Harness, k.Name)
	return err
}

// toldAuthors returns the authors that the member k's failing streak told.
func toldAuthors(ctx context.Context, q querier, room string, k post.MemberKey) (map[post.MemberKey]bool, error) {
	rs, err := q.QueryContext(ctx, "SELECT author_harness, author_session FROM room_told WHERE room = ? AND harness = ? AND name = ?", room, k.Harness, k.Name)
	if err != nil {
		return nil, err
	}
	out := map[post.MemberKey]bool{}
	for rs.Next() {
		var a post.MemberKey
		if err := rs.Scan(&a.Harness, &a.Name); err != nil {
			_ = rs.Close()
			return nil, err
		}
		out[a] = true
	}
	return out, rs.Close()
}

// authorHead returns how a notice writes the author a, the member that said
// messages or the identity that said them as itself, in full, and whom the
// notice mentions: with @, mentioning it, when the room has a member of
// exactly that name, and else without, mentioning nobody.
func authorHead(ctx context.Context, q querier, room string, a post.MemberKey) (string, []post.MemberKey, error) {
	_, member, err := memberNamed(ctx, q, room, a.Harness, a.Name)
	if err != nil || !member {
		return a.Full(), nil, err
	}
	return "@" + a.Full(), []post.MemberKey{a}, nil
}

// messagesText writes ids as a notice does: "message #7", "messages #7 and
// #9", or "messages #7, #9, and #12".
func messagesText(ids []int64) string {
	refs := make([]string, len(ids))
	for i, id := range ids {
		refs[i] = fmt.Sprintf("#%d", id)
	}
	switch len(refs) {
	case 1:
		return "message " + refs[0]
	case 2:
		return "messages " + refs[0] + " and " + refs[1]
	}
	return "messages " + strings.Join(refs[:len(refs)-1], ", ") + ", and " + refs[len(refs)-1]
}

// notDelivered says that n messages haven't been delivered.
func notDelivered(n int) string {
	if n == 1 {
		return "hasn't been delivered"
	}
	return "haven't been delivered"
}

// sentence returns an error as a notice quotes it, ending with a full stop
// unless it ends with one, ! or ?.
func sentence(err string) string {
	if strings.HasSuffix(err, ".") || strings.HasSuffix(err, "!") || strings.HasSuffix(err, "?") {
		return err
	}
	return err + "."
}

// sayServer says a message of the server's of the kind in a room, whose body
// starts with what the caller wrote, mentioning exactly the members given,
// as api/cli.md's The server's messages says; ev is what a board event is
// about, and nil for a delivery notice. The caller wakes the requests that
// wait for messages once its transaction is done.
func (s *Store) sayServer(ctx context.Context, tx *sql.Tx, room, kind, body string, mentions []post.MemberKey, ev *eventRef) error {
	var n int64
	if err := tx.QueryRowContext(ctx, "UPDATE rooms SET last_n = last_n + 1 WHERE id = ? RETURNING last_n", room).Scan(&n); err != nil {
		return err
	}
	var board, postN, version, editN any
	if ev != nil {
		board, postN, version, editN = ev.board, ev.post, ev.version, ev.editN
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO room_messages (room, n, harness, session, node, carrier, model, created, body, kind, board, post, version, edit_n)
		VALUES (?, ?, ?, ?, '', '', '', ?, ?, ?, ?, ?, ?, ?)`, room, n, post.Agora, kind, s.stamp(), body+"\n", kind, board, postN, version, editN)
	if err != nil {
		return err
	}
	pk, err := res.LastInsertId()
	if err != nil {
		return err
	}
	for i, m := range mentions {
		if _, err := tx.ExecContext(ctx, "INSERT INTO room_mentions (message, pos, harness, session) VALUES (?, ?, ?, ?)", pk, i, m.Harness, m.Name); err != nil {
			return err
		}
	}
	return nil
}

// Receipts returns the receipts of message id of a room, as api/http.md's
// GET /api/rooms/ROOM/messages/ID/receipts says, waiting up to wait, woken
// by deliveries and their failures, while a recipient is pending; the
// answer's states are then those of the wait's end.
func (s *Store) Receipts(ctx context.Context, room string, id int64, wait time.Duration) (post.Receipts, error) {
	over := time.NewTimer(wait)
	defer over.Stop()
	for wait > 0 {
		changed := s.roomWaits.changes()
		r, err := s.receipts(ctx, room, id, false)
		if requestGone(ctx, err) {
			break
		}
		if err != nil || !r.Pending {
			return r, err
		}
		select {
		case <-changed:
			continue
		case <-over.C:
		case <-ctx.Done():
		}
		break
	}
	return s.receipts(context.WithoutCancel(ctx), room, id, true)
}

// receipts returns the receipts of message id of a room as they are, the
// wait's end's when end is set.
func (s *Store) receipts(ctx context.Context, room string, id int64, end bool) (post.Receipts, error) {
	out := post.Receipts{Room: room, ID: id, Receipts: []post.Receipt{}}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkRoom(ctx, tx, room); err != nil {
			return err
		}
		ms, err := s.messages(ctx, tx, "WHERE m.room = ? AND m.n = ?", room, id)
		if err != nil {
			return err
		}
		if len(ms) == 0 {
			return post.Errorf(post.NotFound, "room %s has no message #%d: agora room log %s lists its messages", room, id, room)
		}
		msg := ms[0]
		members, err := memberKeys(ctx, tx, room)
		if err != nil {
			return err
		}
		rs, err := tx.QueryContext(ctx, memberSelect+"WHERE room = ? ORDER BY rowid", room)
		if err != nil {
			return err
		}
		var rows []memberRow
		for rs.Next() {
			m, err := scanMember(rs)
			if err != nil {
				_ = rs.Close()
				return err
			}
			rows = append(rows, m)
		}
		if err := rs.Close(); err != nil {
			return err
		}
		for _, m := range rows {
			if m.start >= id || !post.ForMember(msg.Said(), messageMentions(msg), m.key(), members, m.takesAll) {
				continue
			}
			state := post.Pending
			switch {
			case m.cursor >= id:
				state = post.Delivered
			case m.undeliverable() && (m.failedUpto >= id || m.failedUpto == 0):
				state = post.Failed
			case end && m.undeliverable():
				state = post.Failed
			}
			if state == post.Pending {
				out.Pending = true
			}
			info := s.memberInfo(room, m)
			out.Receipts = append(out.Receipts, post.Receipt{
				Member: info.Member, State: state, Present: info.Present, Waiting: info.Waiting, Cursor: m.cursor, Failure: info.Failure,
			})
		}
		return nil
	})
	return out, err
}
