package daemon

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/zlcwwhq/agora/internal/post"
)

// Version is the version of what api/daemon.md specifies, "daemon" in every
// request, answer, and file.
const Version = 1

// The operations that a request names.
const (
	OpHello  = "hello"
	OpJoin   = "join"
	OpStatus = "status"
)

// The delivery modes of a handed join.
const (
	ModeCodex       = "codex"
	ModeClaudeCode  = "claude-code"
	ModeAntigravity = "antigravity"
)

// Handed is a join that agora room join --detach hands the daemon,
// api/daemon.md's <handed>.
type Handed struct {
	// Server is the server's address, http://HOST:PORT; Room the room's id;
	// Member the member in full, HARNESS/NAME, NAME being a name or a whole
	// session, which <member>'s member shortens.
	Server string `json:"server"`
	Room   string `json:"room"`
	Member string `json:"member"`
	// Author, Carrier, and Model are what join's requests carried as
	// Agora-Author, Agora-Carrier, and Agora-Model; Author is never empty.
	Author  string `json:"author"`
	Carrier string `json:"carrier"`
	Model   string `json:"model"`
	// All is join's --all.
	All     bool    `json:"all"`
	Deliver Deliver `json:"deliver"`
}

// Key is what the daemon keeps a join by.
type Key struct {
	Server, Room, Member string
}

// Key returns the join's key.
func (h Handed) Key() Key { return Key{h.Server, h.Room, h.Member} }

// Deliver says where and how a handed join delivers. Thread is codex's;
// Session, Socket, Token, and ConfigDir claude-code's; Resume both's;
// Session, the conversation, Address, and Token, the language server's,
// antigravity's.
type Deliver struct {
	Mode      string `json:"mode"`
	Thread    string `json:"thread"`
	Session   string `json:"session"`
	Socket    string `json:"socket"`
	Address   string `json:"address"`
	Token     string `json:"token"`
	ConfigDir string `json:"config_dir"`
	Resume    bool   `json:"resume"`
}

// MarshalJSON writes the keys of the mode alone, as api/daemon.md shows them.
func (d Deliver) MarshalJSON() ([]byte, error) {
	switch d.Mode {
	case ModeCodex:
		return json.Marshal(struct {
			Mode   string `json:"mode"`
			Thread string `json:"thread"`
			Resume bool   `json:"resume"`
		}{d.Mode, d.Thread, d.Resume})
	case ModeClaudeCode:
		return json.Marshal(struct {
			Mode      string `json:"mode"`
			Session   string `json:"session"`
			Socket    string `json:"socket"`
			Token     string `json:"token"`
			ConfigDir string `json:"config_dir"`
			Resume    bool   `json:"resume"`
		}{d.Mode, d.Session, d.Socket, d.Token, d.ConfigDir, d.Resume})
	case ModeAntigravity:
		return json.Marshal(struct {
			Mode    string `json:"mode"`
			Session string `json:"session"`
			Address string `json:"address"`
			Token   string `json:"token"`
		}{d.Mode, d.Session, d.Address, d.Token})
	}
	return nil, fmt.Errorf("daemon: no delivery mode %q", d.Mode)
}

// Target returns the session, thread, or conversation that the join
// delivers to, as <join>'s session shows it.
func (d Deliver) Target() string {
	if d.Mode == ModeCodex {
		return d.Thread
	}
	return d.Session
}

// Check returns why the daemon doesn't take h, or nil.
func (h Handed) Check() error {
	if err := checkServer(h.Server); err != nil {
		return err
	}
	if !post.ValidRoom(h.Room) {
		return fmt.Errorf("room %q isn't a room's id", h.Room)
	}
	if _, err := post.ParseMember(h.Member); err != nil {
		return fmt.Errorf("member %q isn't a member, HARNESS/NAME", h.Member)
	}
	if h.Author == "" {
		return errors.New("author is empty")
	}
	if _, err := post.ParseHeader(h.Author); err != nil {
		return fmt.Errorf("author %q isn't an identity, HARNESS/SESSION@NODE", h.Author)
	}
	if h.Carrier != "" {
		if _, _, err := post.ParseAuthor(h.Carrier); err != nil {
			return fmt.Errorf("carrier %q isn't a session, HARNESS/SESSION", h.Carrier)
		}
	}
	if err := post.CheckModel(h.Model); err != nil {
		return err
	}
	return h.Deliver.check()
}

