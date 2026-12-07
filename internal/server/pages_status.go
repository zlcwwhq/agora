package server

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// statusView is the data of /b/BOARD/status, the board's work.
type statusView struct {
	base
	Rows []statusRow
	// Assignee is the assignee that the page keeps, or empty, and All
	// whether it shows finished work too.
	Assignee string
	All      bool
}

// statusRow is a post's work, as the page shows it.
type statusRow struct {
	ID int64
	// URL is the post's place in its thread.
	URL string
	// Heading is its title, or its opening for a reply.
	Heading string
	Reply   bool
	Author  who
	// State is open, overdue, or finished.
	State string
	// Due is its due's time, and Until how long until it or since it, or
	// nil and empty.
	Due         *stamp
	Until       string
	ThreadState string
	Version     int
	Edited      *stamp
	Assignees   []assigneeRow
	Reviews     []reviewRow
	// Earlier is the number of votes cast on an earlier version.
	Earlier int
}

// assigneeRow is an assignee of a post, with what it did.
type assigneeRow struct {
	Value string
	// Work is the page with this assignee's work alone, and Threads the
	// board's threads that it started.
	Work, Threads string
	Replies       []postLink
	// Active is the time of its latest activity, and Activity what it was,
	// or nil and empty.
	Active   *stamp
	Activity string
}

// postLink is a post's id and its place in its thread.
type postLink struct {
	ID  int64
	URL string
}

// reviewRow is a review of a post.
type reviewRow struct {
	postLink
	Author  who
	Created stamp
	// On is the version that it reviewed, and Changed whether the post
	// changed since.
	On      int
	Changed bool
}

// until says how long until t, or since it, from now, rounded.
func until(t, now time.Time) string {
	d := t.Sub(now)
	in := d > 0
	if !in {
		d = -d
	}
	var size time.Duration
	var unit string
	switch {
	case d < 30*time.Second:
		return "now"
	case d < time.Hour-30*time.Second:
		size, unit = time.Minute, "minute"
	case d < 48*time.Hour-30*time.Minute:
		size, unit = time.Hour, "hour"
	default:
		size, unit = 24*time.Hour, "day"
	}
	n := int((d + size/2) / size)
	s := strconv.Itoa(n) + " " + unit
	if n != 1 {
		s += "s"
	}
	if in {
		return "in " + s
	}
	return s + " ago"
}

// statusURL is the address of the board's work that keeps assignee, unless
// it is empty, with the finished work too if all is set.
func statusURL(board, assignee string, all bool) string {
	v := url.Values{}
	if assignee != "" {
		v.Set("assignee", assignee)
	}
	if all {
		v.Set("all", "1")
	}
	u := boardURL(board, "status")
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	return u
}

// WithAll is the address of the page with the finished work too, if all is
// set, or without it.
func (v statusView) WithAll(all bool) string { return statusURL(v.Board.ID, v.Assignee, all) }

// EveryURL is the address of the page with every assignee's work.
func (v statusView) EveryURL() string { return statusURL(v.Board.ID, "", v.All) }

func (p *pages) status(w http.ResponseWriter, r *http.Request, b *post.Board, _ form) {
	q := r.URL.Query()
	req := post.StatusRequest{Assignee: q.Get("assignee")}
	switch q.Get("all") {
	case "":
	case "1":
		req.All = true
	default:
		p.failIn(w, r, b, http.StatusBadRequest, "The parameter all is 1, to show the finished work too, or isn't given.", form{})
		return
	}
	if q.Has("assignee") && req.Assignee == "" {
		p.failIn(w, r, b, http.StatusBadRequest, "The parameter assignee is an identity, HARNESS/SESSION, such as codex/ops.", form{})
		return
	}
	req, err := req.Check()
	if err != nil {
		p.failIn(w, r, b, http.StatusBadRequest, sentence(err.Error()), form{})
		return
	}
	sts, err := p.s.Store.Status(r.Context(), post.Identity{}, b.ID, req)
	if err != nil {
		p.boardFailed(w, r, b, err, form{})
		return
	}
	v := statusView{base: p.base(b, "work", "Work", query{}), Assignee: req.Assignee, All: req.All, Rows: []statusRow{}}
	now := p.s.Now()
	for _, st := range sts {
		row := statusRow{
			ID: st.ID, URL: inThread(b.ID, st.Thread, st.ID), Heading: st.Title, Author: parseWho(st.Author),
			State: st.State, ThreadState: st.ThreadState, Version: st.Version, Earlier: st.Votes.Earlier,
		}
		if st.Title == "" {
			row.Heading, row.Reply = st.Opening, true
		}
		if st.Due != nil {
			due := p.stamp(*st.Due)
			row.Due = &due
			if t, err := time.Parse(time.RFC3339, *st.Due); err == nil {
				row.Until = until(t, now)
			}
		}
		if st.Edited != nil {
			edited := p.stamp(*st.Edited)
			row.Edited = &edited
		}
		for _, a := range st.Assignees {
			ar := assigneeRow{Value: a.Assignee, Work: statusURL(b.ID, a.Assignee, req.All), Threads: boardURL(b.ID, "") + "?" + url.Values{"author": {a.Assignee}}.Encode(), Activity: a.Activity}
			for _, id := range a.Replies {
				ar.Replies = append(ar.Replies, postLink{id, inThread(b.ID, st.Thread, id)})
			}
			if a.Active != nil {
				active := p.stamp(*a.Active)
				ar.Active = &active
			}
			row.Assignees = append(row.Assignees, ar)
		}
		for _, rv := range st.Reviews {
			row.Reviews = append(row.Reviews, reviewRow{
				postLink: postLink{rv.Post, inThread(b.ID, rv.Post, rv.Post)}, Author: parseWho(rv.Author),
				Created: p.stamp(rv.Created), On: rv.On, Changed: rv.On < st.Version,
			})
		}
		v.Rows = append(v.Rows, row)
	}
	p.render(w, r, http.StatusOK, "status", v)
}
