package daemon

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The names of the socket and the file in the daemon directory.
const (
	SocketName = "daemon.sock"
	FileName   = "daemon.json"
)

const (
	// MaxRequest is the most bytes of a request's line, without its newline.
	MaxRequest = 1 << 20
	// Timeout bounds a request, from connecting until it is complete, and a
	// command's wait for an answer.
	Timeout = 10 * time.Second
	// ProbeTimeout bounds the answer to a join with a probe, and
	// ProbeWithin the probe, which the daemon counts as refused after it.
	ProbeTimeout = time.Minute
	ProbeWithin  = 45 * time.Second
	// maxAnswer is the most bytes of an answer's line that a command reads.
	maxAnswer = 64 << 20
)

// maxPath returns the most bytes of a socket's path that the system takes:
// sockaddr_un's sun_path less its final NUL, 104 bytes on macOS and the
// BSDs, 108 elsewhere.
func maxPath(goos string) int {
	switch goos {
	case "darwin", "ios", "freebsd", "openbsd", "netbsd", "dragonfly":
		return 103
	}
	return 107
}

// CheckPath returns an error if the socket's path is longer than the system
// takes, which suggests a shorter AGORA_DAEMON_DIR.
func CheckPath(socket string) error {
	if n, limit := len(socket), maxPath(runtime.GOOS); n > limit {
		return fmt.Errorf("the daemon's socket %s is %d bytes long, longer than the %d that this system allows for a socket's path: "+
			"set AGORA_DAEMON_DIR to a shorter absolute directory", socket, n, limit)
	}
	return nil
}

// UnreachableError is a daemon that can't be reached at Socket, or that
// didn't answer.
type UnreachableError struct {
	Socket string
	Err    error
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("no daemon answers at %s: %v", e.Socket, e.Err)
}

func (e *UnreachableError) Unwrap() error { return e.Err }

// RefusedError is an answer that a command refuses, or one that refused the
// command's request: Agora is the daemon's version, if it said one.
type RefusedError struct {
	Socket, Agora, Reason string
}

// probeRefused starts the reason of a join whose probe the harness refused.
const probeRefused = "refused the join, as the harness refused its probe: "

// ProbeRefused reports whether the daemon refused a join because the harness
// refused its probe, which starting the daemon again doesn't fix.
func (e *RefusedError) ProbeRefused() bool {
	return strings.Contains(e.Reason, probeRefused)
}

func (e *RefusedError) Error() string {
	if e.Agora == "" {
		return fmt.Sprintf("the daemon at %s %s", e.Socket, e.Reason)
	}
	return fmt.Sprintf("the daemon at %s, of agora %s, %s", e.Socket, e.Agora, e.Reason)
}

// Hello asks the daemon at socket whether it runs, and returns its version.
func Hello(ctx context.Context, socket string) (string, error) {
	a, err := ask(ctx, socket, request{Daemon: Version, Op: OpHello})
	return a.Agora, err
}

// Hand hands the daemon at socket a join, which it keeps and starts, and
// returns the join as the daemon runs it.
func Hand(ctx context.Context, socket string, h Handed) (Join, error) {
	return hand(ctx, socket, h, false)
}

// HandProbed is Hand, but the daemon delivers the join's probe first, and
// keeps nothing if the harness refuses it.
func HandProbed(ctx context.Context, socket string, h Handed) (Join, error) {
	return hand(ctx, socket, h, true)
}

func hand(ctx context.Context, socket string, h Handed, probe bool) (Join, error) {
	a, err := ask(ctx, socket, request{Daemon: Version, Op: OpJoin, Join: &h, Probe: probe})
	if err != nil {
		return Join{}, err
	}
	if a.Join == nil {
		return Join{}, &RefusedError{socket, a.Agora, "answered the join without it"}
	}
	return *a.Join, nil
}

// Status returns the joins that the daemon at socket runs.
func Status(ctx context.Context, socket string) ([]Join, error) {
	a, err := ask(ctx, socket, request{Daemon: Version, Op: OpStatus})
	if a.Joins == nil {
		a.Joins = []Join{}
	}
	return a.Joins, err
}

