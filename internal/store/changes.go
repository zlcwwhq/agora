package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/zlcwwhq/agora/internal/post"
)

// Marks, steps, types, and stages are rows that a change gave and, once they
// were taken back, replaced, cleared, or removed, one that ended them. Rows
// that ended stay.

// changer makes what one request changes on a board one change: it records
// the change when the request first changes something.
type changer struct {
	s     *Store
	tx    *sql.Tx
	board string
	a     post.Actor
	id    int64
}

// change runs f as who, on a board that exists, in one transaction. As it
// may change due marks, it wakes RunDue once it is done.
func (s *Store) change(ctx context.Context, who post.Identity, board string, f func(c *changer) error) error {
	defer s.wakeDue()
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := checkBoard(ctx, tx, board); err != nil {
			return err
		}
		a, err := actor(ctx, tx, board, who)
		if err != nil {
			return err
		}
		if err := a.MayAct(); err != nil {
			return err
		}
		return f(&changer{s: s, tx: tx, board: board, a: a})
	})
}

// num returns the change's number, recording the change if it isn't yet.
func (c *changer) num(ctx context.Context) (int64, error) {
	if c.id != 0 {
		return c.id, nil
	}
	err := c.tx.QueryRowContext(ctx, `INSERT INTO changes (board, created, harness, session, node, carrier, model)
		VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		c.board, c.s.stamp(), c.a.Harness, c.a.Session, c.a.Node, c.a.Carrier, c.a.Model).Scan(&c.id)
	return c.id, err
}

// end ends the row of table, one of marks, steps, types, and stages, whose
// key, in the column key, is pk.
func (c *changer) end(ctx context.Context, table, key string, pk int64) error {
	id, err := c.num(ctx)
	if err != nil {
		return err
	}
	_, err = c.tx.ExecContext(ctx, "UPDATE "+table+" SET ended = ? WHERE "+key+" = ?", id, pk)
	return err
}

// changeColumns selects the columns that changeScan reads, of the change
// that gave a row, as g, and the one that ended it, as e, which changeJoins
// joins to the row, as x.
const (
	changeColumns = `g.id, g.created, g.harness, g.session, g.node, g.carrier, g.model,
		coalesce(e.id, 0), coalesce(e.created, ''), coalesce(e.harness, ''), coalesce(e.session, ''), coalesce(e.node, ''), coalesce(e.carrier, ''), coalesce(e.model, '')`
	changeJoins = ` JOIN changes g ON g.id = x.given LEFT JOIN changes e ON e.id = x.ended `
)

// changeScan holds what changeColumns select.
type changeScan struct {
	given, ended struct {
		id int64
		at string
		by post.Actor
	}
}

func (c *changeScan) dest() []any {
	g, e := &c.given, &c.ended
	return []any{
		&g.id, &g.at, &g.by.Harness, &g.by.Session, &g.by.Node, &g.by.Carrier, &g.by.Model,
		&e.id, &e.at, &e.by.Harness, &e.by.Session, &e.by.Node, &e.by.Carrier, &e.by.Model,
	}
}

// changes returns the change that gave the row, and the one that ended it,
// nil if none did.
func (c *changeScan) changes() (post.Change, *post.Change) {
	g, e := c.given, c.ended
	given := post.Change{ID: g.id, Time: g.at, Author: g.by.Author(), Carrier: g.by.CarrierAuthor(), Model: g.by.Model}
	if e.id == 0 {
		return given, nil
	}
	return given, &post.Change{ID: e.id, Time: e.at, Author: e.by.Author(), Carrier: e.by.CarrierAuthor(), Model: e.by.Model}
}

// onlyCurrent is the condition that a query has, after another one, unless
// all is true.
func onlyCurrent(all bool) string {
	if all {
		return ""
	}
	return " AND x.ended IS NULL"
}

// refsIn returns the posts that a sentence of post n refers to, as far as
// they exist.
func refsIn(ctx context.Context, q querier, board string, n int64, text string) ([]int64, error) {
	out := []int64{}
	for _, id := range post.Refs(text) {
		if id == n {
			continue
		}
		var ok bool
		if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM posts WHERE board = ? AND n = ?)", board, id).Scan(&ok); err != nil {
			return nil, err
		}
		if ok {
			out = append(out, id)
		}
	}
	return out, nil
}

// postKeys returns the key of post id of a board, and its thread's id.
func postKeys(ctx context.Context, q querier, board string, id int64) (pk, thread int64, err error) {
	err = q.QueryRowContext(ctx, `SELECT p.pk, coalesce(r.n, p.n) FROM posts p LEFT JOIN posts r ON r.pk = p.thread
		WHERE p.board = ? AND p.n = ?`, board, id).Scan(&pk, &thread)
	if errors.Is(err, sql.ErrNoRows) {
		err = post.NoPost(board, id)
	}
	return pk, thread, err
}
