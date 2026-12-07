package store

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// Assignments, as api/cli.md's Assignments says: the posts' work that
// assignee and due marks assign, the events of assignments and of overdue
// work, and agora status.

// assignsSQL is the condition that the row k of marks is an assignee mark,
// not one that ended, that names the reader r, as a mention of its value
// would (see mentionsMeSQL), never a whole harness.
func assignsSQL(r post.Actor, k string) (string, []any) {
	prefix := r.Harness + "/"
	session := "substr(" + k + ".word, " + strconv.Itoa(len(prefix)+1) + ")"
	var match []string
	var args []any
	prefixes := []string{r.Session}
	if r.Name {
		match = append(match, k+".word = ?")
		args = append(args, prefix+r.Session)
		prefixes = r.Adopted
	} else if r.AdoptedBy != "" {
		prefixes = nil
	}
	if len(prefixes) > 0 {
		var alts []string
		for _, p := range prefixes {
			alt, altArgs := startedSQL(session, p)
			alts = append(alts, alt)
			args = append(args, altArgs...)
		}
		match = append(match, "(("+strings.Join(alts, " OR ")+") AND NOT EXISTS (SELECT 1 FROM names n JOIN posts kp ON kp.pk = "+k+
			".post WHERE n.board = kp.board AND n.harness = ? AND n.name = "+session+"))")
		args = append(args, r.Harness)
	}
	if len(match) == 0 {
		return "0", nil
	}
	return "(" + k + ".key = '" + post.KeyAssignee + "' AND " + k + ".ended IS NULL AND substr(" + k + ".word, 1, ?) = ? AND (" +
		strings.Join(match, " OR ") + "))", append([]any{len(prefix), prefix}, args...)
}

// assigns reports whether an assignee mark of value, HARNESS/SESSION, names
// the reader r on board, as assignsSQL says.
func assigns(ctx context.Context, q querier, board, value string, r post.Actor) (bool, error) {
	harness, session, _ := strings.Cut(value, "/")
	if harness != r.Harness || session == "" {
		return false, nil
	}
	if r.Name && session == r.Session {
		return true, nil
	}
	var prefixes []string
	switch {
	case r.Name:
		prefixes = r.Adopted
	case r.AdoptedBy == "":
		prefixes = []string{r.Session}
	}
	if !slices.ContainsFunc(prefixes, func(s string) bool { return post.StartsSession(session, s) }) {
		return false, nil
	}
	named, err := isName(ctx, q, board, harness, session)
	return !named, err
}

// owns reports whether harness/session is the reader r, or one of the
// sessions that its posts are those of.
func owns(r post.Actor, harness, session string) bool {
	return r.Harness == harness && slices.Contains(r.Sessions(), session)
}

// sayAssignment says an assignment, rule 4 of Board events: post n of board
// was given an assignee mark of value assignee by giver, which is for each
// member whose reader it names, but giver.
func (s *Store) sayAssignment(ctx context.Context, tx *sql.Tx, board string, n int64, assignee string, giver post.Actor) error {
	what := fmt.Sprintf("assigned to %s by %s", assignee, post.Short(giver.Harness, giver.Session))
	return s.sayEvent(ctx, tx, board, n, spoken{what: what}, func(_ string, _ int64, m memberRow, _ bool) (bool, error) {
		r, err := readerOf(ctx, tx, board, m)
		if err != nil || owns(r, giver.Harness, giver.Session) {
			return false, err
		}
		return assigns(ctx, tx, board, assignee, r)
	})
}

// work works out the posts' work on a board, at now.
type work struct {
	q     querier
	board string
	now   time.Time
	// speakers are the members of the rooms bound to the board, with their
	// readers, once they are needed.
	speakers []speaker
	heard    bool
}

// speaker is a member of a room bound to the board, and its reader there.
type speaker struct {
	room   string
	m      memberRow
	reader post.Actor
}

// members returns the members of the rooms bound to the board.
func (w *work) members(ctx context.Context) ([]speaker, error) {
	if w.heard {
		return w.speakers, nil
	}
	rooms, err := column[string](ctx, w.q, "SELECT id FROM rooms WHERE board = ? AND closed = '' ORDER BY id", w.board)
	if err != nil {
		return nil, err
	}
	for _, room := range rooms {
		ms, err := roomMembers(ctx, w.q, room)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			r, err := readerOf(ctx, w.q, w.board, m)
			if err != nil {
				return nil, err
			}
			w.speakers = append(w.speakers, speaker{room, m, r})
		}
	}
	w.heard = true
	return w.speakers, nil
}

