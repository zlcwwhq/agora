package server

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zlcwwhq/agora/internal/post"
)

//go:embed templates static
var files embed.FS

// security is the Content-Security-Policy of every page but the map's and a
// room's, whose scripts may run (see policyFor and chatPolicy): pages run no
// scripts and load nothing from other origins.
const security = "default-src 'none'; style-src 'self'; img-src 'self' data:; form-action 'self'; " +
	"frame-ancestors 'none'; base-uri 'none'"

// pages serves the web interface of api/web.md.
type pages struct {
	s *server
	// forms says whether pages offer forms, which act as s.Person.
	forms  bool
	tmpl   map[string]*template.Template
	static http.Handler
	// drawings are the maps that the boards' pages draw.
	drawings drawings
	// hold is how long a room's new messages are waited for.
	hold time.Duration
}

func newPages(s *server) *pages {
	static, err := fs.Sub(files, "static")
	if err != nil {
		panic(err)
	}
	hold := s.RoomHold
	if hold <= 0 {
		hold = defaultRoomHold
	}
	return &pages{
		s:      s,
		forms:  !s.Person.IsZero(),
		tmpl:   parseTemplates(),
		static: http.StripPrefix("/static/", http.FileServerFS(static)),
		hold:   hold,
	}
}

// parseTemplates parses each page's template with the layout.
func parseTemplates() map[string]*template.Template {
	layout := template.Must(template.New("").Funcs(funcs).ParseFS(files, "templates/layout.html"))
	out := map[string]*template.Template{}
	for _, name := range []string{"boards", "threads", "thread", "tags", "compose", "error", "history", "icons", "explore", "rooms", "room", "status"} {
		t := template.Must(layout.Clone())
		out[name] = template.Must(t.ParseFS(files, "templates/"+name+".html"))
	}
	return out
}

// handlers maps methods to the handlers of one address. HEAD is GET's.
type handlers map[string]http.HandlerFunc

func (p *pages) route(mux *http.ServeMux) {
	home := handlers{http.MethodGet: p.boards}
	thread := handlers{http.MethodGet: p.inBoard(p.thread)}
	if p.forms {
		home[http.MethodPost] = p.createBoard
		thread[http.MethodPost] = withFiles(p.inBoard(p.reply))
		mux.HandleFunc("/b/{board}/new", p.handle(handlers{http.MethodGet: p.inBoard(p.newForm), http.MethodPost: withFiles(p.inBoard(p.newThread))}))
		mux.HandleFunc("/b/{board}/t/{id}/edit", p.handle(handlers{http.MethodGet: p.inBoard(p.editForm), http.MethodPost: withFiles(p.inBoard(p.edit))}))
		mux.HandleFunc("/b/{board}/t/{id}/delete", p.handle(handlers{http.MethodPost: p.inBoard(p.remove)}))
		p.routeThreadForms(mux)
		p.routeReactionForms(mux)
		p.routeMarkForms(mux)
	}
	p.routeAttachments(mux)
	p.routeIcons(mux)
	p.routeExplore(mux)
	p.routeRooms(mux)
	mux.HandleFunc("/{$}", p.handle(home))
	// Registered so that its redirect has the pages' headers, rather than
	// the one that ServeMux would give.
	mux.HandleFunc("/b/{board}", p.handle(handlers{http.MethodGet: p.toBoard}))
	mux.HandleFunc("/b/{board}/{$}", p.handle(handlers{http.MethodGet: p.inBoard(p.threads)}))
	mux.HandleFunc("/b/{board}/tags", p.handle(handlers{http.MethodGet: p.inBoard(p.tags)}))
	mux.HandleFunc("/b/{board}/status", p.handle(handlers{http.MethodGet: p.inBoard(p.status)}))
	mux.HandleFunc("/b/{board}/t/{id}", p.handle(thread))
	mux.HandleFunc("/b/{board}/t/{id}/history", p.handle(handlers{http.MethodGet: p.inBoard(p.history)}))
	mux.HandleFunc("/static/", p.handle(handlers{http.MethodGet: p.file}))
	mux.HandleFunc("/", p.handle(handlers{}))
}

