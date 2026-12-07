package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// RoomStore is what the server needs of the store for rooms, their members,
// and their messages.
type RoomStore interface {
	Rooms(ctx context.Context) ([]post.Room, error)
	CreateRoom(ctx context.Context, who post.Identity, req post.NewRoom) (post.Room, bool, error)
	// BindRoom binds a room to a board, or to none, gives it a roster, and
	// closes or reopens it, as its creator or a person.
	BindRoom(ctx context.Context, who post.Identity, room string, req post.RoomBinding) (post.Room, error)
	// ResolveRoom returns the actor that who acts as in a room, renewing
	// the last activity and the presence of the member that it carries.
	ResolveRoom(ctx context.Context, room string, who post.Identity) (post.RoomActor, error)
	Say(ctx context.Context, who post.Identity, room string, req post.NewMessage) (post.Message, bool, error)
	Messages(ctx context.Context, room string, q post.LogQuery) ([]post.Message, error)
	// WaitMessages returns a room's first n messages after message after,
	// waiting up to wait, woken by what is said, while it has none, and
	// returning none when the time is up or ctx is done. It only reads.
	WaitMessages(ctx context.Context, room string, after int64, n int, wait time.Duration) ([]post.Message, error)
	Members(ctx context.Context, room string) ([]post.Member, error)
	Join(ctx context.Context, who post.Identity, room string, req post.JoinRequest) (post.Member, bool, error)
	Leave(ctx context.Context, who post.Identity, room string) (post.Member, error)
	// RemoveMember removes a room's member k, whoever carries it, as the
	// person who.
	RemoveMember(ctx context.Context, who post.Identity, room string, k post.MemberKey) (post.Member, error)
	RoomUnread(ctx context.Context, who post.Identity, room string, req post.RoomUnreadRequest) (post.RoomUnread, error)
	Seen(ctx context.Context, who post.Identity, room string, req post.SeenRequest) (post.Member, error)
	// Failed records that a delivery to the member that who carries failed.
	Failed(ctx context.Context, who post.Identity, room string, req post.FailedRequest) (post.Member, error)
	// Receipts returns the receipts of a room's message id, waiting up to
	// wait while a recipient is pending.
	Receipts(ctx context.Context, room string, id int64, wait time.Duration) (post.Receipts, error)
	// Check reports the members of a room's roster, and its other members,
	// as agora room check.
	Check(ctx context.Context, room string) ([]post.Check, error)
}

func (s *server) routeRoomAPI(mux *http.ServeMux) {
	const r = "/api/rooms/{room}"
	mux.HandleFunc("GET /api/rooms", s.apiRooms)
	mux.HandleFunc("POST /api/rooms", s.apiCreateRoom)
	mux.HandleFunc("PATCH "+r, s.apiBindRoom)
	mux.HandleFunc("GET "+r+"/messages", s.apiMessages)
	mux.HandleFunc("POST "+r+"/messages", s.apiSay)
	mux.HandleFunc("GET "+r+"/members", s.apiMembers)
	mux.HandleFunc("POST "+r+"/member", s.apiJoin)
	mux.HandleFunc("DELETE "+r+"/member", s.apiLeave)
	mux.HandleFunc("DELETE "+r+"/members/{harness}/{name}", s.apiRemoveMember)
	mux.HandleFunc("POST "+r+"/unread", s.apiRoomUnread)
	mux.HandleFunc("POST "+r+"/seen", s.apiSeen)
	mux.HandleFunc("POST "+r+"/failed", s.apiFailed)
	mux.HandleFunc("GET "+r+"/messages/{id}/receipts", s.apiReceipts)
	mux.HandleFunc("GET "+r+"/check", s.apiCheck)
	for path, allow := range map[string]string{
		"/api/rooms":                    "GET, HEAD, POST",
		r:                               "PATCH",
		r + "/messages":                 "GET, HEAD, POST",
		r + "/members":                  "GET, HEAD",
		r + "/member":                   "POST, DELETE",
		r + "/members/{harness}/{name}": "DELETE",
		r + "/unread":                   "POST",
		r + "/seen":                     "POST",
		r + "/failed":                   "POST",
		r + "/messages/{id}/receipts":   "GET, HEAD",
		r + "/check":                    "GET, HEAD",
	} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", allow)
			writeError(w, http.StatusMethodNotAllowed, r.Method+" isn't allowed here: use "+allow)
		})
	}
}

// resolveRoom is resolve for requests to rooms: a request whose identity's
// harness is all gets status 400, and one with an identity in a room renews
// the last activity and the presence of the member that it carries, and
// answers Agora-Displaced if another identity took its member.
func (s *server) resolveRoom(w http.ResponseWriter, r *http.Request, rest string) bool {
	h := r.Header.Get(AuthorHeader)
	if h == "" {
		return true
	}
	who, err := post.ParseHeader(h)
	if err != nil {
		// The handlers answer it, those that need an identity.
		return true
	}
	if err := post.CheckRoomIdentity(who); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	room, _, scoped := strings.Cut(rest, "/")
	if !scoped || !post.ValidRoom(room) {
		return true
	}
	a, err := s.Store.ResolveRoom(r.Context(), room, who)
	switch {
	case err != nil:
		s.Logf("agora: resolving %s in room %s: %v", h, room, err)
	case a.Displaced != "":
		w.Header().Set(DisplacedHeader, a.Displaced)
	}
	return true
}

// pathRoom returns the room that the path names, answering the request if
// it isn't a room's id.
func pathRoom(w http.ResponseWriter, r *http.Request) (string, bool) {
	room := r.PathValue("room")
	if err := post.CheckRoom(room); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return room, true
}

