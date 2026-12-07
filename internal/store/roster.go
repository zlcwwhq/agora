package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// Rosters, agora room check, and members that expire, as api/cli.md's
// Rosters and Members say.

// Expiry is how long a message for a member may wait unread before the
// member expires.
const Expiry = 24 * time.Hour

// Check reports the members of a room's roster, then its members that aren't
// on it, as api/cli.md's agora room check says.
func (s *Store) Check(ctx context.Context, room string) ([]post.Check, error) {
	out := []post.Check{}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkRoom(ctx, tx, room); err != nil {
			return err
		}
		var board string
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(board, '') FROM rooms WHERE id = ?", room).Scan(&board); err != nil {
			return err
		}
		roster, err := rosterOf(ctx, tx, room)
		if err != nil {
			return err
		}
		members, err := roomMembers(ctx, tx, room)
		if err != nil {
			return err
		}
		byKey := map[post.MemberKey]memberRow{}
		for _, m := range members {
			byKey[m.key()] = m
		}
		keys := roster
		rostered := map[post.MemberKey]bool{}
		for _, k := range roster {
			rostered[k] = true
		}
		for _, m := range members {
			if !rostered[m.key()] {
				keys = append(keys, m.key())
			}
		}
		for _, k := range keys {
			m, joined := byKey[k]
			c, err := s.check(ctx, tx, room, board, k, m, joined)
			if err != nil {
				return err
			}
			c.Rostered = rostered[k]
			out = append(out, c)
		}
		return nil
	})
	return out, err
}

// check reports the member k of a room bound to board, empty if none, whose
// row is m when it is joined.
func (s *Store) check(ctx context.Context, q querier, room, board string, k post.MemberKey, m memberRow, joined bool) (post.Check, error) {
	c := post.Check{Member: k.Full(), Joined: joined}
	if joined {
		info := s.memberInfo(room, m)
		c.Present, c.Carrier, c.Failure, c.Delivered = info.Present, info.Carrier, info.Failure, info.Delivered
		switch {
		case m.undeliverable():
			c.Delivery = post.CheckUndeliverable
		case m.lastDelivered != "":
			c.Delivery = post.CheckDelivered
		default:
			c.Delivery = post.CheckUntested
		}
	}
	if board != "" {
		named, err := isName(ctx, q, board, k.Harness, k.Name)
		if err != nil {
			return c, err
		}
		if named {
			h, held, err := holder(ctx, q, board, k.Harness, k.Name)
			switch {
			case err != nil:
				return c, err
			case !held:
				c.Claimed = post.ClaimedNone
			case joined && h.session == m.session:
				c.Claimed = post.ClaimedCarrier
			default:
				c.Claimed = post.ClaimedOther
			}
		}
	}
	c.Judge(k.Harness, m.session)
	return c, nil
}

// Expire removes the members of open rooms for which a message has waited
// unread for Expiry, as api/cli.md's Members says, and says so in each room
// by a delivery notice to the room's creator's member, if it has one.
func (s *Store) Expire(ctx context.Context) error {
	defer s.roomWaits.notify()
	return s.tx(ctx, func(tx *sql.Tx) error {
		cutoff := s.now().Add(-Expiry)
		type open struct{ id, harness, session string }
		rs, err := tx.QueryContext(ctx, "SELECT id, harness, session FROM rooms WHERE closed = '' ORDER BY id")
		if err != nil {
			return err
		}
		var rooms []open
		for rs.Next() {
			var r open
			if err := rs.Scan(&r.id, &r.harness, &r.session); err != nil {
				_ = rs.Close()
				return err
			}
			rooms = append(rooms, r)
		}
		if err := rs.Close(); err != nil {
			return err
		}
		for _, r := range rooms {
			members, err := roomMembers(ctx, tx, r.id)
			if err != nil {
				return err
			}
			keys, err := memberKeys(ctx, tx, r.id)
			if err != nil {
				return err
			}
			for _, m := range members {
				waited, err := s.waited(ctx, tx, r.id, m, keys, cutoff)
				if err != nil {
					return err
				}
				if !waited {
					continue
				}
				if err := removeMember(ctx, tx, r.id, m); err != nil {
					return err
				}
				if err := s.sayExpired(ctx, tx, r.id, r.harness, r.session, m); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// waited reports whether a message for the member m of a room, whose
// members are keys, said at cutoff or before, is unread.
func (s *Store) waited(ctx context.Context, tx *sql.Tx, room string, m memberRow, keys []post.MemberKey, cutoff time.Time) (bool, error) {
	k := m.key()
	for after := m.cursor; ; {
		ms, err := s.messages(ctx, tx, "WHERE m.room = ? AND m.n > ? ORDER BY m.n LIMIT ?", room, after, batch)
		if err != nil || len(ms) == 0 {
			return false, err
		}
		for _, msg := range ms {
			if at(msg.Created).After(cutoff) {
				return false, nil
			}
			if post.ForMember(msg.Said(), messageMentions(msg), k, keys, m.takesAll) {
				return true, nil
			}
		}
		after = ms[len(ms)-1].ID
	}
}

// sayExpired tells the room's creator's member, the member that carries
// harness/session, that the member m expired, or tells no member when the
// room has none.
func (s *Store) sayExpired(ctx context.Context, tx *sql.Tx, room, harness, session string, m memberRow) error {
	body := fmt.Sprintf("%s left the room: nothing was delivered to it for 24 hours", m.key())
	var mentions []post.MemberKey
	creator, ok, err := carried(ctx, tx, room, harness, session)
	if err != nil {
		return err
	}
	if ok {
		mentions = []post.MemberKey{creator.key()}
		body = "@" + creator.key().Full() + " " + body
	}
	return s.sayServer(ctx, tx, room, post.KindDelivery, body, mentions, nil)
}

// RunExpire removes the members that expired, with Expire, about once a
// minute, until ctx is done. logf reports its failures.
func (s *Store) RunExpire(ctx context.Context, logf func(format string, args ...any)) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := s.Expire(ctx); err != nil && ctx.Err() == nil {
			logf("agora: removing the members that expired: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