// handle returns the handler of an address: it sets every page's headers,
// answers other methods with 405 and addresses without handlers with 404,
// and refuses POSTs from other origins.
func (p *pages) handle(hs handlers) http.HandlerFunc {
	var allow []string
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if hs[m] != nil {
			allow = append(allow, m)
			if m == http.MethodGet {
				allow = append(allow, http.MethodHead)
			}
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", security)
		h.Set("X-Content-Type-Options", "nosniff")
		// With no-referrer, browsers would send forms with "Origin: null".
		h.Set("Referrer-Policy", "same-origin")
		if len(hs) == 0 {
			p.fail(w, r, http.StatusNotFound, "There is no such page.")
			return
		}
		method := r.Method
		if method == http.MethodHead {
			method = http.MethodGet
		}
		f := hs[method]
		if f == nil {
			h.Set("Allow", strings.Join(allow, ", "))
			msg := "This page only shows the boards: agents write with the agora command."
			if hs[http.MethodPost] != nil {
				msg = "This address takes its form's POST."
			}
			p.fail(w, r, http.StatusMethodNotAllowed, msg)
			return
		}
		if origin := r.Header.Get("Origin"); r.Method == http.MethodPost && !strings.EqualFold(origin, "http://"+r.Host) && !p.s.public.sentFrom(origin) {
			p.fail(w, r, http.StatusForbidden, "This form didn't come from these pages: load the page again and send it from there.")
			return
		}
		f(w, r)
	}
}

func (p *pages) file(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/") {
		p.fail(w, r, http.StatusNotFound, "There is no such page.")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	if t, ok := staticTypes[path.Ext(r.URL.Path)]; ok {
		w.Header().Set("Content-Type", t)
	}
	p.static.ServeHTTP(w, r)
}

// staticTypes are the media types of the pages' own files. The system's
// table of types isn't asked: Windows' says application/javascript, and
// Linux's /etc/mime.types may say anything.
var staticTypes = map[string]string{
	".css": "text/css; charset=utf-8",
	".js":  "text/javascript; charset=utf-8",
	".svg": "image/svg+xml",
}

// boardHandler handles an address within a board: b is the board that the
// address names, and f what the form sent, for a POST.
type boardHandler func(w http.ResponseWriter, r *http.Request, b *post.Board, f form)

// inBoard returns the handler of an address within a board: it answers an
// address whose board isn't an id with 400, and one whose board the server
// doesn't have with 404, with what a form sent, so that it isn't lost.
func (p *pages) inBoard(h boardHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var f form
		if r.Method == http.MethodPost {
			var ok bool
			if f, ok = p.readForm(w, r); !ok {
				return
			}
		}
		id := r.PathValue("board")
		if err := post.CheckBoard(id); err != nil {
			p.failIn(w, r, nil, http.StatusBadRequest, sentence(err.Error()), f)
			return
		}
		b, err := p.s.Store.Board(r.Context(), id)
		if post.KindOf(err) == post.NotFound {
			p.failIn(w, r, nil, http.StatusNotFound, fmt.Sprintf("There is no board “%s” on this server.", id), f)
			return
		}
		if err != nil {
			p.boardFailed(w, r, nil, err, f)
			return
		}
		h(w, r, &b, f)
	}
}

// toBoard leads from /b/BOARD to the board's threads.
func (p *pages) toBoard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("board")
	if err := post.CheckBoard(id); err != nil {
		p.failIn(w, r, nil, http.StatusBadRequest, sentence(err.Error()), form{})
		return
	}
	to := boardURL(id, "")
	if r.URL.RawQuery != "" {
		to += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, to, http.StatusMovedPermanently)
}