// checkServer returns why s isn't a server's address, http://HOST:PORT.
func checkServer(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return fmt.Errorf("server %q isn't a server's address, http://HOST:PORT", s)
	}
	return nil
}

// check returns why the daemon can't deliver as d says, or nil.
func (d Deliver) check() error {
	switch d.Mode {
	case ModeCodex:
		switch {
		case d.Thread == "":
			return errors.New("codex delivery needs a thread")
		case d.Session != "" || d.Socket != "" || d.Address != "" || d.Token != "" || d.ConfigDir != "":
			return errors.New("codex delivery takes a thread and resume, not session, socket, address, token, or config_dir")
		}
	case ModeClaudeCode:
		switch {
		case d.Thread != "" || d.Address != "":
			return errors.New("claude-code delivery takes no thread or address")
		case d.Socket == "" && d.Session == "":
			return errors.New("claude-code delivery needs a socket or a session")
		case d.Session != "" && d.ConfigDir == "":
			return errors.New("claude-code delivery to a session needs config_dir, where its session files are")
		case d.ConfigDir != "" && !filepath.IsAbs(d.ConfigDir):
			return fmt.Errorf("config_dir %q isn't an absolute path", d.ConfigDir)
		case d.Resume && d.Session == "":
			return errors.New("claude-code delivery with resume needs the session to resume")
		case d.Token != "" && d.Socket == "":
			return errors.New("claude-code delivery with a token needs its socket")
		}
	case ModeAntigravity:
		switch {
		case d.Thread != "" || d.Socket != "" || d.ConfigDir != "":
			return errors.New("antigravity delivery takes a session, an address, and a token, not thread, socket, or config_dir")
		case d.Resume:
			return errors.New("antigravity delivery takes no resume")
		case d.Session == "":
			return errors.New("antigravity delivery needs the conversation, session")
		case d.Address == "":
			return errors.New("antigravity delivery needs the language server's address")
		case d.Token == "":
			return errors.New("antigravity delivery needs the language server's token")
		}
		if host, port, err := net.SplitHostPort(d.Address); err != nil || host == "" || port == "" {
			return fmt.Errorf("address %q isn't a language server's, HOST:PORT", d.Address)
		}
	case "":
		return errors.New("deliver has no mode")
	default:
		return fmt.Errorf("no delivery mode %q: this daemon delivers with %s, %s, and %s", d.Mode, ModeCodex, ModeClaudeCode, ModeAntigravity)
	}
	return nil
}

// Join is a join that the daemon runs, as agora daemon status shows it,
// api/cli.md's <join>.
type Join struct {
	Server  string `json:"server"`
	Room    string `json:"room"`
	Member  string `json:"member"`
	Carrier string `json:"carrier"`
	Deliver string `json:"deliver"`
	Session string `json:"session"`
	All     bool   `json:"all"`
	Resume  bool   `json:"resume"`
	// Since is when the daemon was handed the join; Delivered when it last
	// delivered, and Upto that delivery's upto.
	Since     string `json:"since"`
	Delivered string `json:"delivered"`
	Upto      int64  `json:"upto"`
	// Error is its last failure, and Failed when it happened, both empty
	// once a round after it succeeded.
	Error  string `json:"error"`
	Failed string `json:"failed"`
}

// request is what a command sends.
type request struct {
	Daemon int     `json:"daemon"`
	Op     string  `json:"op"`
	Join   *Handed `json:"join,omitzero"`
	Probe  bool    `json:"probe,omitzero"`
}