// ask sends r to the daemon at socket and reads its answer, within Timeout.
// It refuses an answer whose daemon isn't Version, and returns an answer
// with an error as a RefusedError; it ignores keys that it doesn't know.
func ask(ctx context.Context, socket string, r request) (answer, error) {
	if err := CheckPath(socket); err != nil {
		return answer{}, err
	}
	line, err := json.Marshal(r)
	if err != nil {
		return answer{}, err
	}
	within := Timeout
	if r.Probe {
		within = ProbeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return answer{}, &UnreachableError{socket, err}
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return answer{}, &UnreachableError{socket, err}
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return answer{}, &UnreachableError{socket, fmt.Errorf("sending the request: %w", err)}
	}
	got, err := bufio.NewReader(io.LimitReader(conn, maxAnswer)).ReadBytes('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			err = errors.New("it closed the connection without an answer")
		}
		return answer{}, &UnreachableError{socket, fmt.Errorf("waiting for an answer: %w", err)}
	}
	var a answer
	if isObject(got) != nil {
		return answer{}, &RefusedError{socket, "", "answered with what isn't a JSON object"}
	}
	var v struct {
		Daemon jsontext.Value `json:"daemon"`
		Agora  string         `json:"agora"`
	}
	if err := json.Unmarshal(got, &v); err != nil {
		return answer{}, &RefusedError{socket, "", "answered with what this agora can't read: " + describe(err).Error()}
	}
	if err := checkVersion(v.Daemon); err != nil {
		return answer{}, &RefusedError{socket, v.Agora, "answered with what this agora can't read: " + err.Error()}
	}
	if err := json.Unmarshal(got, &a); err != nil {
		return answer{}, &RefusedError{socket, v.Agora, "answered with what this agora can't read: " + describe(err).Error()}
	}
	if a.Error != "" {
		return a, &RefusedError{socket, a.Agora, "refused the request: " + a.Error}
	}
	return a, nil
}

// listen listens on the Unix socket at path, readable and writable only by
// its owner where the system has such modes. It fails if something answers
// there, and replaces a socket at which nothing does, as a daemon that was
// killed leaves.
func listen(path string) (net.Listener, error) {
	l, err := net.Listen("unix", path)
	if err == nil {
		return l, owned(l, path)
	}
	fi, serr := os.Lstat(path)
	if serr != nil {
		return nil, err
	}
	if conn, derr := net.DialTimeout("unix", path, time.Second); derr == nil {
		_ = conn.Close()
		if v, herr := Hello(context.Background(), path); herr == nil {
			return nil, fmt.Errorf("a daemon, of agora %s, already answers at %s: stop it first, or set AGORA_DAEMON_DIR to run another one apart from it", v, path)
		}
		return nil, fmt.Errorf("something already listens at %s, and doesn't answer as agora's daemon: stop it first, or set AGORA_DAEMON_DIR to another directory", path)
	}
	if fi.IsDir() || (fi.Mode().IsRegular() && runtime.GOOS != "windows") {
		return nil, fmt.Errorf("%s is in the way of the daemon's socket, and isn't one: move it away", path)
	}
	if err := os.Remove(path); err != nil {
		return nil, fmt.Errorf("replacing the socket %s, at which nothing answers: %w", path, err)
	}
	l, err = net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return l, owned(l, path)
}

// owned makes the socket at path readable and writable only by its owner,
// where the system has such modes, closing l if it can't.
func owned(l net.Listener, path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = l.Close()
		return err
	}
	return nil
}

// readRequest reads a request's line, without its newline, from r: false if
// it is longer than limit, or ends, or fails, before its newline.
func readRequest(r io.Reader, limit int) ([]byte, bool) {
	line, err := bufio.NewReader(io.LimitReader(r, int64(limit)+1)).ReadBytes('\n')
	if err != nil {
		return nil, false
	}
	return bytes.TrimSuffix(line, []byte("\n")), true
}

// SocketIn returns the socket of the daemon directory dir, at which commands
// reach the daemon.
func SocketIn(dir string) string { return filepath.Join(dir, SocketName) }

// FileIn returns the file of the daemon directory dir.
func FileIn(dir string) string { return filepath.Join(dir, FileName) }