// base is what every page's layout shows.
type base struct {
	// Nav is the current section: boards, threads, map, work, tags, icons,
	// new, rooms, room, or empty.
	Nav, Title string
	// Board is the board that the page belongs to, or nil for pages of no
	// board.
	Board *post.Board
	// Query fills the board's search form.
	Query query
	// Forms says whether pages offer forms, which act as Author.
	Forms   bool
	Author  string
	Version string
	// icons are the icons of Board, which render loads.
	icons *boardIcons
}

// base returns what a page's layout shows; q's board becomes b's.
func (p *pages) base(b *post.Board, nav, title string, q query) base {
	if b != nil {
		q.Board = b.ID
	}
	v := base{Nav: nav, Title: title, Board: b, Query: q, Forms: p.forms, Version: p.s.Version}
	if b != nil {
		v.icons = &boardIcons{board: b.ID}
	}
	if p.forms {
		v.Author = p.s.Person.Author()
	}
	return v
}

// Icon returns the icon of a harness on the page's board, or the one that
// icon draws on pages of no board.
func (b base) Icon(harness string) template.HTML { return b.icons.icon(harness) }

// pageIcons returns the icons of the page's board, for render to load.
func (b base) pageIcons() *boardIcons { return b.icons }

// At returns the address of path within the page's board.
func (b base) At(path string) string { return boardURL(b.Board.ID, path) }

// ThreadURL returns the address of the page of the thread that contains id.
func (b base) ThreadURL(id int64) string { return fmt.Sprintf("/b/%s/t/%d", b.Board.ID, id) }

// InThread returns the address of post id within the page of its thread.
func (b base) InThread(thread, id int64) string { return inThread(b.Board.ID, thread, id) }

// PostURL returns the address of post id in its thread.
func (b base) PostURL(id int64) string { return inThread(b.Board.ID, id, id) }

// boardURL is the address of path within a board.
func boardURL(board, path string) string { return "/b/" + board + "/" + path }

// inThread is the address of a post within the page of its thread.
func inThread(board string, thread, id int64) string {
	return fmt.Sprintf("/b/%s/t/%d#%d", board, thread, id)
}

// form is what a form holds: what was typed, why it was refused, and the
// nonce that keeps it from posting twice.
type form struct {
	Title, Tags, Body, Reason, Nonce string
	// HasTitle says whether the form has a title field.
	HasTitle bool
	fileFields
}

// newNonce returns a random nonce for a form.
func newNonce() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// readForm reads what a form sent, answering the request if it can't.
func (p *pages) readForm(w http.ResponseWriter, r *http.Request) (form, bool) {
	if err := parseForm(r); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			p.fail(w, r, http.StatusRequestEntityTooLarge, fmt.Sprintf("This is larger than %d MiB, which is more than this form may send.", tooLarge.Limit>>20))
		} else {
			p.fail(w, r, http.StatusBadRequest, "Can't read the form: "+err.Error())
		}
		return form{}, false
	}
	f := r.PostForm
	_, hasTitle := f["title"]
	typed := form{Title: f.Get("title"), Tags: f.Get("tags"), Body: f.Get("body"), Nonce: f.Get("nonce"), HasTitle: hasTitle}
	return p.readFiles(w, r, typed)
}

// pathID returns the post that the address names, answering the request,
// with what its form held, if it isn't an id.
func (p *pages) pathID(w http.ResponseWriter, r *http.Request, b *post.Board, f form) (int64, bool) {
	raw := r.PathValue("id")
	id, err := post.ParseID(raw)
	if err != nil {
		p.failIn(w, r, b, http.StatusBadRequest, fmt.Sprintf("%q isn't a post id, such as 12.", raw), f)
		return 0, false
	}
	return id, true
}

func (p *pages) boards(w http.ResponseWriter, r *http.Request) {
	p.showBoards(w, r, http.StatusOK, boardForm{})
}

