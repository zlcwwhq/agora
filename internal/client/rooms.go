package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// roomPath returns the path of a room's endpoint p.
func roomPath(room, p string) string { return "/api/rooms/" + url.PathEscape(room) + p }

// Rooms lists the server's rooms, as agora rooms.
func (c *Client) Rooms(ctx context.Context) ([]post.Room, error) {
	var out []post.Room
	return out, c.do(ctx, http.MethodGet, "/api/rooms", nil, nil, &out)
}

// CreateRoom creates a room, as agora rooms create.
func (c *Client) CreateRoom(ctx context.Context, req post.NewRoom) (post.Room, error) {
	var out post.Room
	return out, c.do(ctx, http.MethodPost, "/api/rooms", nil, req, &out)
}

// BindRoom binds a room to a board, or to none, as agora rooms set.
func (c *Client) BindRoom(ctx context.Context, room string, req post.RoomBinding) (post.Room, error) {
	var out post.Room
	return out, c.do(ctx, http.MethodPatch, roomPath(room, ""), nil, req, &out)
}

// Check checks a room's roster and members, as agora room check.
func (c *Client) Check(ctx context.Context, room string) ([]post.Check, error) {
	var out []post.Check
	return out, c.do(ctx, http.MethodGet, roomPath(room, "/check"), nil, nil, &out)
}

// Say says a message in a room, as agora room say.
func (c *Client) Say(ctx context.Context, room string, req post.NewMessage) (post.Message, error) {
	var out post.Message
	return out, c.do(ctx, http.MethodPost, roomPath(room, "/messages"), nil, req, &out)
}

// Messages returns a room's messages, as agora room log.
func (c *Client) Messages(ctx context.Context, room string, q post.LogQuery) ([]post.Message, error) {
	v := url.Values{}
	if q.N > 0 {
		v.Set("n", strconv.Itoa(q.N))
	}
	if q.After != nil {
		v.Set("after", strconv.FormatInt(*q.After, 10))
	}
	var out []post.Message
	return out, c.do(ctx, http.MethodGet, roomPath(room, "/messages"), v, nil, &out)
}

// Members returns a room's members, as agora room who.
func (c *Client) Members(ctx context.Context, room string) ([]post.Member, error) {
	var out []post.Member
	return out, c.do(ctx, http.MethodGet, roomPath(room, "/members"), nil, nil, &out)
}

// Join joins a room, as agora room join does before it delivers.
func (c *Client) Join(ctx context.Context, room string, req post.JoinRequest) (post.Member, error) {
	var out post.Member
	return out, c.do(ctx, http.MethodPost, roomPath(room, "/member"), nil, req, &out)
}

// Leave removes the member that the identity carries in a room, as agora
// room leave.
func (c *Client) Leave(ctx context.Context, room string) (post.Member, error) {
	var out post.Member
	return out, c.do(ctx, http.MethodDelete, roomPath(room, "/member"), nil, nil, &out)
}

// RemoveMember removes the member k of a room, whoever carries it, as agora
// room leave --member does as a person.
func (c *Client) RemoveMember(ctx context.Context, room string, k post.MemberKey) (post.Member, error) {
	var out post.Member
	p := roomPath(room, "/members/"+url.PathEscape(k.Harness)+"/"+url.PathEscape(k.Name))
	return out, c.do(ctx, http.MethodDelete, p, nil, nil, &out)
}

// RoomUnread returns the unread messages of the member that the identity
// carries in a room, marking nothing, or, with req.Wait, waits for them, as
// Unread does for posts.
func (c *Client) RoomUnread(ctx context.Context, room string, req post.RoomUnreadRequest) (post.RoomUnread, error) {
	var out post.RoomUnread
	hc := c.HTTP
	if req.Wait > 0 && hc.Timeout != 0 {
		// The server holds a request that waits for up to req.Wait seconds.
		waits := *hc
		waits.Timeout += time.Duration(req.Wait) * time.Second
		hc = &waits
	}
	return out, c.doWith(ctx, hc, http.MethodPost, roomPath(room, "/unread"), nil, req, &out)
}

// Seen marks the member's messages delivered up to upto, as agora room join
// does once it delivered them.
func (c *Client) Seen(ctx context.Context, room string, upto int64) (post.Member, error) {
	var out post.Member
	return out, c.do(ctx, http.MethodPost, roomPath(room, "/seen"), nil, post.SeenRequest{Upto: &upto}, &out)
}

// Failed reports that a delivery to the member failed, upto being the upto of
// the answer whose delivery failed, or 0 for the probe, as agora room join
// does.
func (c *Client) Failed(ctx context.Context, room string, upto int64, cause string) (post.Member, error) {
	var out post.Member
	return out, c.do(ctx, http.MethodPost, roomPath(room, "/failed"), nil, post.FailedRequest{Upto: &upto, Error: cause}, &out)
}

// Receipts returns the receipts of a room's message id, waiting up to wait
// seconds while a recipient is pending, as agora room say --await does.
func (c *Client) Receipts(ctx context.Context, room string, id, wait int64) (post.Receipts, error) {
	var out post.Receipts
	v := url.Values{}
	if wait > 0 {
		v.Set("wait", strconv.FormatInt(wait, 10))
	}
	hc := c.HTTP
	if wait > 0 && hc.Timeout != 0 {
		waits := *hc
		waits.Timeout += time.Duration(wait) * time.Second
		hc = &waits
	}
	return out, c.doWith(ctx, hc, http.MethodGet, roomPath(room, "/messages/"+strconv.FormatInt(id, 10)+"/receipts"), v, nil, &out)
}
