package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

const (
	// defaultRoomLog is the number of messages that /r/ROOM shows without n,
	// and by how much its link to earlier ones makes n larger.
	defaultRoomLog = 100
	// maxFragment is the most messages that /r/ROOM/messages answers.
	maxFragment = 100
	// defaultRoomHold is how long /r/ROOM/messages holds a request that has
	// no new messages to answer.
	defaultRoomHold = 30 * time.Second
)

func (p *pages) routeRooms(mux *http.ServeMux) {
	rooms := handlers{http.MethodGet: p.rooms}
	say := handlers{http.MethodGet: p.roomMessages}
	// Without a person, the address that removes members takes no method
	// at all: 405, as the other forms' addresses answer their POST.
	remove := handlers{http.MethodPost: nil}
	closing := handlers{http.MethodPost: nil}
	reopening := handlers{http.MethodPost: nil}
	if p.forms {
		rooms[http.MethodPost] = p.createRoom
		say[http.MethodPost] = p.say
		remove[http.MethodPost] = p.removeMember
		closing[http.MethodPost] = p.closeRoom(true)
		reopening[http.MethodPost] = p.closeRoom(false)
	}
	mux.HandleFunc("/rooms", p.handle(rooms))
	mux.HandleFunc("/r/{room}", p.handle(handlers{http.MethodGet: p.room}))
	mux.HandleFunc("/r/{room}/messages", p.handle(say))
	mux.HandleFunc("/r/{room}/members/remove", p.handle(remove))
	mux.HandleFunc("/r/{room}/close", p.handle(closing))
	mux.HandleFunc("/r/{room}/reopen", p.handle(reopening))
}

// closeRoom returns the handler that closes a room, as the person, or, when
// closed is false, reopens it.
func (p *pages) closeRoom(closed bool) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := p.readForm(w, r); !ok {
			return
		}
		id := r.PathValue("room")
		if err := post.CheckRoom(id); err != nil {
			p.failRooms(w, r, http.StatusBadRequest, sentence(err.Error()), form{})
			return
		}
		if _, err := p.s.Store.BindRoom(r.Context(), p.s.Person, id, post.RoomBinding{Closed: &closed}); err != nil {
			p.roomFailed(w, r, err, form{})
			return
		}
		http.Redirect(w, r, "/r/"+id, http.StatusSeeOther)
	}
}

// chatPolicy is the Content-Security-Policy of a room's page: the one that
// lets only the script with this random value run, as policyFor says, which
// also may send requests to the server's own origin.
func chatPolicy(nonce string) string {
	return "default-src 'none'; script-src 'nonce-" + nonce + "'; connect-src 'self'; " + strings.TrimPrefix(security, "default-src 'none'; ")
}

// roomRow is a room in the list of rooms, and the head of a room's page.
type roomRow struct {
	ID, Title string
	// Board is the board that it is bound to, empty if none.
	Board                      string
	Messages, Members, Present int
	Creator                    who
	CreatorIcon                template.HTML
	Created                    stamp
	// Active is the time of the room's last message, or nil if it has none,
	// and Closed when it was closed, nil while it is open.
	Active, Closed *stamp
}

func (p *pages) roomRow(r post.Room) roomRow {
	creator := parseWho(r.Creator)
	row := roomRow{
		ID: r.ID, Title: r.Title, Board: r.Board, Messages: r.Messages, Members: r.Members, Present: r.Present,
		Creator: creator, CreatorIcon: icon(creator.Harness), Created: p.stamp(r.Created),
	}
	if r.LastActivity != "" {
		a := p.stamp(r.LastActivity)
		row.Active = &a
	}
	if r.Closed != nil {
		c := p.stamp(*r.Closed)
		row.Closed = &c
	}
	return row
}

// roomForm is what the form that creates a room holds, with the nonce that
// keeps it from creating the room twice.
type roomForm struct {
	ID, Title, Board, Reason, Nonce string
}

// roomsView is the data of /rooms.
type roomsView struct {
	base
	Rooms []roomRow
	// Messages is the number of messages in every room.
	Messages int
	Form     roomForm
}

func (p *pages) rooms(w http.ResponseWriter, r *http.Request) {
	p.showRooms(w, r, http.StatusOK, roomForm{})
}

