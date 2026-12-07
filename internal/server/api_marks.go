package server

import (
	"context"
	"net/http"
	"net/url"

	"github.com/zlcwwhq/agora/internal/post"
)

// MarkStore is what the server needs of the store for marks, steps, types,
// and stages.
type MarkStore interface {
	Mark(ctx context.Context, who post.Identity, board string, id int64, req post.MarkRequest) (post.Marked, error)
	// Marks returns the marks of post id, or of every post if it is 0.
	Marks(ctx context.Context, board string, id int64, all bool) ([]post.Mark, error)
	Step(ctx context.Context, board string, id int64) (post.Stepped, error)
	Steps(ctx context.Context, board string, all bool) ([]post.Step, error)
	SetStep(ctx context.Context, who post.Identity, board string, id int64, req post.StepChange) (post.Stepped, error)
	ClearStep(ctx context.Context, who post.Identity, board string, id int64) (post.Stepped, error)
	Types(ctx context.Context, board string, all bool) ([]post.Type, error)
	SetType(ctx context.Context, who post.Identity, board, id string, c post.TypeChange) (post.Type, bool, error)
	RemoveType(ctx context.Context, who post.Identity, board, id string) (post.Type, error)
	Stages(ctx context.Context, board string, all bool) ([]post.Stage, error)
	SetStage(ctx context.Context, who post.Identity, board, id string, c post.StageChange) (post.Stage, bool, error)
	RemoveStage(ctx context.Context, who post.Identity, board, id string) (post.Stage, error)
	// Status returns the work that req asks for, as agora status; who,
	// which may be zero, is the reader whose work req.Mine asks for.
	Status(ctx context.Context, who post.Identity, board string, req post.StatusRequest) ([]post.Status, error)
}

func (s *server) routeMarkAPI(mux *http.ServeMux, b string) {
	st := s.Store
	const step = "/posts/{id}/step"
	mux.HandleFunc("POST "+b+"/posts/{id}/marks", changePost(s, st.Mark))
	mux.HandleFunc("GET "+b+step, s.apiStep)
	mux.HandleFunc("PATCH "+b+step, changePost(s, st.SetStep))
	mux.HandleFunc("DELETE "+b+step, s.apiClearStep)
	mux.HandleFunc("GET "+b+"/marks", s.apiMarks)
	mux.HandleFunc("GET "+b+"/steps", listAll(s, st.Steps))
	mux.HandleFunc("GET "+b+"/types", listAll(s, st.Types))
	mux.HandleFunc("GET "+b+"/stages", listAll(s, st.Stages))
	mux.HandleFunc("GET "+b+"/status", s.apiStatus)
	mux.HandleFunc("PATCH "+b+"/types/{def}", define(s, "type", st.SetType))
	mux.HandleFunc("DELETE "+b+"/types/{def}", undefine(s, "type", st.RemoveType))
	mux.HandleFunc("PATCH "+b+"/stages/{def}", define(s, "stage", st.SetStage))
	mux.HandleFunc("DELETE "+b+"/stages/{def}", undefine(s, "stage", st.RemoveStage))
	for path, allow := range map[string]string{
		b + "/posts/{id}/marks": "POST",
		b + step:                "GET, HEAD, PATCH, DELETE",
		b + "/marks":            "GET, HEAD",
		b + "/steps":            "GET, HEAD",
		b + "/types":            "GET, HEAD",
		b + "/stages":           "GET, HEAD",
		b + "/status":           "GET, HEAD",
		b + "/types/{def}":      "PATCH, DELETE",
		b + "/stages/{def}":     "PATCH, DELETE",
	} {
		mux.HandleFunc(path, notAllowed(allow))
	}
}