// Request is a request that the daemon takes.
type Request struct {
	// Op is OpHello, OpJoin, or OpStatus; Join is set for OpJoin alone, and
	// Probe asks for the join's probe first.
	Op    string
	Join  *Handed
	Probe bool
}

// ParseRequest reads a request, the line without its newline, and returns
// why the daemon refuses it: one that isn't a JSON object, whose daemon
// isn't Version, whose op it doesn't know, that has a key that it doesn't
// know at any depth, or a value that it doesn't take.
func ParseRequest(line []byte) (Request, error) {
	if err := isObject(line); err != nil {
		return Request{}, err
	}
	// The version first, so that a request of another one is refused as
	// such, whatever else it holds.
	var v struct {
		Daemon jsontext.Value `json:"daemon"`
	}
	if err := json.Unmarshal(line, &v); err != nil {
		return Request{}, describe(err)
	}
	if err := checkVersion(v.Daemon); err != nil {
		return Request{}, err
	}
	var r request
	if err := json.Unmarshal(line, &r, json.RejectUnknownMembers(true)); err != nil {
		return Request{}, describe(err)
	}
	switch r.Op {
	case OpHello, OpStatus:
		if r.Join != nil {
			return Request{}, fmt.Errorf("op %q takes no join", r.Op)
		}
		if r.Probe {
			return Request{}, fmt.Errorf("op %q takes no probe", r.Op)
		}
	case OpJoin:
		if r.Join == nil {
			return Request{}, errors.New(`op "join" needs a join`)
		}
		if err := r.Join.Check(); err != nil {
			return Request{}, fmt.Errorf("join: %w", err)
		}
	case "":
		return Request{}, errors.New("the request has no op")
	default:
		return Request{}, fmt.Errorf("no op %q: this daemon knows %s, %s, and %s", r.Op, OpHello, OpJoin, OpStatus)
	}
	return Request{Op: r.Op, Join: r.Join, Probe: r.Probe}, nil
}

// isObject returns an error unless data is a JSON object, as far as its
// first character tells.
func isObject(data []byte) error {
	if v := jsontext.Value(bytes.TrimSpace(data)); len(v) == 0 || v.Kind() != '{' {
		return errors.New("it isn't a JSON object")
	}
	return nil
}

// checkVersion returns an error unless v, the value of "daemon", is Version.
func checkVersion(v jsontext.Value) error {
	if len(v) == 0 {
		return errors.New(`it has no "daemon", the version of the daemon's protocol`)
	}
	var n int
	if json.Unmarshal(v, &n) != nil || n != Version {
		return fmt.Errorf("it is of version %s of the daemon's protocol, which isn't this one's, %d", v, Version)
	}
	return nil
}

// describe says what a decoding error found, without Go's types.
func describe(err error) error {
	var se *json.SemanticError
	if errors.As(err, &se) {
		if errors.Is(se.Err, json.ErrUnknownName) {
			if parent := se.JSONPointer.Parent(); parent != "" {
				return fmt.Errorf("unknown key %q in %s", se.JSONPointer.LastToken(), parent)
			}
			return fmt.Errorf("unknown key %q", se.JSONPointer.LastToken())
		}
		if se.JSONPointer != "" {
			return fmt.Errorf("the value at %s isn't one that it takes", se.JSONPointer)
		}
		return errors.New("a value isn't one that it takes")
	}
	var syn *jsontext.SyntacticError
	if errors.As(err, &syn) && syn.Err != nil {
		return fmt.Errorf("it isn't JSON: %s", strings.TrimPrefix(syn.Err.Error(), "jsontext: "))
	}
	return fmt.Errorf("it isn't JSON: %v", err)
}

// answer is what the daemon answers: Error for a request that failed, else
// Join for join and Joins for status.
type answer struct {
	Daemon int    `json:"daemon"`
	Agora  string `json:"agora"`
	Error  string `json:"error,omitzero"`
	Join   *Join  `json:"join,omitzero"`
	Joins  []Join `json:"joins,omitzero"`
}
