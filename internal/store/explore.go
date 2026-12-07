package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/zlcwwhq/agora/internal/post"
)

// Explore returns what the board's map follows from.
func (s *Store) Explore(ctx context.Context, board string) (post.Exploration, error) {
	var out post.Exploration
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkBoard(ctx, tx, board); err != nil {
			return err
		}
		var err error
		out, err = exploration(ctx, tx, board)
		return err
	})
	return out, err
}

func exploration(ctx context.Context, q querier, board string) (post.Exploration, error) {
	out := post.Exploration{Board: board}
	var err error
	if out.Posts, err = explored(ctx, q, board); err != nil {
		return out, err
	}
	if out.Types, out.Stages, err = defined(ctx, q, board, "", false); err != nil {
		return out, err
	}
	if out.Steps, _, err = bareSteps(ctx, q, "p.board = ?", false, board); err != nil {
		return out, err
	}
	out.Marks, err = bareMarks(ctx, q, "p.board = ?", false, board)
	return out, err
}

func explored(ctx context.Context, q querier, board string) ([]post.ExploredPost, error) {
	rs, err := q.QueryContext(ctx, `SELECT p.n, coalesce(r.n, p.n), p.title, p.body, p.harness, p.session, p.node, p.created
		FROM posts p LEFT JOIN posts r ON r.pk = p.thread WHERE p.board = ? ORDER BY p.n`, board)
	if err != nil {
		return nil, err
	}
	out := []post.ExploredPost{}
	for rs.Next() {
		var p post.ExploredPost
		var title, body, harness, session, node string
		if err := rs.Scan(&p.ID, &p.Thread, &title, &body, &harness, &session, &node, &p.Created); err != nil {
			_ = rs.Close()
			return nil, err
		}
		p.Heading, p.Author = post.Heading(p.ID, title, body), post.Author(harness, session, node)
		out = append(out, p)
	}
	return out, rs.Close()
}

// defined returns a board's types and stages that where, which names the
// row x, selects besides, as defKind's list does.
func defined(ctx context.Context, q querier, board, where string, all bool, args ...any) ([]post.Type, []post.Stage, error) {
	ts, err := typeKind.list(ctx, q, board, where, all, args...)
	if err != nil {
		return nil, nil, err
	}
	ss, err := stageKind.list(ctx, q, board, where, all, args...)
	if err != nil {
		return nil, nil, err
	}
	types, stages := []post.Type{}, []post.Stage{}
	for _, t := range ts {
		types = append(types, t.typ(board))
	}
	for _, st := range ss {
		stages = append(stages, st.stage(board))
	}
	return types, stages, nil
}

// gone returns what the board had, and what each of it was before.
func gone(ctx context.Context, q querier, board string) (post.Exploration, error) {
	var out post.Exploration
	var err error
	if out.Types, out.Stages, err = defined(ctx, q, board, " AND x.ended IS NOT NULL", true); err != nil {
		return out, err
	}
	if out.Steps, _, err = bareSteps(ctx, q, "p.board = ? AND x.ended IS NOT NULL", true, board); err != nil {
		return out, err
	}
	out.Marks, err = bareMarks(ctx, q, "p.board = ? AND x.ended IS NOT NULL", true, board)
	return out, err
}

// Import gives the board what a document has and the board doesn't, as one
// change, or, if the document is refused, nothing.
func (s *Store) Import(ctx context.Context, who post.Identity, board string, req post.ImportRequest) (post.Imported, error) {
	var out post.Imported
	err := s.change(ctx, who, board, func(c *changer) error {
		has, err := exploration(ctx, c.tx, board)
		if err != nil {
			return err
		}
		had, err := gone(ctx, c.tx, board)
		if err != nil {
			return err
		}
		plan, err := post.DocRecord{Board: board, Has: has.Has(), Now: has.Export(), Gone: had.Export()}.Plan(req)
		if err != nil {
			return err
		}
		out = plan.Imported
		if req.Check {
			return nil
		}
		if err := c.add(ctx, plan); err != nil {
			return err
		}
		out.Change, err = c.made(ctx)
		return err
	})
	return out, err
}

