package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/zlcwwhq/agora/internal/post"
)

// Mark gives a post the marks of req, or takes them back, all of them or, if
// one can't be, none. Anyone may mark any post, and marking isn't an edit.
// A new assignee mark says an assignment in the rooms bound to the board.
func (s *Store) Mark(ctx context.Context, who post.Identity, board string, id int64, req post.MarkRequest) (post.Marked, error) {
	// Waits for rooms' messages, which assignments may be, wake once it is
	// done, whatever it did.
	defer s.roomWaits.notify()
	out := post.Marked{ID: id}
	args, title, text, err := req.Args()
	if err != nil {
		return out, err
	}
	err = s.change(ctx, who, board, func(c *changer) error {
		pk, thread, err := postKeys(ctx, c.tx, board, id)
		if err != nil {
			return err
		}
		out.Thread = thread
		if args, err = c.resolve(args); err != nil {
			return err
		}
		var assigned []string
		if req.Undo {
			err = c.takeBack(ctx, pk, id, args, title)
		} else {
			assigned, err = c.mark(ctx, pk, id, args, title, text)
		}
		if err != nil {
			return err
		}
		for _, assignee := range assigned {
			if err := s.sayAssignment(ctx, c.tx, board, id, assignee, c.a); err != nil {
				return err
			}
		}
		out.Marks, err = marks(ctx, c.tx, board, "x.post = ?", false, pk)
		return err
	})
	return out, err
}