// showRooms shows every room, with the form that creates one holding f.
func (p *pages) showRooms(w http.ResponseWriter, r *http.Request, status int, f roomForm) {
	if f.Nonce == "" {
		f.Nonce = newNonce()
	}
	rs, err := p.s.Store.Rooms(r.Context())
	if err != nil {
		p.roomFailed(w, r, err, form{Title: f.Title})
		return
	}
	v := roomsView{base: p.base(nil, "rooms", "Rooms", query{}), Form: f}
	for _, room := range rs {
		v.Rooms = append(v.Rooms, p.roomRow(room))
		v.Messages += room.Messages
	}
	p.render(w, r, status, "rooms", v)
}

func (p *pages) createRoom(w http.ResponseWriter, r *http.Request) {
	typed, ok := p.readForm(w, r)
	if !ok {
		return
	}
	f := roomForm{ID: r.PostForm.Get("id"), Title: typed.Title, Board: strings.TrimSpace(r.PostForm.Get("board")), Nonce: typed.Nonce}
	room, _, err := p.s.Store.CreateRoom(r.Context(), p.s.Person, post.NewRoom{ID: f.ID, Title: f.Title, Board: f.Board, Nonce: f.Nonce})
	if k := post.KindOf(err); k == post.Invalid || k == post.Conflict || (k == post.NotFound && f.Board != "") {
		f.Reason = sentence(err.Error())
		p.showRooms(w, r, http.StatusBadRequest, f)
		return
	}
	if err != nil {
		p.roomFailed(w, r, err, form{Title: f.Title})
		return
	}
	http.Redirect(w, r, "/r/"+room.ID, http.StatusSeeOther)
}

// messageRow is a room's message as its page and /r/ROOM/messages show it.
type messageRow struct {
	ID   int64
	Who  who
	Icon template.HTML
	// Via is the session that said it as the member, and Model the model,
	// either empty.
	Via, Model string
	Created    stamp
	Body       template.HTML
	// Post, for a board event, is its post, as "#ID on BOARD", and Link
	// the post's address, empty when the post is gone.
	Post, Link string
}

// messageItem is a message as a room's page lists it, or the board events
// that follow each other, folded.
type messageItem struct {
	Message *messageRow
	Events  []messageRow
}

// ID is the id of the item's last message, which the page's script asks
// for the messages after.
func (i messageItem) ID() int64 {
	if i.Message != nil {
		return i.Message.ID
	}
	return i.Events[len(i.Events)-1].ID
}

// messageRows returns the items of messages, rendering their bodies and
// folding the board events that follow each other.
func (p *pages) messageRows(ctx context.Context, ms []post.Message) ([]messageItem, error) {
	// Messages have no attachments, and show those of posts only.
	find := p.findAttachment(ctx, "", nil)
	items := make([]messageItem, 0, len(ms))
	for _, m := range ms {
		body, err := renderMessage(m, find)
		if err != nil {
			return nil, err
		}
		row := messageRow{
			ID: m.ID, Who: parseWho(m.Author), Icon: icon(m.Harness), Via: m.Carrier, Model: m.Model,
			Created: p.stamp(m.Created), Body: body,
		}
		if m.Kind != post.KindBoard || m.Post == nil {
			items = append(items, messageItem{Message: &row})
			continue
		}
		row.Post = fmt.Sprintf("#%d on %s", *m.Post, m.Board)
		switch _, err := p.s.Store.Get(ctx, m.Board, *m.Post); {
		case err == nil:
			row.Link = fmt.Sprintf("/b/%s/t/%d#%d", m.Board, *m.Post, *m.Post)
		case post.KindOf(err) != post.NotFound:
			return nil, err
		}
		if n := len(items); n > 0 && items[n-1].Message == nil {
			items[n-1].Events = append(items[n-1].Events, row)
		} else {
			items = append(items, messageItem{Events: []messageRow{row}})
		}
	}
	return items, nil
}

// checkRow is a member of a room's roster as its page shows it, with its
// check.
type checkRow struct {
	Member   string
	Icon     template.HTML
	Ready    bool
	Problems []string
}

// memberRow is a room's member as its page shows it.
type memberRow struct {
	// Key is the member as HARNESS/NAME, in full, which the form that
	// removes it sends.
	Key            string
	Harness, Short string
	Icon           template.HTML
	Present        bool
	// Via is the carrier of a member with a name of its own, or empty.
	Via    string
	Active stamp
	// Delivered is when a delivery to it last succeeded, if one did;
	// Failure its last failure, if any.
	Delivered *stamp
	Failure   *failureRow
}