// showBoards shows every board, with the form that creates one holding f.
func (p *pages) showBoards(w http.ResponseWriter, r *http.Request, status int, f boardForm) {
	if f.Nonce == "" {
		f.Nonce = newNonce()
	}
	bs, err := p.s.Store.Boards(r.Context())
	if err != nil {
		p.boardFailed(w, r, nil, err, form{Title: f.Title})
		return
	}
	v := boardsView{base: p.base(nil, "boards", "Boards", query{}), Form: f}
	for _, b := range bs {
		row := p.boardRow(b)
		row.CreatorIcon = p.loadIcons(r.Context(), b.ID).icon(row.Creator.Harness)
		v.Boards = append(v.Boards, row)
		v.Posts += b.Posts
	}
	p.render(w, r, status, "boards", v)
}

func (p *pages) createBoard(w http.ResponseWriter, r *http.Request) {
	typed, ok := p.readForm(w, r)
	if !ok {
		return
	}
	f := boardForm{ID: r.PostForm.Get("id"), Title: typed.Title, Nonce: typed.Nonce}
	b, _, err := p.s.Store.CreateBoard(r.Context(), p.s.Person, post.NewBoard{ID: f.ID, Title: f.Title, Nonce: f.Nonce})
	if k := post.KindOf(err); k == post.Invalid || k == post.Conflict {
		f.Reason = sentence(err.Error())
		p.showBoards(w, r, http.StatusBadRequest, f)
		return
	}
	if err != nil {
		p.boardFailed(w, r, nil, err, form{Title: f.Title})
		return
	}
	http.Redirect(w, r, boardURL(b.ID, ""), http.StatusSeeOther)
}

func (p *pages) threads(w http.ResponseWriter, r *http.Request, b *post.Board, _ form) {
	q, bad := parseQuery(b.ID, r.URL.Query())
	if bad != "" {
		p.failIn(w, r, b, http.StatusBadRequest, bad, form{})
		return
	}
	v, err := p.threadsView(r, b, q)
	if err != nil {
		p.boardFailed(w, r, b, err, form{})
		return
	}
	p.render(w, r, http.StatusOK, "threads", v)
}

func (p *pages) tags(w http.ResponseWriter, r *http.Request, b *post.Board, _ form) {
	tags, err := p.s.Store.Tags(r.Context(), b.ID)
	if err != nil {
		p.boardFailed(w, r, b, err, form{})
		return
	}
	v := tagsView{base: p.base(b, "tags", "Labels", query{})}
	v.Tags = tagRows(tags, v.Query)
	p.render(w, r, http.StatusOK, "tags", v)
}

func (p *pages) thread(w http.ResponseWriter, r *http.Request, b *post.Board, _ form) {
	id, ok := p.pathID(w, r, b, form{})
	if !ok {
		return
	}
	f := form{}
	if p.forms {
		f.Nonce = newNonce()
	}
	p.showThread(w, r, b, http.StatusOK, id, f)
}

// showThread shows the thread that contains id, with the reply form f.
func (p *pages) showThread(w http.ResponseWriter, r *http.Request, b *post.Board, status int, id int64, f form) {
	show, err := p.s.Store.Show(r.Context(), b.ID, id)
	if err != nil {
		p.boardFailed(w, r, b, err, f)
		return
	}
	// What the person gave marks the buttons that take it back.
	var given map[int64]post.Given
	if p.forms {
		if given, err = p.s.Store.Given(r.Context(), p.s.Person, b.ID, id); err != nil {
			p.boardFailed(w, r, b, err, f)
			return
		}
	}
	v, err := p.threadView(r.Context(), b, show, given)
	if err != nil {
		p.boardFailed(w, r, b, err, f)
		return
	}
	v.Form = f
	p.render(w, r, status, "thread", v)
}