// add gives the board what a plan adds.
func (c *changer) add(ctx context.Context, p post.Plan) error {
	for i, t := range p.Added.Types {
		if err := c.insert(ctx, typeKind, t.ID, 0, p.Types[i]); err != nil {
			return err
		}
	}
	for i, t := range p.Added.Stages {
		if err := c.insert(ctx, stageKind, t.ID, 0, p.Stages[i]); err != nil {
			return err
		}
	}
	for _, t := range p.Added.Steps {
		num, err := c.num(ctx)
		if err != nil {
			return err
		}
		if _, err := c.tx.ExecContext(ctx, "INSERT INTO steps (post, title, text, given) SELECT pk, ?, ?, ? FROM posts WHERE board = ? AND n = ?",
			t.Title, t.Text, num, c.board, t.Post); err != nil {
			return err
		}
	}
	for i, m := range p.Added.Marks {
		num, err := c.num(ctx)
		if err != nil {
			return err
		}
		arg := p.Marks[i]
		if arg.Key == post.KeyDue {
			if arg.Word, err = post.DueTime(arg.Word, c.s.now()); err != nil {
				return err
			}
		}
		if _, err := c.tx.ExecContext(ctx, `INSERT INTO marks (post, key, target, word, title, text, given)
			SELECT pk, ?, (SELECT t.pk FROM posts t WHERE t.board = p.board AND t.n = ?), ?, ?, ?, ? FROM posts p WHERE p.board = ? AND p.n = ?`,
			arg.Key, arg.To, arg.Word, m.Title, m.Text, num, c.board, m.Post); err != nil {
			return err
		}
	}
	return nil
}

// made returns the change, or nil if nothing changed.
func (c *changer) made(ctx context.Context) (*post.Change, error) {
	if c.id == 0 {
		return nil, nil
	}
	ch, err := changeOf(ctx, c.tx, c.board, c.id)
	return &ch, err
}

// changeOf returns the board's change id.
func changeOf(ctx context.Context, q querier, board string, id int64) (post.Change, error) {
	var ch post.Change
	var a post.Actor
	err := q.QueryRowContext(ctx, "SELECT id, created, harness, session, node, carrier, model FROM changes WHERE board = ? AND id = ?", board, id).
		Scan(&ch.ID, &ch.Time, &a.Harness, &a.Session, &a.Node, &a.Carrier, &a.Model)
	if errors.Is(err, sql.ErrNoRows) {
		return ch, post.Errorf(post.NotFound, "board %s has no change %d: agora explore changes lists those that can be taken back", board, id)
	}
	ch.Author, ch.Carrier, ch.Model = a.Author(), a.CarrierAuthor(), a.Model
	return ch, err
}

// onlyAdded is the condition that the change c has if it ended nothing.
const onlyAdded = `NOT EXISTS (SELECT 1 FROM marks x WHERE x.ended = c.id) AND NOT EXISTS (SELECT 1 FROM steps x WHERE x.ended = c.id)
	AND NOT EXISTS (SELECT 1 FROM types x WHERE x.ended = c.id) AND NOT EXISTS (SELECT 1 FROM stages x WHERE x.ended = c.id)`

