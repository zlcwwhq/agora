package daemon

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProbeRequests(t *testing.T) {
	for line, want := range map[string]string{
		`{"daemon": 1, "op": "hello", "probe": true}`:  `op "hello" takes no probe`,
		`{"daemon": 1, "op": "status", "probe": true}`: `op "status" takes no probe`,
		`{"daemon": 1, "op": "hello", "probe": 1}`:     "isn't one that it takes",
	} {
		if _, err := ParseRequest([]byte(line)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseRequest(%s) = %v, want %q", line, err, want)
		}
	}
	if r, err := ParseRequest([]byte(`{"daemon": 1, "op": "hello", "probe": false}`)); err != nil || r.Probe {
		t.Errorf("probe false = %+v, %v", r, err)
	}
}

// The daemon delivers the probe of a join handed with one before it keeps
// it, and keeps nothing, leaving the join that it runs, when the harness
// refuses it.
func TestDaemonProbe(t *testing.T) {
	dir := shortDir(t)
	var probes atomic.Int32
	refuse := atomic.Bool{}
	probe := func(ctx context.Context, h Handed, p *Progress) error {
		probes.Add(1)
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the probe has no deadline")
		}
		if refuse.Load() {
			return errors.New("codex queue exited with status 1: a sub-agent")
		}
		return nil
	}
	var log syncBuffer
	d, err := Open(Options{Dir: dir, Version: "v-test", Run: idle, Probe: probe, Log: &log, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	serving(t, d)
	sock, ctx := d.Socket(), t.Context()
	a := joinOf("codex/a", "thread-a")
	if _, err := HandProbed(ctx, sock, a); err != nil || probes.Load() != 1 {
		t.Fatalf("HandProbed = %v, %d probes", err, probes.Load())
	}
	if _, err := Hand(ctx, sock, joinOf("codex/b", "thread-b")); err != nil || probes.Load() != 1 {
		t.Fatalf("Hand = %v, %d probes", err, probes.Load())
	}
	refuse.Store(true)
	_, err = HandProbed(ctx, sock, joinOf("codex/a", "thread-a2"))
	var r *RefusedError
	if !errors.As(err, &r) || !r.ProbeRefused() || !strings.Contains(err.Error(), "refused the join, as the harness refused its probe: codex queue exited with status 1: a sub-agent") {
		t.Fatalf("HandProbed of a refused probe = %v", err)
	}
	status, err := Status(ctx, sock)
	if err != nil || len(status) != 2 || status[0].Session != "thread-a" {
		t.Errorf("status = %+v, %v", status, err)
	}
	if kept, err := Load(d.File()); err != nil || len(kept) != 2 || kept[0].Join != a {
		t.Errorf("the file = %+v, %v", kept, err)
	}
	if !strings.Contains(log.String(), "didn't keep the join of ") {
		t.Errorf("log = %q", log.String())
	}
	// Another refusal isn't the probe's.
	got, err := rawAnswer(t, sock, `{"daemon": 1, "op": "hello", "probe": true}`+"\n")
	if err != nil || !strings.Contains(got, "takes no probe") || (&RefusedError{Reason: got}).ProbeRefused() {
		t.Errorf("hello with a probe = %q, %v", got, err)
	}
}
