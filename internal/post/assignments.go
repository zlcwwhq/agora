package post

import (
	"fmt"
	"strings"
	"time"
)

// Assignments, as api/cli.md's Assignments says: the marks assignee and
// due, and what agora status shows of the work that they assign.

// KeyOfWork reports whether key is assignee or due, which say whose a
// post's work is and by when, not what the exploration found: the map
// ignores them.
func KeyOfWork(key string) bool { return key == KeyAssignee || key == KeyDue }

// ParseAssignee returns the identity that s gives as an assignee mark's
// value, as a mention writes it, with or without @, but never a harness
// alone, as HARNESS/SESSION, without @.
func ParseAssignee(s string) (string, error) {
	v := strings.TrimPrefix(s, "@")
	m, n, ok := MentionAt(0, "@"+v)
	if !ok || n != len(v)+1 || m.Session == "" {
		return "", Errorf(Invalid, "invalid assignee %q: want an identity as a mention writes it, HARNESS/SESSION, such as codex/ops or @codex/019a, never a harness alone", s)
	}
	return m.String(), nil
}

// dueError is the error of a time that a due mark can't have.
func dueError(s string) error {
	return Errorf(Invalid, "invalid time %q: want an RFC 3339 time, such as 2026-12-07T15:40:00+01:00, or +DURATION, such as +25m or +2h", s)
}

// CheckDue returns an error of kind Invalid unless s is a due mark's time,
// RFC 3339 or +DURATION, a duration as ParseSince takes it.
func CheckDue(s string) error {
	_, err := DueTime(s, time.Time{})
	return err
}

// DueTime returns the time that s, a due mark's time, gives when the mark
// is given at now, as the server keeps it: RFC 3339, to the second, in
// now's offset.
func DueTime(s string, now time.Time) (string, error) {
	var t time.Time
	if d, ok := strings.CutPrefix(s, "+"); ok {
		n, err := ParseSince(d)
		if err != nil {
			return "", dueError(s)
		}
		t = now.Add(n)
	} else {
		var err error
		if t, err = time.Parse(time.RFC3339, s); err != nil {
			return "", dueError(s)
		}
	}
	return t.In(now.Location()).Truncate(time.Second).Format(time.RFC3339), nil
}

// The states of a post's work, as <status> has them.
const (
	WorkOpen     = "open"
	WorkOverdue  = "overdue"
	WorkFinished = "finished"
)

// The activities of an assignee, as <status> has them.
const (
	ActivityPost    = "post"
	ActivityEdit    = "edit"
	ActivityMessage = "message"
)

// Status is a post's work, as api/cli.md's <status> shape.
type Status struct {
	ID     int64 `json:"id"`
	Thread int64 `json:"thread"`
	// Title is a thread's first post's title, and Opening a reply's
	// opening, as agora show --index writes it; the other is empty.
	Title   string `json:"title"`
	Opening string `json:"opening"`
	Author  string `json:"author"`
	// State is WorkOpen, WorkOverdue, or WorkFinished.
	State string `json:"state"`
	// Due is the time of its due mark, or nil.
	Due         *string `json:"due"`
	ThreadState string  `json:"thread_state"`
	// Version is its latest version, and Edited the time of its last
	// edit, or nil.
	Version   int         `json:"version"`
	Edited    *string     `json:"edited"`
	Assignees []Assignee  `json:"assignees"`
	Reviews   []Review    `json:"reviews"`
	Votes     StatusVotes `json:"votes"`
}

// Assignee is a post's assignee mark, with what the readers that it names
// did, as <status> has it.
type Assignee struct {
	Assignee string `json:"assignee"`
	Given    Change `json:"given"`
	// Replies are their posts after the post in its thread, and Replied
	// the time of the last, or nil.
	Replies []int64 `json:"replies"`
	Replied *string `json:"replied"`
	// Active is the time of their latest post, edit, or message, or nil,
	// and Activity which it was, or empty.
	Active   *string `json:"active"`
	Activity string  `json:"activity"`
}

// Review is a post with a reviews mark whose value is the post, by its
// author, and On, the post's version when it was written.
type Review struct {
	Post    int64  `json:"post"`
	Author  string `json:"author"`
	Created string `json:"created"`
	On      int    `json:"on"`
}

// StatusVotes counts a post's votes, and those cast on an earlier version
// than its latest.
type StatusVotes struct {
	Up      int `json:"up"`
	Down    int `json:"down"`
	Earlier int `json:"earlier"`
}

// StatusRequest is what agora status asks: post Post's work alone, unless
// it is 0, else the posts with an assignee mark that names the request's
// reader, with Mine, or with one of the value Assignee, unless it is
// empty, and with All, also those whose work is finished.
type StatusRequest struct {
	Post     int64
	Assignee string
	Mine     bool
	All      bool
}

// Check returns the request with its assignee as a mark keeps it, or an
// error of kind Invalid if it isn't one, or if Mine and Assignee are both
// given.
func (r StatusRequest) Check() (StatusRequest, error) {
	if r.Post < 0 {
		return r, Errorf(Invalid, "invalid post %d: want a post's id", r.Post)
	}
	if r.Assignee == "" {
		return r, nil
	}
	if r.Mine {
		return r, Errorf(Invalid, "mine and assignee exclude each other")
	}
	var err error
	r.Assignee, err = ParseAssignee(r.Assignee)
	return r, err
}

// Clock writes t, RFC 3339, as HH:MM in its offset when that is the day of
// now there, and else as YYYY-MM-DD HH:MM. It writes anything else as it
// is.
func Clock(t string, now time.Time) string {
	at, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return t
	}
	ay, am, ad := at.Date()
	ny, nm, nd := now.In(at.Location()).Date()
	if ay == ny && am == nm && ad == nd {
		return at.Format("15:04")
	}
	return at.Format("2006-01-02 15:04")
}

// Line writes what the assignee did, as agora status writes it, such as
// codex/ops replied #9 at 15:31, active 15:31, its times as Clock writes
// them.
func (a Assignee) Line(now time.Time) string {
	s := a.Assignee + " no reply"
	if n := len(a.Replies); n > 0 && a.Replied != nil {
		s = fmt.Sprintf("%s replied #%d at %s", a.Assignee, a.Replies[n-1], Clock(*a.Replied, now))
	}
	if a.Active == nil {
		return s + ", inactive"
	}
	return s + ", active " + Clock(*a.Active, now)
}

// AssigneesLine is the line of an event about overdue work with its
// assignees, as Line writes them, or no assignees.
func AssigneesLine(as []Assignee, now time.Time) string {
	if len(as) == 0 {
		return "no assignees"
	}
	var lines []string
	for _, a := range as {
		lines = append(lines, a.Line(now))
	}
	return "assignees: " + strings.Join(lines, "; ")
}