// failureRow is a member's last failure as its room's page shows it: since
// when it fails while it is undeliverable.
type failureRow struct {
	Error string
	At    stamp
	Since *stamp
}

// roomView is the data of /r/ROOM.
type roomView struct {
	base
	Room     roomRow
	Messages []messageItem
	Members  []memberRow
	// Roster is the room's roster, each member with its check.
	Roster []checkRow
	// After is the id of the last message shown, or 0, which the script asks
	// for the messages after.
	After int64
	// Earlier is the address of the page with more earlier messages, or empty
	// if it shows the first.
	Earlier string
	Form    form
	// Script is the random value of the answer, which lets the script run.
	Script string
}

// room shows /r/ROOM, a room's last messages and members.
func (p *pages) room(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("room")
	if err := post.CheckRoom(id); err != nil {
		p.failRooms(w, r, http.StatusBadRequest, sentence(err.Error()), form{})
		return
	}
	n := defaultRoomLog
	if s := r.URL.Query().Get("n"); s != "" {
		var err error
		if n, err = strconv.Atoi(s); err != nil || n < 1 {
			p.failRooms(w, r, http.StatusBadRequest, fmt.Sprintf("Show at least 1 message, not %q.", s), form{})
			return
		}
	}
	f := form{}
	if p.forms {
		f.Nonce = newNonce()
	}
	p.showRoom(w, r, http.StatusOK, id, n, f)
}

// showRoom shows the last n messages of a room, with the form that says one
// holding f. It reads only: a member is made present, and its cursor moved,
// by what it asks as the member, not by what pages show.
func (p *pages) showRoom(w http.ResponseWriter, r *http.Request, status int, id string, n int, f form) {
	ctx := r.Context()
	rooms, err := p.s.Store.Rooms(ctx)
	if err != nil {
		p.roomFailed(w, r, err, f)
		return
	}
	i := slices.IndexFunc(rooms, func(room post.Room) bool { return room.ID == id })
	if i < 0 {
		p.failRooms(w, r, http.StatusNotFound, fmt.Sprintf("There is no room “%s” on this server.", id), f)
		return
	}
	ms, err := p.s.Store.Messages(ctx, id, post.LogQuery{N: n})
	if err != nil {
		p.roomFailed(w, r, err, f)
		return
	}
	members, err := p.s.Store.Members(ctx, id)
	if err != nil {
		p.roomFailed(w, r, err, f)
		return
	}
	v := roomView{base: p.base(nil, "room", rooms[i].Title, query{}), Room: p.roomRow(rooms[i]), Form: f, Script: rand.Text()}
	if v.Messages, err = p.messageRows(ctx, ms); err != nil {
		p.roomFailed(w, r, err, f)
		return
	}
	if len(ms) > 0 {
		v.After = ms[len(ms)-1].ID
		if ms[0].ID > 1 {
			v.Earlier = fmt.Sprintf("/r/%s?n=%d", id, n+defaultRoomLog)
		}
	}
	for _, m := range members {
		row := memberRow{
			Key: m.Harness + "/" + m.Name, Harness: m.Harness, Short: strings.TrimPrefix(m.Member, m.Harness+"/"), Icon: icon(m.Harness),
			Present: m.Present, Active: p.stamp(m.LastActive),
		}
		if m.Delivered != "" {
			at := p.stamp(m.Delivered)
			row.Delivered = &at
		}
		if f := m.Failure; f != nil {
			row.Failure = &failureRow{Error: f.Error, At: p.stamp(f.Time)}
			if m.Undeliverable {
				since := p.stamp(f.Since)
				row.Failure.Since = &since
			}
		}
		if m.Name != m.Session {
			row.Via = m.Carrier
		}
		v.Members = append(v.Members, row)
	}
	if len(rooms[i].Roster) > 0 {
		checks, err := p.s.Store.Check(ctx, id)
		if err != nil {
			p.roomFailed(w, r, err, f)
			return
		}
		for _, c := range checks {
			if c.Rostered {
				v.Roster = append(v.Roster, checkRow{Member: c.Member, Icon: icon(strings.Split(c.Member, "/")[0]), Ready: c.Ready, Problems: c.Problems(func(t string) string { return p.stamp(t).Abs })})
			}
		}
	}
	w.Header().Set("Content-Security-Policy", chatPolicy(v.Script))
	p.render(w, r, status, "room", v)
}