// roomWriter returns the room and the identity of a request to a room that
// needs one, answering it if either is missing.
func roomWriter(w http.ResponseWriter, r *http.Request) (string, post.Identity, bool) {
	room, ok := pathRoom(w, r)
	if !ok {
		return "", post.Identity{}, false
	}
	who, ok := writer(w, r)
	return room, who, ok
}

func (s *server) apiRooms(w http.ResponseWriter, r *http.Request) {
	rs, err := s.Store.Rooms(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rs)
}

// answerCreated answers v with 201 if created, else 200.
func answerCreated(w http.ResponseWriter, v any, created bool) {
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, v)
}

func (s *server) apiCreateRoom(w http.ResponseWriter, r *http.Request) {
	who, ok := writer(w, r)
	if !ok {
		return
	}
	var req post.NewRoom
	if !decode(w, r, &req) {
		return
	}
	room, made, err := s.Store.CreateRoom(r.Context(), who, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	answerCreated(w, room, made)
}

func (s *server) apiBindRoom(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	var req post.RoomBinding
	if !decode(w, r, &req) {
		return
	}
	out, err := s.Store.BindRoom(r.Context(), who, room, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// logParams reads the parameters of a room's messages: after, a message's id
// or 0, and n.
func logParams(r *http.Request) (post.LogQuery, error) {
	q := r.URL.Query()
	out := post.LogQuery{N: post.DefaultLog}
	if n := q.Get("n"); n != "" {
		v, err := strconv.Atoi(n)
		if err != nil || v < 1 {
			return out, post.Errorf(post.Invalid, "invalid n %q: want a number of at least 1", n)
		}
		out.N = v
	}
	if q.Has("after") {
		after, err := parseAfter(q.Get("after"))
		if err != nil {
			return out, err
		}
		out.After = &after
	}
	return out, nil
}

// parseAfter parses the parameter after: a message's id, or 0 for the
// room's first.
func parseAfter(a string) (int64, error) {
	if a == "0" {
		return 0, nil
	}
	after, err := post.ParseID(a)
	if err != nil || strings.HasPrefix(a, "#") {
		return 0, post.Errorf(post.Invalid, "invalid after %q: want a message's id, or 0 for the room's first", a)
	}
	return after, nil
}

func (s *server) apiMessages(w http.ResponseWriter, r *http.Request) {
	room, ok := pathRoom(w, r)
	if !ok {
		return
	}
	q, err := logParams(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	ms, err := s.Store.Messages(r.Context(), room, q)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

func (s *server) apiSay(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	var req post.NewMessage
	if !decode(w, r, &req) {
		return
	}
	m, made, err := s.Store.Say(r.Context(), who, room, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	answerCreated(w, m, made)
}

func (s *server) apiMembers(w http.ResponseWriter, r *http.Request) {
	room, ok := pathRoom(w, r)
	if !ok {
		return
	}
	ms, err := s.Store.Members(r.Context(), room)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

func (s *server) apiCheck(w http.ResponseWriter, r *http.Request) {
	room, ok := pathRoom(w, r)
	if !ok {
		return
	}
	cs, err := s.Store.Check(r.Context(), room)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cs)
}

func (s *server) apiJoin(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	var req post.JoinRequest
	if !decode(w, r, &req) {
		return
	}
	m, made, err := s.Store.Join(r.Context(), who, room, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	// The identity carries a member of the room again.
	w.Header().Del(DisplacedHeader)
	answerCreated(w, m, made)
}

func (s *server) apiLeave(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	m, err := s.Store.Leave(r.Context(), who, room)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *server) apiRemoveMember(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	k, err := post.ParseMember(r.PathValue("harness") + "/" + r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	m, err := s.Store.RemoveMember(r.Context(), who, room, k)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *server) apiRoomUnread(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	var req post.RoomUnreadRequest
	if !decode(w, r, &req) {
		return
	}
	ctx, done := held(r, req.Wait)
	defer done()
	u, err := s.Store.RoomUnread(ctx, who, room, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *server) apiSeen(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	var req post.SeenRequest
	if !decode(w, r, &req) {
		return
	}
	m, err := s.Store.Seen(r.Context(), who, room, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *server) apiFailed(w http.ResponseWriter, r *http.Request) {
	room, who, ok := roomWriter(w, r)
	if !ok {
		return
	}
	var req post.FailedRequest
	if !decode(w, r, &req) {
		return
	}
	m, err := s.Store.Failed(r.Context(), who, room, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// apiReceipts answers the receipts of a room's message, holding the request
// while a recipient is pending for at most the parameter wait's seconds.
func (s *server) apiReceipts(w http.ResponseWriter, r *http.Request) {
	room, ok := pathRoom(w, r)
	if !ok {
		return
	}
	id, err := post.ParseID(r.PathValue("id"))
	if err != nil || strings.HasPrefix(r.PathValue("id"), "#") {
		writeError(w, http.StatusBadRequest, "invalid message id "+strconv.Quote(r.PathValue("id"))+": want a message's id, such as 42")
		return
	}
	var wait int64
	if v := r.URL.Query().Get("wait"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || n > int64(post.MaxWait/time.Second) {
			writeError(w, http.StatusBadRequest, "invalid wait "+strconv.Quote(v)+": want 0 to "+strconv.FormatInt(int64(post.MaxWait/time.Second), 10)+" seconds")
			return
		}
		wait = n
	}
	ctx, done := held(r, wait)
	defer done()
	rc, err := s.Store.Receipts(ctx, room, id, time.Duration(wait)*time.Second)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rc)
}
