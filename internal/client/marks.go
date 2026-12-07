package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/zlcwwhq/agora/internal/post"
)

// allQuery are the parameters of a list, with those that ended if all is
// true.
func allQuery(all bool) url.Values {
	if !all {
		return url.Values{}
	}
	return url.Values{"all": {"true"}}
}

// Mark gives id marks, or takes them back, as agora mark.
func (c *Client) Mark(ctx context.Context, id int64, req post.MarkRequest) (post.Marked, error) {
	var out post.Marked
	return out, c.do(ctx, http.MethodPost, c.postPath(id)+"/marks", nil, req, &out)
}

// Marks lists the board's marks, or those of id, unless it is 0, as agora
// marks.
func (c *Client) Marks(ctx context.Context, id int64, all bool) ([]post.Mark, error) {
	q := allQuery(all)
	if id != 0 {
		q.Set("post", strconv.FormatInt(id, 10))
	}
	var out []post.Mark
	return out, c.do(ctx, http.MethodGet, c.boardPath("/marks"), q, nil, &out)
}

// Step returns the step of id, as agora step.
func (c *Client) Step(ctx context.Context, id int64) (post.Stepped, error) {
	var out post.Stepped
	return out, c.do(ctx, http.MethodGet, c.postPath(id)+"/step", nil, nil, &out)
}

// SetStep sets the step of id, as agora step.
func (c *Client) SetStep(ctx context.Context, id int64, req post.StepChange) (post.Stepped, error) {
	var out post.Stepped
	return out, c.do(ctx, http.MethodPatch, c.postPath(id)+"/step", nil, req, &out)
}

// ClearStep clears the step of id, as agora step --clear.
func (c *Client) ClearStep(ctx context.Context, id int64) (post.Stepped, error) {
	var out post.Stepped
	return out, c.do(ctx, http.MethodDelete, c.postPath(id)+"/step", nil, nil, &out)
}

// Steps lists the board's steps, as agora steps.
func (c *Client) Steps(ctx context.Context, all bool) ([]post.Step, error) {
	var out []post.Step
	return out, c.do(ctx, http.MethodGet, c.boardPath("/steps"), allQuery(all), nil, &out)
}

// Types lists the board's types, as agora types.
func (c *Client) Types(ctx context.Context, all bool) ([]post.Type, error) {
	var out []post.Type
	return out, c.do(ctx, http.MethodGet, c.boardPath("/types"), allQuery(all), nil, &out)
}

// SetType defines or changes the type id, as agora types set.
func (c *Client) SetType(ctx context.Context, id string, req post.TypeChange) (post.Type, error) {
	var out post.Type
	return out, c.do(ctx, http.MethodPatch, c.boardPath("/types/"+url.PathEscape(id)), nil, req, &out)
}

// RemoveType removes the type id, as agora types remove.
func (c *Client) RemoveType(ctx context.Context, id string) (post.Type, error) {
	var out post.Type
	return out, c.do(ctx, http.MethodDelete, c.boardPath("/types/"+url.PathEscape(id)), nil, nil, &out)
}

// Stages lists the board's stages, as agora stages.
func (c *Client) Stages(ctx context.Context, all bool) ([]post.Stage, error) {
	var out []post.Stage
	return out, c.do(ctx, http.MethodGet, c.boardPath("/stages"), allQuery(all), nil, &out)
}

// SetStage defines or changes the stage id, as agora stages set.
func (c *Client) SetStage(ctx context.Context, id string, req post.StageChange) (post.Stage, error) {
	var out post.Stage
	return out, c.do(ctx, http.MethodPatch, c.boardPath("/stages/"+url.PathEscape(id)), nil, req, &out)
}

// RemoveStage removes the stage id, as agora stages remove.
func (c *Client) RemoveStage(ctx context.Context, id string) (post.Stage, error) {
	var out post.Stage
	return out, c.do(ctx, http.MethodDelete, c.boardPath("/stages/"+url.PathEscape(id)), nil, nil, &out)
}

// Status returns the work of the board's posts that req asks for, as agora
// status.
func (c *Client) Status(ctx context.Context, req post.StatusRequest) ([]post.Status, error) {
	q := allQuery(req.All)
	if req.Post != 0 {
		q.Set("post", strconv.FormatInt(req.Post, 10))
	}
	if req.Assignee != "" {
		q.Set("assignee", req.Assignee)
	}
	if req.Mine {
		q.Set("mine", "true")
	}
	var out []post.Status
	return out, c.do(ctx, http.MethodGet, c.boardPath("/status"), q, nil, &out)
}