// say says what the form of /r/ROOM sent, as the person.
func (p *pages) say(w http.ResponseWriter, r *http.Request) {
	f, ok := p.readForm(w, r)
	if !ok {
		return
	}
	id := r.PathValue("room")
	if err := post.CheckRoom(id); err != nil {
		p.failRooms(w, r, http.StatusBadRequest, sentence(err.Error()), f)
		return
	}
	m, _, err := p.s.Store.Say(r.Context(), p.s.Person, id, post.NewMessage{Body: f.Body, Nonce: f.Nonce})
	if post.KindOf(err) == post.Invalid {
		f.Reason = sentence(err.Error())
		p.showRoom(w, r, http.StatusBadRequest, id, defaultRoomLog, f)
		return
	}
	if err != nil {
		p.roomFailed(w, r, err, f)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/r/%s#%d", id, m.ID), http.StatusSeeOther)
}

// removeMember removes the member that the form of /r/ROOM sent, as the
// person, and leads back to the room.
func (p *pages) removeMember(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.readForm(w, r); !ok {
		return
	}
	id := r.PathValue("room")
	if err := post.CheckRoom(id); err != nil {
		p.failRooms(w, r, http.StatusBadRequest, sentence(err.Error()), form{})
		return
	}
	k, err := post.ParseMember(r.PostForm.Get("member"))
	if err != nil {
		p.failRooms(w, r, http.StatusBadRequest, sentence(err.Error()), form{})
		return
	}
	if _, err := p.s.Store.RemoveMember(r.Context(), p.s.Person, id, k); err != nil {
		p.roomFailed(w, r, err, form{})
		return
	}
	http.Redirect(w, r, "/r/"+id, http.StatusSeeOther)
}

// roomMessages answers /r/ROOM/messages?after=N with the HTML of the messages
// that the room has after message N, as its page shows them, held until it
// has some, or for p's hold, and then with nothing.
func (p *pages) roomMessages(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("room")
	if err := post.CheckRoom(id); err != nil {
		p.failRooms(w, r, http.StatusBadRequest, sentence(err.Error()), form{})
		return
	}
	if !r.URL.Query().Has("after") {
		p.failRooms(w, r, http.StatusBadRequest, "Ask for the messages after one: the parameter after is a message's id, or 0 for the room's first.", form{})
		return
	}
	after, err := parseAfter(r.URL.Query().Get("after"))
	if err != nil {
		p.failRooms(w, r, http.StatusBadRequest, sentence(err.Error()), form{})
		return
	}
	hold := p.hold
	if r.Method == http.MethodHead {
		hold = 0
	}
	// Any wait above 0 makes held's context end when the server shuts down.
	ctx, done := held(r, max(1, int64(hold/time.Second)))
	defer done()
	ms, err := p.s.Store.WaitMessages(ctx, id, after, maxFragment, hold)
	if err != nil {
		p.roomFailed(w, r, err, form{})
		return
	}
	rows, err := p.messageRows(r.Context(), ms)
	if err != nil {
		p.roomFailed(w, r, err, form{})
		return
	}
	var buf bytes.Buffer
	if err := p.tmpl["room"].ExecuteTemplate(&buf, "messages", rows); err != nil {
		p.s.Logf("agora serve: rendering the messages of room %s: %v", id, err)
		http.Error(w, "can't render these messages", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// failRooms shows the error page of an address of rooms, which links to them.
func (p *pages) failRooms(w http.ResponseWriter, r *http.Request, status int, msg string, typed form) {
	p.render(w, r, status, "error", errorView{
		base:   p.base(nil, "rooms", http.StatusText(status), query{}),
		Status: status, Text: msg, Typed: typed,
	})
}

// roomFailed shows an error of the store within rooms, with what a form held.
func (p *pages) roomFailed(w http.ResponseWriter, r *http.Request, err error, typed form) {
	st, msg := status(err), sentence(err.Error())
	if st == http.StatusInternalServerError {
		p.s.Logf("agora serve %s %s: %v", r.Method, r.URL.Path, err)
		msg = "The server failed: " + err.Error()
	}
	p.failRooms(w, r, st, msg, typed)
}