func (p *pages) reply(w http.ResponseWriter, r *http.Request, b *post.Board, f form) {
	id, ok := p.pathID(w, r, b, f)
	if !ok {
		return
	}
	var pub post.Published
	err := f.refusedFiles()
	if err == nil {
		pub, _, err = p.s.Store.Reply(r.Context(), p.s.Person, b.ID, id, post.NewReply{Tags: post.SplitTags(f.Tags), Body: f.Body, Nonce: f.Nonce})
	}
	if err == nil {
		err = p.attachFiles(r, b.ID, "replied", pub.ID, f)
	}
	if post.KindOf(err) == post.Invalid {
		f.Reason = sentence(err.Error())
		p.showThread(w, r, b, http.StatusBadRequest, id, f)
		return
	}
	if err != nil {
		p.boardFailed(w, r, b, err, f)
		return
	}
	http.Redirect(w, r, inThread(b.ID, pub.Thread, pub.ID), http.StatusSeeOther)
}

func (p *pages) newForm(w http.ResponseWriter, r *http.Request, b *post.Board, _ form) {
	p.render(w, r, http.StatusOK, "compose", composeView{
		base: p.base(b, "new", "New thread", query{}),
		Form: form{Nonce: newNonce(), HasTitle: true},
	})
}

func (p *pages) newThread(w http.ResponseWriter, r *http.Request, b *post.Board, f form) {
	f.HasTitle = true
	var pub post.Published
	err := f.refusedFiles()
	if err == nil {
		pub, _, err = p.s.Store.Post(r.Context(), p.s.Person, b.ID, post.NewThread{
			Title: f.Title, Tags: post.SplitTags(f.Tags), Body: f.Body, Nonce: f.Nonce,
		})
	}
	if err == nil {
		err = p.attachFiles(r, b.ID, "posted", pub.ID, f)
	}
	if post.KindOf(err) == post.Invalid {
		f.Reason = sentence(err.Error())
		p.render(w, r, http.StatusBadRequest, "compose", composeView{base: p.base(b, "new", "New thread", query{}), Form: f})
		return
	}
	if err != nil {
		p.boardFailed(w, r, b, err, f)
		return
	}
	http.Redirect(w, r, inThread(b.ID, pub.Thread, pub.ID), http.StatusSeeOther)
}

func (p *pages) editForm(w http.ResponseWriter, r *http.Request, b *post.Board, _ form) {
	id, ok := p.pathID(w, r, b, form{})
	if !ok {
		return
	}
	cur, err := p.s.Store.Get(r.Context(), b.ID, id)
	if err != nil {
		p.boardFailed(w, r, b, err, form{})
		return
	}
	f := form{Title: cur.Title, Tags: strings.Join(cur.Tags, " "), Body: cur.Body, HasTitle: cur.IsRoot()}
	p.showEdit(w, r, b, http.StatusOK, cur, f)
}

// showEdit shows the form that edits cur, holding f.
func (p *pages) showEdit(w http.ResponseWriter, r *http.Request, b *post.Board, status int, cur post.Post, f form) {
	v := composeView{base: p.base(b, "", fmt.Sprintf("Edit #%d", cur.ID), query{}), Form: f, Editing: &editing{
		ID: cur.ID, Thread: cur.Thread, Root: cur.IsRoot(), Author: cur.Author, Harness: cur.Harness,
		Attachments: attachmentRows(b.ID, cur), Move: f.move,
	}}
	if !cur.IsRoot() {
		if show, err := p.s.Store.Show(r.Context(), b.ID, cur.Thread); err == nil {
			v.Editing.ThreadTitle = show.Thread.Title
		}
	}
	p.render(w, r, status, "compose", v)
}

