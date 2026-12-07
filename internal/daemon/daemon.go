// Package daemon is agora daemon's side of api/daemon.md: the socket in the
// daemon directory, one JSON request and one JSON answer on each
// connection, the file of the joins that the daemon runs, and starting,
// replacing, and stopping one join per server, room, and member. It knows
// neither the server nor the harnesses: the command line hands it the
// function that runs a join, which knows how to fetch a room's messages and
// deliver them, and its requests, which it reads here.
package daemon

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zlcwwhq/agora/internal/post"
)

// Run runs a handed join, saying what it does to p, until ctx is done, which
// the daemon does when it stops or replaces the join. A Run that returns
// while ctx isn't done has stopped the join for good, as join would with
// exit status 1, and says why with its error.
type Run func(ctx context.Context, h Handed, p *Progress) error

// Probe delivers a handed join's probe, as api/daemon.md's probe says,
// saying what it does to p, and returns why the harness refused it.
type Probe func(ctx context.Context, h Handed, p *Progress) error

// Options are what a daemon is made of.
type Options struct {
	// Dir is the daemon directory, which holds the socket and the file.
	Dir string
	// Version is agora's version, as agora --version prints it, without
	// "agora ".
	Version string
	// Run runs each join.
	Run Run
	// Probe delivers the probe of a join handed with one; nil delivers
	// none.
	Probe Probe
	// Log is where the daemon says what it does.
	Log io.Writer
	// Now is the time; nil means time.Now.
	Now func() time.Time
}

// Daemon is a daemon that listens on its socket.
type Daemon struct {
	socket, file, version string
	run                   Run
	probe                 Probe
	log                   *logger
	now                   func() time.Time
	ln                    net.Listener
	kept                  []Kept
	// timeout bounds a request, and limit is its most bytes; tests make
	// them small.
	timeout time.Duration
	limit   int

	// ctx is Serve's; joins stops once the daemon stops.
	ctx   context.Context
	joins sync.WaitGroup
	// handing makes joins handed at once replace one another in turn.
	handing sync.Mutex
	mu      sync.Mutex
	running []*running
}

// running is a join that the daemon runs.
type running struct {
	kept     Kept
	progress *Progress
	cancel   context.CancelFunc
	done     chan struct{}
}

// Open makes the daemon of o.Dir, creating the directory, accessible only
// to its owner, if it is missing, and listens on its socket: it fails if a
// daemon already answers there, and replaces a socket at which nothing
// does. It then reads the file, failing, naming it, if it can't.
func Open(o Options) (*Daemon, error) {
	if o.Dir == "" || o.Run == nil || o.Log == nil {
		return nil, errors.New("daemon: a daemon needs a directory, a function that runs joins, and a log")
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	d := &Daemon{
		socket: SocketIn(o.Dir), file: FileIn(o.Dir), version: o.Version,
		run: o.Run, probe: o.Probe, log: &logger{w: o.Log}, now: o.Now,
		timeout: Timeout, limit: MaxRequest,
	}
	if d.now == nil {
		d.now = time.Now
	}
	if err := CheckPath(d.socket); err != nil {
		return nil, err
	}
	ln, err := listen(d.socket)
	if err != nil {
		return nil, err
	}
	if d.kept, err = Load(d.file); err != nil {
		_ = ln.Close()
		return nil, err
	}
	d.ln = ln
	return d, nil
}

// Socket returns the daemon's socket, File its file, and Joins the number of
// joins in the file that it runs again once it serves.
func (d *Daemon) Socket() string { return d.socket }
func (d *Daemon) File() string   { return d.file }
func (d *Daemon) Joins() int     { return len(d.kept) }

// Close stops a daemon that doesn't serve, removing its socket.
func (d *Daemon) Close() error { return d.ln.Close() }

// Serve runs again the joins of the file, then answers requests until ctx
// is done. It then removes the socket, stops the joins, which stay in the
// file, and returns once they stopped.
func (d *Daemon) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.ctx = ctx
	// A join may stop for good, removing itself, as soon as it runs.
	d.mu.Lock()
	for _, k := range d.kept {
		d.running = append(d.running, d.newRunning(k))
	}
	again := slices.Clone(d.running)
	d.mu.Unlock()
	for _, r := range again {
		d.log.printf("running again the join of %s, handed %s", describeJoin(r.kept.Join), r.kept.Since)
		d.launch(r)
	}
	stop := context.AfterFunc(ctx, func() { _ = d.ln.Close() })
	defer stop()
	var conns sync.WaitGroup
	for {
		conn, err := d.ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			d.log.printf("accepting a connection: %v", err)
			if !sleep(ctx, 100*time.Millisecond) {
				break
			}
			continue
		}
		conns.Add(1)
		go func() {
			defer conns.Done()
			d.serveConn(conn)
		}()
	}
	_ = d.ln.Close()
	cancel()
	conns.Wait()
	d.joins.Wait()
	d.log.printf("stopped: the joins stay in %s, and run again once the daemon is started again", d.file)
	return nil
}