// changePost handles a request that changes a post as its body says, with f.
func changePost[Req, Res any](s *server, f func(context.Context, post.Identity, string, int64, Req) (Res, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		board, ok := pathBoard(w, r)
		if !ok {
			return
		}
		who, ok := writer(w, r)
		if !ok {
			return
		}
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var req Req
		if !decode(w, r, &req) {
			return
		}
		res, err := f(r.Context(), who, board, id, req)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

// listAll handles a request that lists a board's things with f, whose last
// argument is the parameter all.
func listAll[T any](s *server, f func(context.Context, string, bool) ([]T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		board, ok := pathBoard(w, r)
		if !ok {
			return
		}
		all, err := allParam(r.URL.Query())
		if err != nil {
			s.fail(w, err)
			return
		}
		out, err := f(r.Context(), board, all)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// allParam reads the parameter all.
func allParam(q url.Values) (bool, error) {
	switch v := q.Get("all"); v {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	default:
		return false, post.Errorf(post.Invalid, "invalid all %q: want true or false", v)
	}
}

// pathDef returns the type's or the stage's id that the path gives,
// answering the request if it isn't one.
func pathDef(w http.ResponseWriter, r *http.Request, noun string) (string, bool) {
	id := r.PathValue("def")
	if err := post.CheckDefID(noun, id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return id, true
}

// define handles a request that defines or changes a type or a stage, as
// noun says, with f, whose second result is whether the board had it.
func define[Req, Res any](s *server, noun string, f func(context.Context, post.Identity, string, string, Req) (Res, bool, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		board, ok := pathBoard(w, r)
		if !ok {
			return
		}
		who, ok := writer(w, r)
		if !ok {
			return
		}
		id, ok := pathDef(w, r, noun)
		if !ok {
			return
		}
		var req Req
		if !decode(w, r, &req) {
			return
		}
		res, had, err := f(r.Context(), who, board, id, req)
		if err != nil {
			s.fail(w, err)
			return
		}
		code := http.StatusCreated
		if had {
			code = http.StatusOK
		}
		writeJSON(w, code, res)
	}
}

// undefine handles a request that removes a type or a stage, as noun says,
// with f.
func undefine[Res any](s *server, noun string, f func(context.Context, post.Identity, string, string) (Res, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		board, ok := pathBoard(w, r)
		if !ok {
			return
		}
		who, ok := writer(w, r)
		if !ok {
			return
		}
		id, ok := pathDef(w, r, noun)
		if !ok {
			return
		}
		res, err := f(r.Context(), who, board, id)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

func (s *server) apiMarks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	listAll(s, func(ctx context.Context, board string, all bool) ([]post.Mark, error) {
		var id int64
		if v := q.Get("post"); v != "" {
			var err error
			if id, err = post.ParseID(v); err != nil {
				return nil, err
			}
		}
		return s.Store.Marks(ctx, board, id, all)
	})(w, r)
}

func (s *server) apiStep(w http.ResponseWriter, r *http.Request) {
	board, ok := pathBoard(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	st, err := s.Store.Step(r.Context(), board, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) apiClearStep(w http.ResponseWriter, r *http.Request) {
	board, ok := pathBoard(w, r)
	if !ok {
		return
	}
	who, ok := writer(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	st, err := s.Store.ClearStep(r.Context(), who, board, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// statusParams reads the parameters of GET /api/boards/BOARD/status.
func statusParams(q url.Values) (post.StatusRequest, error) {
	var req post.StatusRequest
	var err error
	if v := q.Get("post"); v != "" {
		if req.Post, err = post.ParseID(v); err != nil {
			return req, err
		}
	}
	if req.All, err = allParam(q); err != nil {
		return req, err
	}
	switch v := q.Get("mine"); v {
	case "", "false":
	case "true":
		req.Mine = true
	default:
		return req, post.Errorf(post.Invalid, "invalid mine %q: want true or false", v)
	}
	req.Assignee = q.Get("assignee")
	if req.Assignee == "" && q.Has("assignee") {
		return req, post.Errorf(post.Invalid, "invalid assignee \"\": want HARNESS/SESSION")
	}
	return req.Check()
}

func (s *server) apiStatus(w http.ResponseWriter, r *http.Request) {
	board, ok := pathBoard(w, r)
	if !ok {
		return
	}
	req, err := statusParams(r.URL.Query())
	if err != nil {
		s.fail(w, err)
		return
	}
	// Only mine needs the request's identity.
	var who post.Identity
	if req.Mine {
		if who, ok = writer(w, r); !ok {
			return
		}
	}
	out, err := s.Store.Status(r.Context(), who, board, req)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