// at parses a time that the store recorded.
func at(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// of returns the work of the post whose key is pk.
func (w *work) of(ctx context.Context, pk int64) (post.Status, error) {
	rs, err := rows(ctx, w.q, postSelect+"WHERE p.pk = ?", pk)
	if err != nil {
		return post.Status{}, err
	}
	if len(rs) == 0 {
		return post.Status{}, sql.ErrNoRows
	}
	p := rs[0].Post
	out := post.Status{ID: p.ID, Thread: p.Thread, Author: p.Author, Version: p.Versions, Assignees: []post.Assignee{}, Reviews: []post.Review{}}
	if p.IsRoot() {
		out.Title = p.Title
	} else {
		out.Opening = post.Opening(p.Body)
	}
	if p.Edited != "" {
		out.Edited = &p.Edited
	}
	if err := w.q.QueryRowContext(ctx, "SELECT r.state FROM posts x JOIN posts r ON r.pk = coalesce(x.thread, x.pk) WHERE x.pk = ?", pk).Scan(&out.ThreadState); err != nil {
		return out, err
	}
	finished := out.ThreadState == post.StateResolved
	for _, m := range p.Marks {
		switch m.Key {
		case post.KeyStatus:
			finished = finished || m.Word == "done" || m.Word == "dropped"
		case post.KeyDue:
			due := m.Word
			out.Due = &due
		case post.KeyAssignee:
			a, err := w.assignee(ctx, p, m)
			if err != nil {
				return out, err
			}
			out.Assignees = append(out.Assignees, a)
		}
	}
	switch {
	case finished:
		out.State = post.WorkFinished
	case out.Due != nil && !at(*out.Due).After(w.now):
		out.State = post.WorkOverdue
	default:
		out.State = post.WorkOpen
	}
	// A version is made when the post is written, and by each edit.
	made, err := column[string](ctx, w.q, "SELECT time FROM versions WHERE post = ? AND v > 1 ORDER BY v", pk)
	if err != nil {
		return out, err
	}
	if p.Edited != "" {
		made = append(made, p.Edited)
	}
	rv, err := w.q.QueryContext(ctx, `SELECT s.n, s.harness, s.session, s.node, s.created FROM marks x JOIN posts s ON s.pk = x.post
		WHERE x.target = ? AND x.key = ? AND x.ended IS NULL ORDER BY s.n`, pk, post.KeyReviews)
	if err != nil {
		return out, err
	}
	for rv.Next() {
		var r post.Review
		var harness, session, node string
		if err := rv.Scan(&r.Post, &harness, &session, &node, &r.Created); err != nil {
			_ = rv.Close()
			return out, err
		}
		r.Author = post.Author(harness, session, node)
		r.On = 1
		for _, t := range made {
			if !at(t).After(at(r.Created)) {
				r.On++
			}
		}
		out.Reviews = append(out.Reviews, r)
	}
	if err := rv.Close(); err != nil {
		return out, err
	}
	out.Votes = post.StatusVotes{Up: len(p.Votes.Up), Down: len(p.Votes.Down)}
	for _, c := range p.Votes.Cast {
		if c.Version != nil && *c.Version < p.Versions {
			out.Votes.Earlier++
		}
	}
	return out, nil
}

// assignee returns what the readers that the assignee mark m of p names
// did: their replies after p in its thread, and their latest activity.
func (w *work) assignee(ctx context.Context, p post.Post, m post.Mark) (post.Assignee, error) {
	a := post.Assignee{Assignee: m.Word, Given: m.Given, Replies: []int64{}}
	// The posts of the readers that it names are those that a filter by
	// author of its value keeps, as mentions match readers.
	by, byArgs, err := filter(post.Filter{Author: m.Word}, "x", "")
	if err != nil {
		return a, err
	}
	rs, err := w.q.QueryContext(ctx, `SELECT x.n, x.created FROM posts x WHERE x.board = ? AND x.n > ?
		AND coalesce(x.thread, x.pk) = (SELECT coalesce(o.thread, o.pk) FROM posts o WHERE o.board = ? AND o.n = ?)`+by+` ORDER BY x.n`,
		append([]any{w.board, p.ID, w.board, p.ID}, byArgs...)...)
	if err != nil {
		return a, err
	}
	for rs.Next() {
		var n int64
		var created string
		if err := rs.Scan(&n, &created); err != nil {
			_ = rs.Close()
			return a, err
		}
		a.Replies = append(a.Replies, n)
		a.Replied = &created
	}
	if err := rs.Close(); err != nil {
		return a, err
	}
	latest := func(activity, query string) error {
		ts, err := column[string](ctx, w.q, query+by+" ORDER BY CAST(strftime('%s', x.t) AS INTEGER) DESC LIMIT 1", append([]any{w.board}, byArgs...)...)
		if err == nil && len(ts) > 0 && (a.Active == nil || at(ts[0]).After(at(*a.Active))) {
			a.Active, a.Activity = &ts[0], activity
		}
		return err
	}
	if err := latest(post.ActivityPost, "SELECT x.t FROM (SELECT board, harness, session, created AS t FROM posts) x WHERE x.board = ?"); err != nil {
		return a, err
	}
	// Each version but the first was made by an edit, and so was the
	// post's current one, if it was edited.
	if err := latest(post.ActivityEdit, `SELECT x.t FROM (SELECT p.board AS board, v.harness AS harness, v.session AS session, v.time AS t
		FROM versions v JOIN posts p ON p.pk = v.post WHERE v.v > 1
		UNION ALL SELECT board, editor_harness, editor_session, edited FROM posts WHERE edited <> '') x WHERE x.board = ?`); err != nil {
		return a, err
	}
	speakers, err := w.members(ctx)
	if err != nil {
		return a, err
	}
	for _, sp := range speakers {
		ok, err := assigns(ctx, w.q, w.board, m.Word, sp.reader)
		if err != nil {
			return a, err
		}
		if !ok {
			continue
		}
		ts, err := column[string](ctx, w.q, "SELECT created FROM room_messages WHERE room = ? AND kind = '' AND harness = ? AND session = ? ORDER BY n DESC LIMIT 1",
			sp.room, sp.m.harness, sp.m.name)
		if err != nil {
			return a, err
		}
		if len(ts) > 0 && (a.Active == nil || at(ts[0]).After(at(*a.Active))) {
			a.Active, a.Activity = &ts[0], post.ActivityMessage
		}
	}
	return a, nil
}

// Status returns the work of the board's posts that req asks for, as agora
// status lists it: post req.Post's alone, else the posts with an assignee
// or a due mark whose work isn't finished, or, with req.All, any, that
// req.Mine or req.Assignee keeps, those with a due first, soonest first,
// then the others by id. Mine keeps the posts with an assignee mark that
// names who's reader, and needs who.
func (s *Store) Status(ctx context.Context, who post.Identity, board string, req post.StatusRequest) ([]post.Status, error) {
	req, err := req.Check()
	if err != nil {
		return nil, err
	}
	if req.Mine && who.IsZero() {
		return nil, post.Errorf(post.Invalid, "mine needs an identity, whose reader's work it is: give --as HARNESS/SESSION, or an %s header", "Agora-Author")
	}
	out := []post.Status{}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkBoard(ctx, tx, board); err != nil {
			return err
		}
		w := &work{q: tx, board: board, now: s.now()}
		if req.Post != 0 {
			pk, _, err := postKeys(ctx, tx, board, req.Post)
			if err != nil {
				return err
			}
			st, err := w.of(ctx, pk)
			out = append(out, st)
			return err
		}
		query := `SELECT p.pk FROM posts p WHERE p.board = ? AND EXISTS (SELECT 1 FROM marks k WHERE k.post = p.pk AND k.ended IS NULL AND k.key IN (?, ?))`
		args := []any{board, post.KeyAssignee, post.KeyDue}
		switch {
		case req.Assignee != "":
			query += " AND EXISTS (SELECT 1 FROM marks k WHERE k.post = p.pk AND k.key = ? AND k.ended IS NULL AND k.word = ?)"
			args = append(args, post.KeyAssignee, req.Assignee)
		case req.Mine:
			a, err := actor(ctx, tx, board, who)
			if err != nil {
				return err
			}
			assigned, assignArgs := assignsSQL(a, "k")
			query += " AND EXISTS (SELECT 1 FROM marks k WHERE k.post = p.pk AND " + assigned + ")"
			args = append(args, assignArgs...)
		}
		pks, err := column[int64](ctx, tx, query+" ORDER BY p.n", args...)
		if err != nil {
			return err
		}
		for _, pk := range pks {
			st, err := w.of(ctx, pk)
			if err != nil {
				return err
			}
			if req.All || st.State != post.WorkFinished {
				out = append(out, st)
			}
		}
		return nil
	})
	slices.SortStableFunc(out, func(a, b post.Status) int {
		switch {
		case a.Due == nil && b.Due == nil:
			return cmp.Compare(a.ID, b.ID)
		case a.Due == nil:
			return 1
		case b.Due == nil:
			return -1
		}
		return cmp.Or(at(*a.Due).Compare(at(*b.Due)), cmp.Compare(a.ID, b.ID))
	})
	return out, err
}