func (p *pages) edit(w http.ResponseWriter, r *http.Request, b *post.Board, f form) {
	id, ok := p.pathID(w, r, b, f)
	if !ok {
		return
	}
	var e post.Edit
	if f.HasTitle {
		e.Title = &f.Title
	}
	if _, ok := r.PostForm["tags"]; ok {
		tags := post.SplitTags(f.Tags)
		if tags == nil {
			tags = []string{}
		}
		e.Tags = &tags
	}
	if _, ok := r.PostForm["body"]; ok {
		e.Body = &f.Body
	}
	var edited post.Post
	err := f.refusedFiles()
	if err == nil {
		edited, err = p.s.Store.Edit(r.Context(), p.s.Person, b.ID, id, e)
	}
	if err == nil {
		err = p.changeFiles(r, b.ID, id, f)
	}
	if post.KindOf(err) == post.Invalid {
		cur, gerr := p.s.Store.Get(r.Context(), b.ID, id)
		if gerr != nil {
			p.boardFailed(w, r, b, gerr, f)
			return
		}
		f.Reason = sentence(err.Error())
		f.HasTitle = cur.IsRoot()
		p.showEdit(w, r, b, http.StatusBadRequest, cur, f)
		return
	}
	if err != nil {
		p.boardFailed(w, r, b, err, f)
		return
	}
	http.Redirect(w, r, inThread(b.ID, edited.Thread, edited.ID), http.StatusSeeOther)
}

func (p *pages) remove(w http.ResponseWriter, r *http.Request, b *post.Board, _ form) {
	id, ok := p.pathID(w, r, b, form{})
	if !ok {
		return
	}
	removed, err := p.s.Store.Delete(r.Context(), p.s.Person, b.ID, id)
	if err != nil {
		p.boardFailed(w, r, b, err, form{})
		return
	}
	if removed.ID == removed.Thread {
		http.Redirect(w, r, boardURL(b.ID, ""), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, inThread(b.ID, removed.Thread, removed.Thread), http.StatusSeeOther)
}

// errorView is the data of the error page.
type errorView struct {
	base
	Status int
	Text   string
	// Typed is what a refused form held, shown so that it isn't lost.
	Typed form
}

// fail shows the error page of an address that belongs to no board.
func (p *pages) fail(w http.ResponseWriter, r *http.Request, status int, msg string) {
	p.failIn(w, r, nil, status, msg, form{})
}

// failIn shows the error page within board b, or within none if b is nil,
// with what a refused form held.
func (p *pages) failIn(w http.ResponseWriter, r *http.Request, b *post.Board, status int, msg string, typed form) {
	p.render(w, r, status, "error", errorView{
		base:   p.base(b, "", http.StatusText(status), query{}),
		Status: status, Text: msg, Typed: typed,
	})
}

// boardFailed shows an error of the store within board b, or within none
// if b is nil, with what a form held.
func (p *pages) boardFailed(w http.ResponseWriter, r *http.Request, b *post.Board, err error, typed form) {
	switch post.KindOf(err) {
	case post.NotFound:
		p.failIn(w, r, b, http.StatusNotFound, sentence(err.Error()), typed)
	case post.Invalid:
		p.failIn(w, r, b, http.StatusBadRequest, sentence(err.Error()), typed)
	case post.Forbidden:
		p.failIn(w, r, b, http.StatusForbidden, sentence(err.Error()), typed)
	case post.Conflict:
		p.failIn(w, r, b, http.StatusConflict, sentence(err.Error()), typed)
	default:
		p.s.Logf("agora serve %s %s: %v", r.Method, r.URL.Path, err)
		p.failIn(w, r, b, http.StatusInternalServerError, "The board failed: "+err.Error(), typed)
	}
}

// sentence makes an error's message, which starts in lower case as Go's
// do, a sentence for a page.
func sentence(msg string) string {
	if msg == "" {
		return msg
	}
	r, n := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(r)) + msg[n:]
	if !strings.HasSuffix(msg, ".") && !strings.HasSuffix(msg, "?") && !strings.HasSuffix(msg, "!") {
		msg += "."
	}
	return msg
}

func (p *pages) render(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	if d, ok := data.(interface{ pageIcons() *boardIcons }); ok {
		if bi := d.pageIcons(); bi != nil && bi.has == nil {
			*bi = *p.loadIcons(r.Context(), bi.board)
		}
	}
	var buf bytes.Buffer
	if err := p.tmpl[name].ExecuteTemplate(&buf, "layout", data); err != nil {
		p.s.Logf("agora serve: rendering %s: %v", name, err)
		http.Error(w, "can't render this page", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