// resolve returns args with the times of due marks as the board keeps them,
// a duration counting from now.
func (c *changer) resolve(args []post.MarkArg) ([]post.MarkArg, error) {
	out := slices.Clone(args)
	for i, m := range out {
		if m.Key != post.KeyDue || !m.HasValue {
			continue
		}
		var err error
		if out[i].Word, err = post.DueTime(m.Word, c.s.now()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// markRow is a row of marks that a post has.
type markRow struct {
	id int64
	post.MarkArg
	title, text string
}

// String names the mark, as the error of a mark that names several does.
func (m markRow) String() string {
	if m.title == "" {
		return m.MarkArg.String()
	}
	return m.MarkArg.String() + " “" + m.title + "”"
}

// current returns the marks of key that the post whose key is pk has, in
// their order.
func current(ctx context.Context, q querier, pk int64, key string) ([]markRow, error) {
	rs, err := q.QueryContext(ctx, `SELECT x.id, coalesce(t.n, 0), x.word, x.title, x.text
		FROM marks x LEFT JOIN posts t ON t.pk = x.target
		WHERE x.post = ? AND x.key = ? AND x.ended IS NULL ORDER BY x.id`, pk, key)
	if err != nil {
		return nil, err
	}
	var out []markRow
	for rs.Next() {
		m := markRow{MarkArg: post.MarkArg{Key: key, HasValue: key != post.KeySkip}}
		if err := rs.Scan(&m.id, &m.To, &m.Word, &m.title, &m.text); err != nil {
			_ = rs.Close()
			return nil, err
		}
		out = append(out, m)
	}
	return out, rs.Close()
}

// mark gives the post id, whose key is pk, marks, with a title and a
// sentence, nil for none, and returns the values of the assignee marks
// that it didn't have.
func (c *changer) mark(ctx context.Context, pk, id int64, args []post.MarkArg, title, text *string) (assigned []string, err error) {
	for _, m := range args {
		if err := m.CheckOn(id); err != nil {
			return nil, err
		}
		target, err := c.value(ctx, m)
		if err != nil {
			return nil, err
		}
		added, err := c.give(ctx, pk, target, markRow{MarkArg: m, title: orEmpty(title), text: orEmpty(text)}, text != nil)
		if err != nil {
			return nil, err
		}
		if added && m.Key == post.KeyAssignee {
			assigned = append(assigned, m.Word)
		}
	}
	return assigned, nil
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// give gives the post whose key is pk the mark m, whose value is the post
// whose key is target, if it is a post. Without said, m keeps the sentence
// of the same mark that the post has. added is false when the post had the
// same mark already, whether or not its sentence changed.
func (c *changer) give(ctx context.Context, pk int64, target sql.NullInt64, m markRow, said bool) (added bool, err error) {
	has, err := current(ctx, c.tx, pk, m.Key)
	if err != nil {
		return false, err
	}
	added = true
	for _, h := range has {
		same := h.MarkArg == m.MarkArg && h.title == m.title
		if same && (!said || h.text == m.text) {
			return false, nil
		}
		if same || post.KeySingle(m.Key) {
			added = added && !same
			if err := c.end(ctx, "marks", "id", h.id); err != nil {
				return false, err
			}
		}
	}
	num, err := c.num(ctx)
	if err != nil {
		return false, err
	}
	_, err = c.tx.ExecContext(ctx, "INSERT INTO marks (post, key, target, word, title, text, given) VALUES (?, ?, ?, ?, ?, ?, ?)",
		pk, m.Key, target, m.Word, m.title, m.text, num)
	return added, err
}

// value returns the key of the post that is m's value, if it is a post, and
// fails if the board lacks m's value.
func (c *changer) value(ctx context.Context, m post.MarkArg) (sql.NullInt64, error) {
	switch {
	case m.Key == post.KeyCat:
		return sql.NullInt64{}, typeKind.need(ctx, c.tx, c.board, m.Word)
	case m.Key == post.KeyStage:
		return sql.NullInt64{}, stageKind.need(ctx, c.tx, c.board, m.Word)
	case m.To == 0:
		return sql.NullInt64{}, nil
	}
	pk, _, err := postKeys(ctx, c.tx, c.board, m.To)
	if post.KindOf(err) == post.NotFound {
		// Only the post that is marked gets the status of one that
		// doesn't exist.
		err = post.Errorf(post.Invalid, "%s: no post #%d on board %s", m, m.To, c.board)
	}
	return sql.NullInt64{Int64: pk, Valid: true}, err
}

// takeBack takes back the marks of the post id, whose key is pk, that args
// name, with a title, nil for any, each naming at most one.
func (c *changer) takeBack(ctx context.Context, pk, id int64, args []post.MarkArg, title *string) error {
	var taken []int64
	for _, m := range args {
		has, err := current(ctx, c.tx, pk, m.Key)
		if err != nil {
			return err
		}
		var named []string
		for _, h := range has {
			if m.HasValue && h.MarkArg != m || title != nil && h.title != *title {
				continue
			}
			named = append(named, h.String())
			if !slices.Contains(taken, h.id) {
				taken = append(taken, h.id)
			}
		}
		if len(named) > 1 {
			return post.Errorf(post.Invalid, "#%d has several marks %s: name one of them by its value and its title: %s", id, m, strings.Join(named, ", "))
		}
	}
	for _, id := range taken {
		if err := c.end(ctx, "marks", "id", id); err != nil {
			return err
		}
	}
	return nil
}

// marks returns the marks of a board that where, which names the row x,
// selects, by post, those of a post in their order, and, with all, also
// those that ended.
func marks(ctx context.Context, q querier, board, where string, all bool, args ...any) ([]post.Mark, error) {
	out, err := bareMarks(ctx, q, where, all, args...)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Refs, err = refsIn(ctx, q, board, out[i].Post, out[i].Text); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// bareMarks is marks without their Refs.
func bareMarks(ctx context.Context, q querier, where string, all bool, args ...any) ([]post.Mark, error) {
	rs, err := q.QueryContext(ctx, `SELECT p.n, x.key, coalesce(t.n, 0), x.word, x.title, x.text, `+changeColumns+`
		FROM marks x JOIN posts p ON p.pk = x.post LEFT JOIN posts t ON t.pk = x.target`+changeJoins+`
		WHERE `+where+onlyCurrent(all)+` ORDER BY p.n, x.id`, args...)
	if err != nil {
		return nil, err
	}
	out := []post.Mark{}
	for rs.Next() {
		var m post.Mark
		var c changeScan
		arg := post.MarkArg{}
		if err := rs.Scan(append([]any{&m.Post, &arg.Key, &arg.To, &arg.Word, &m.Title, &m.Text}, c.dest()...)...); err != nil {
			_ = rs.Close()
			return nil, err
		}
		arg.HasValue = arg.Key != post.KeySkip
		m.Mark, m.Key, m.Word = arg.String(), arg.Key, arg.Word
		if arg.To != 0 {
			m.To = &arg.To
		}
		m.Given, m.Ended = c.changes()
		out = append(out, m)
	}
	return out, rs.Close()
}

// Marks returns the marks of the board's posts, or of post id, unless it is
// 0, by post, and, with all, also those that ended.
func (s *Store) Marks(ctx context.Context, board string, id int64, all bool) ([]post.Mark, error) {
	var out []post.Mark
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkBoard(ctx, tx, board); err != nil {
			return err
		}
		if id == 0 {
			var err error
			out, err = marks(ctx, tx, board, "p.board = ?", all, board)
			return err
		}
		pk, _, err := postKeys(ctx, tx, board, id)
		if err != nil {
			return err
		}
		out, err = marks(ctx, tx, board, "x.post = ?", all, pk)
		return err
	})
	return out, err
}

// markFields fills what a post shows of its marks and its step.
func markFields(ctx context.Context, q querier, r *row) error {
	var err error
	if r.Marks, err = marks(ctx, q, r.Board, "x.post = ?", false, r.pk); err != nil {
		return err
	}
	r.Step, err = step(ctx, q, r.Board, r.pk)
	return err
}