// serveConn reads one request from conn and answers it, closing conn
// without an answer if the request isn't complete within the timeout, or
// is longer than the limit.
func (d *Daemon) serveConn(conn net.Conn) {
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(d.timeout)); err != nil {
		return
	}
	line, ok := readRequest(conn, d.limit)
	if !ok {
		return
	}
	data, err := json.Marshal(d.answer(line))
	if err != nil {
		return
	}
	if err := conn.SetDeadline(time.Now().Add(d.timeout)); err != nil {
		return
	}
	_, _ = conn.Write(append(data, '\n'))
}

// answer answers a request's line.
func (d *Daemon) answer(line []byte) answer {
	a := answer{Daemon: Version, Agora: d.version}
	req, err := ParseRequest(line)
	if err != nil {
		a.Error = fmt.Sprintf("agora %s's daemon doesn't take this request: %v", d.version, err)
		d.log.printf("refused a request: %v", err)
		return a
	}
	switch req.Op {
	case OpStatus:
		a.Joins = d.status()
	case OpJoin:
		j, err := d.hand(*req.Join, req.Probe)
		var refused *refusedProbe
		if errors.As(err, &refused) {
			a.Error = fmt.Sprintf("agora %s's daemon %s%v", d.version, probeRefused, refused.err)
			d.log.printf("didn't keep the join of %s, as the harness refused its probe: %v", describeJoin(*req.Join), refused.err)
			return a
		}
		if err != nil {
			a.Error = fmt.Sprintf("agora %s's daemon couldn't keep the join: %v", d.version, err)
			d.log.printf("couldn't keep the join of %s: %v", describeJoin(*req.Join), err)
			return a
		}
		a.Join = &j
	}
	return a
}

// status returns the joins that the daemon runs, in the order in which they
// were handed.
func (d *Daemon) status() []Join {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]Join, 0, len(d.running))
	for _, r := range d.running {
		out = append(out, r.status())
	}
	return out
}

// hand keeps a handed join in the file, then stops the join of the same
// server, room, and member that it runs, if any, and starts the new one. A
// join that it can't keep changes nothing.
func (d *Daemon) hand(h Handed, probe bool) (Join, error) {
	d.handing.Lock()
	defer d.handing.Unlock()
	r := d.newRunning(Kept{Since: d.now().Format(time.RFC3339), Join: h})
	if probe && d.probe != nil {
		ctx, cancel := context.WithTimeout(d.ctx, ProbeWithin)
		err := d.probe(ctx, h, r.progress)
		cancel()
		if err != nil {
			return Join{}, &refusedProbe{err}
		}
	}
	d.mu.Lock()
	var old *running
	next := make([]*running, 0, len(d.running)+1)
	for _, o := range d.running {
		if o.kept.Join.Key() == h.Key() {
			old = o
			continue
		}
		next = append(next, o)
	}
	next = append(next, r)
	if err := Save(d.file, keptOf(next)); err != nil {
		d.mu.Unlock()
		return Join{}, err
	}
	d.running = next
	d.mu.Unlock()
	if old != nil {
		old.cancel()
		<-old.done
		d.log.printf("replaced the join of %s: %s", describeJoin(old.kept.Join), describeDelivery(h))
	} else {
		d.log.printf("started the join of %s: %s", describeJoin(h), describeDelivery(h))
	}
	d.launch(r)
	return r.status(), nil
}

// newRunning returns the join k, which runs once it is launched.
func (d *Daemon) newRunning(k Kept) *running {
	return &running{kept: k, progress: &Progress{log: d.log, prefix: fmt.Sprintf("room %s, %s: ", k.Join.Room, k.Join.Member), now: d.now}}
}