// Changes returns the board's changes that can be taken back and gave at
// least least things that the board still has, newest first, at most n.
func (s *Store) Changes(ctx context.Context, board string, n, least int) ([]post.Made, error) {
	out := []post.Made{}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkBoard(ctx, tx, board); err != nil {
			return err
		}
		rs, err := tx.QueryContext(ctx, `SELECT * FROM (
				SELECT c.id, c.created, c.harness, c.session, c.node, c.carrier, c.model,
				(SELECT count(*) FROM types x WHERE x.given = c.id AND x.ended IS NULL) AS types,
				(SELECT count(*) FROM stages x WHERE x.given = c.id AND x.ended IS NULL) AS stages,
				(SELECT count(*) FROM steps x WHERE x.given = c.id AND x.ended IS NULL) AS steps,
				(SELECT count(*) FROM marks x WHERE x.given = c.id AND x.ended IS NULL) AS marks
				FROM changes c WHERE c.board = ? AND `+onlyAdded+`)
			WHERE types + stages + steps + marks >= ? ORDER BY id DESC LIMIT ?`, board, least, n)
		if err != nil {
			return err
		}
		for rs.Next() {
			var m post.Made
			var a post.Actor
			if err := rs.Scan(&m.Change.ID, &m.Change.Time, &a.Harness, &a.Session, &a.Node, &a.Carrier, &a.Model, &m.Types, &m.Stages, &m.Steps, &m.Marks); err != nil {
				_ = rs.Close()
				return err
			}
			m.Change.Author, m.Change.Carrier, m.Change.Model = a.Author(), a.CarrierAuthor(), a.Model
			out = append(out, m)
		}
		return rs.Close()
	})
	return out, err
}

// Undo takes a change of the board back, as one change of its own: it ends
// what that change gave and the board still has.
func (s *Store) Undo(ctx context.Context, who post.Identity, board string, change int64) (post.Undone, error) {
	var out post.Undone
	err := s.change(ctx, who, board, func(c *changer) error {
		var err error
		if out.Undid, err = changeOf(ctx, c.tx, board, change); err != nil {
			return err
		}
		var only bool
		if err := c.tx.QueryRowContext(ctx, "SELECT "+onlyAdded+" FROM changes c WHERE c.id = ?", change).Scan(&only); err != nil {
			return err
		}
		if !only {
			return post.Errorf(post.Conflict, "change %d can't be taken back: it replaced, took back, cleared, or removed something, which that wouldn't bring back", change)
		}
		ended, kept, err := c.undo(ctx, change)
		if err != nil {
			return err
		}
		out.Ended, out.Kept = ended.Export(), kept.Export()
		out.Ended.Agora, out.Kept.Agora = "", ""
		out.Change, err = c.made(ctx)
		return err
	})
	return out, err
}

// undo ends what a change gave and the board still has, and returns it, and
// the types and stages that it keeps because a mark has them.
func (c *changer) undo(ctx context.Context, change int64) (ended, kept post.Exploration, err error) {
	if ended.Steps, _, err = bareSteps(ctx, c.tx, "p.board = ? AND x.given = ?", false, c.board, change); err != nil {
		return ended, kept, err
	}
	if ended.Marks, err = bareMarks(ctx, c.tx, "p.board = ? AND x.given = ?", false, c.board, change); err != nil {
		return ended, kept, err
	}
	if len(ended.Steps)+len(ended.Marks) > 0 {
		for _, table := range []string{"steps", "marks"} {
			if err := c.endGiven(ctx, table, "", change); err != nil {
				return ended, kept, err
			}
		}
	}
	types, stages, err := defined(ctx, c.tx, c.board, " AND x.given = ?", false, change)
	if err != nil {
		return ended, kept, err
	}
	for _, t := range types {
		if t.Marks > 0 {
			kept.Types = append(kept.Types, t)
			continue
		}
		ended.Types = append(ended.Types, t)
		if err := c.endGiven(ctx, "types", t.ID, change); err != nil {
			return ended, kept, err
		}
	}
	for _, t := range stages {
		if t.Marks > 0 {
			kept.Stages = append(kept.Stages, t)
			continue
		}
		ended.Stages = append(ended.Stages, t)
		if err := c.endGiven(ctx, "stages", t.ID, change); err != nil {
			return ended, kept, err
		}
	}
	return ended, kept, nil
}

// endGiven ends what a change gave and the board still has in a table, or
// only the type or stage id, unless that is empty.
func (c *changer) endGiven(ctx context.Context, table, id string, change int64) error {
	num, err := c.num(ctx)
	if err != nil {
		return err
	}
	query, args := "UPDATE "+table+" SET ended = ? WHERE given = ? AND ended IS NULL", []any{num, change}
	if id != "" {
		query, args = query+" AND id = ?", append(args, id)
	}
	_, err = c.tx.ExecContext(ctx, query, args...)
	return err
}