// SayDue says the events of overdue work whose time came, rule 5 of Board
// events, by the store's clock: for each due mark whose time came and that
// it didn't handle, one that the board still has or that ended after its
// time, it says the event, unless the mark was given after its time or the
// post's work is finished, and keeps that it handled it. It returns the
// time of the next due mark's, zero if there is none.
func (s *Store) SayDue(ctx context.Context) (next time.Time, err error) {
	defer s.roomWaits.notify()
	type due struct {
		mark, pk, n                int64
		word, board, given         string
		givenHarness, givenSession string
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		rs, err := tx.QueryContext(ctx, `SELECT x.id, x.post, p.n, x.word, p.board, g.created, g.harness, g.session
			FROM marks x JOIN posts p ON p.pk = x.post JOIN changes g ON g.id = x.given LEFT JOIN changes e ON e.id = x.ended
			WHERE x.key = ? AND NOT EXISTS (SELECT 1 FROM due_told t WHERE t.mark = x.id)
			AND (x.ended IS NULL OR CAST(strftime('%s', e.created) AS INTEGER) > CAST(strftime('%s', x.word) AS INTEGER))
			ORDER BY x.id`, post.KeyDue)
		if err != nil {
			return err
		}
		var dues []due
		for rs.Next() {
			var d due
			if err := rs.Scan(&d.mark, &d.pk, &d.n, &d.word, &d.board, &d.given, &d.givenHarness, &d.givenSession); err != nil {
				_ = rs.Close()
				return err
			}
			dues = append(dues, d)
		}
		if err := rs.Close(); err != nil {
			return err
		}
		for _, d := range dues {
			t := at(d.word)
			if t.After(now) {
				if next.IsZero() || t.Before(next) {
					next = t
				}
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO due_told (mark, told) VALUES (?, ?)", d.mark, now.Format(time.RFC3339)); err != nil {
				return err
			}
			if at(d.given).After(t) {
				continue
			}
			w := &work{q: tx, board: d.board, now: now}
			st, err := w.of(ctx, d.pk)
			if err != nil {
				return err
			}
			if st.State == post.WorkFinished {
				continue
			}
			e := spoken{what: "overdue since " + post.Clock(d.word, now), assignees: post.AssigneesLine(st.Assignees, now)}
			err = s.sayEvent(ctx, tx, d.board, d.n, e, func(_ string, _ int64, m memberRow, _ bool) (bool, error) {
				r, err := readerOf(ctx, tx, d.board, m)
				if err != nil {
					return false, err
				}
				if owns(r, d.givenHarness, d.givenSession) {
					return true, nil
				}
				for _, a := range st.Assignees {
					if ok, err := assigns(ctx, tx, d.board, a.Assignee, r); err != nil || ok {
						return ok, err
					}
				}
				return false, nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	return next, err
}

// RunDue says the events of overdue work, with SayDue, until ctx is done:
// at once, then when the next due mark's time comes, at least once a
// minute, and when marks may have changed. logf reports its failures.
func (s *Store) RunDue(ctx context.Context, logf func(format string, args ...any)) {
	for {
		next, err := s.SayDue(ctx)
		if err != nil && ctx.Err() == nil {
			logf("agora: saying overdue work: %v", err)
		}
		wait := time.Minute
		if !next.IsZero() {
			wait = min(wait, max(next.Sub(s.now()), 0))
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-s.due:
			timer.Stop()
		}
	}
}

// wakeDue wakes RunDue, which looks at the due marks again.
func (s *Store) wakeDue() {
	select {
	case s.due <- struct{}{}:
	default:
	}
}