// launch starts running r, until the daemon stops or replaces it, or it
// stops for good, which removes it from the file.
func (d *Daemon) launch(r *running) {
	ctx, cancel := context.WithCancel(d.ctx)
	r.cancel, r.done = cancel, make(chan struct{})
	d.joins.Add(1)
	go func() {
		defer d.joins.Done()
		defer close(r.done)
		defer cancel()
		err := d.run(ctx, r.kept.Join, r.progress)
		switch {
		case ctx.Err() == nil:
			d.over(r, err)
		case d.ctx.Err() != nil:
			d.log.printf("stopped the join of %s, as the daemon stops: it runs again once the daemon is started again", describeJoin(r.kept.Join))
		}
	}()
}

// over removes r, which stopped for good because of err, from the joins and
// the file.
func (d *Daemon) over(r *running, err error) {
	why := "it ended"
	if err != nil {
		why = err.Error()
	}
	d.mu.Lock()
	i := slices.Index(d.running, r)
	if i < 0 {
		d.mu.Unlock()
		return
	}
	d.running = slices.Delete(slices.Clone(d.running), i, i+1)
	serr := Save(d.file, keptOf(d.running))
	d.mu.Unlock()
	if serr != nil {
		d.log.printf("stopped the join of %s for good: %s; but removing it from the file failed: %v", describeJoin(r.kept.Join), why, serr)
		return
	}
	d.log.printf("stopped the join of %s for good, and removed it from %s: %s", describeJoin(r.kept.Join), d.file, why)
}

// keptOf returns what the file keeps of rs.
func keptOf(rs []*running) []Kept {
	out := make([]Kept, len(rs))
	for i, r := range rs {
		out[i] = r.kept
	}
	return out
}

// status returns the join as agora daemon status shows it.
func (r *running) status() Join {
	h := r.kept.Join
	j := Join{
		Server: h.Server, Room: h.Room, Member: h.Member, Carrier: h.Author,
		Deliver: h.Deliver.Mode, Session: h.Deliver.Target(),
		All: h.All, Resume: h.Deliver.Resume, Since: r.kept.Since,
	}
	if who, err := post.ParseHeader(h.Author); err == nil {
		j.Carrier = who.Author()
	}
	r.progress.fill(&j)
	return j
}

// describeJoin names a join's member, room, and server.
func describeJoin(h Handed) string {
	return fmt.Sprintf("%s in room %s on %s", h.Member, h.Room, h.Server)
}

// describeDelivery says how a join delivers, and as whom.
func describeDelivery(h Handed) string {
	to := h.Deliver.Target()
	if to == "" {
		to = "the session that ran join, at its socket"
	}
	s := fmt.Sprintf("delivering with %s to %s, as %s", h.Deliver.Mode, to, h.Author)
	if h.Deliver.Resume {
		s += ", resuming it where it isn't running"
	}
	return s
}

// Progress is what a join that the daemon runs says of itself: the lines
// that it logs, which the daemon prefixes with its room and member, its
// deliveries, and its failures, which agora daemon status shows.
type Progress struct {
	log    *logger
	prefix string
	now    func() time.Time

	mu        sync.Mutex
	partial   []byte
	delivered string
	upto      int64
	err       string
	failed    string
}

// Write writes the lines of p to the daemon's log, each naming the room and
// the member; a line's own "agora: " goes before them.
func (p *Progress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.partial = append(p.partial, b...)
	for {
		i := bytes.IndexByte(p.partial, '\n')
		if i < 0 {
			return len(b), nil
		}
		line := strings.TrimPrefix(string(p.partial[:i]), "agora: ")
		p.partial = p.partial[i+1:]
		p.log.printf("%s%s", p.prefix, line)
	}
}

// Delivered records a delivery up to the message upto.
func (p *Progress) Delivered(upto int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.delivered, p.upto = p.now().Format(time.RFC3339), upto
}

// Failed records a failure, which the join tries again after.
func (p *Progress) Failed(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err, p.failed = err.Error(), p.now().Format(time.RFC3339)
}

// OK records a round of the join that succeeded, which clears its failure.
func (p *Progress) OK() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err, p.failed = "", ""
}

// fill sets what p records in j.
func (p *Progress) fill(j *Join) {
	p.mu.Lock()
	defer p.mu.Unlock()
	j.Delivered, j.Upto, j.Error, j.Failed = p.delivered, p.upto, p.err, p.failed
}

// logger writes whole lines, one at a time.
type logger struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *logger) printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.w, "agora: "+format+"\n", args...)
}

// sleep waits for d, and reports whether ctx stayed undone meanwhile.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// refusedProbe is a join whose probe the harness refused.
type refusedProbe struct{ err error }

func (e *refusedProbe) Error() string { return "the harness refused the probe: " + e.err.Error() }
