package record

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/klzn-labs/kalzone/internal/deployctl/grafana"
	"github.com/klzn-labs/kalzone/internal/deployctl/pushgw"
	"github.com/klzn-labs/kalzone/internal/deployctl/state"
)

type fakeGrafana struct {
	created []grafana.Annotation
	updated []grafana.Annotation
	err     error
}

func (f *fakeGrafana) Create(_ context.Context, a grafana.Annotation) (int64, error) {
	f.created = append(f.created, a)
	if f.err != nil {
		return 0, f.err
	}
	return int64(len(f.created)), nil
}

func (f *fakeGrafana) Update(_ context.Context, _ int64, a grafana.Annotation) error {
	f.updated = append(f.updated, a)
	return f.err
}

type fakePush struct {
	deployed   []pushgw.Release
	rolledBack []pushgw.Rollback
}

type fakeHistory struct {
	entries []state.Entry
}

func (f *fakeHistory) Record(_ string, entry state.Entry) error {
	f.entries = append(f.entries, entry)
	return nil
}

func (f *fakePush) Deployed(_ context.Context, r pushgw.Release) error {
	f.deployed = append(f.deployed, r)
	return nil
}

func (f *fakePush) RolledBack(_ context.Context, r pushgw.Rollback) error {
	f.rolledBack = append(f.rolledBack, r)
	return nil
}

var event = Event{Service: "backend", Version: "abc", Previous: "old", Colour: "green", Strategy: "canary"}

func newRecorder(g *fakeGrafana, p *fakePush, logs *bytes.Buffer) Recorder {
	now := time.Unix(100, 0)
	tick := func() time.Time { now = now.Add(time.Minute); return now }
	return Recorder{Grafana: g, Push: p, History: &fakeHistory{}, Now: tick, RunURL: "https://ci/run/1", Log: log.New(logs, "", 0)}
}

func gateFailure(message string) Failure {
	return Failure{Step: "gate", Cause: errors.New(message)}
}

func TestSuccessClosesRegionAndPushesInfo(t *testing.T) {
	g, p := &fakeGrafana{}, &fakePush{}
	r := newRecorder(g, p, &bytes.Buffer{})
	r.Succeeded(context.Background(), r.Started(context.Background(), event), event)
	start := g.created[0]
	if start.Tags[0] != "backend" || start.Tags[2] != "deploy" || !strings.Contains(start.Text, "https://ci/run/1") {
		t.Fatalf("start = %+v", start)
	}
	end := g.updated[0]
	if end.Time != start.Time || end.TimeEnd <= end.Time || !strings.Contains(end.Text, "deployed") {
		t.Fatalf("end = %+v", end)
	}
	if len(p.deployed) != 1 || p.deployed[0].Colour != "green" {
		t.Fatalf("pushed = %+v", p.deployed)
	}
}

func TestRollbackAnnotatesAndPushes(t *testing.T) {
	g, p := &fakeGrafana{}, &fakePush{}
	r := newRecorder(g, p, &bytes.Buffer{})
	r.RolledBack(context.Background(), r.Started(context.Background(), event), event, gateFailure("p95 too high"))
	rollback := g.created[1]
	if rollback.Tags[2] != "rollback" || !strings.Contains(rollback.Text, "ROLLED BACK: p95 too high") {
		t.Fatalf("rollback = %+v", rollback)
	}
	if len(g.updated) != 1 || len(p.rolledBack) != 1 || len(p.deployed) != 0 {
		t.Fatalf("updated=%d rolledBack=%v deployed=%v", len(g.updated), p.rolledBack, p.deployed)
	}
}

func TestGrafanaOutageOnlyWarns(t *testing.T) {
	g, p, logs := &fakeGrafana{err: errors.New("down")}, &fakePush{}, &bytes.Buffer{}
	r := newRecorder(g, p, logs)
	marker := r.Started(context.Background(), event)
	r.RolledBack(context.Background(), marker, event, gateFailure("boom"))
	if marker.AnnotationID != 0 || len(g.updated) != 0 {
		t.Fatalf("marker = %+v, updated = %d", marker, len(g.updated))
	}
	if !strings.Contains(logs.String(), "warning: down") || len(p.rolledBack) != 1 {
		t.Fatalf("logs = %q, pushed = %v", logs.String(), p.rolledBack)
	}
}

func TestRollbackPushesItsDetailsAndRecordsHistory(t *testing.T) {
	p, h := &fakePush{}, &fakeHistory{}
	r := newRecorder(&fakeGrafana{}, p, &bytes.Buffer{})
	r.History = h
	r.RolledBack(context.Background(), r.Started(context.Background(), event), event, gateFailure("p95\n  too high"))
	got := p.rolledBack[0]
	if got.Version != "abc" || got.Previous != "old" || got.Step != "gate" || got.Reason != "p95 too high" || got.RunURL != "https://ci/run/1" {
		t.Fatalf("pushed %+v", got)
	}
	entry := h.entries[0]
	if entry.Outcome != "rolled_back" || entry.Reason != "p95 too high" || entry.Colour != "green" {
		t.Fatalf("recorded %+v", entry)
	}
}

func TestSuccessRecordsHistoryWithoutAReason(t *testing.T) {
	h := &fakeHistory{}
	r := newRecorder(&fakeGrafana{}, &fakePush{}, &bytes.Buffer{})
	r.History = h
	r.Succeeded(context.Background(), r.Started(context.Background(), event), event)
	if len(h.entries) != 1 || h.entries[0].Outcome != "deployed" || h.entries[0].Reason != "" {
		t.Fatalf("recorded %+v", h.entries)
	}
}

func TestLongReasonsAreClipped(t *testing.T) {
	reason := gateFailure(strings.Repeat("é", reasonLimit+50)).reason()
	if got := []rune(reason); len(got) != reasonLimit || got[len(got)-1] != '…' {
		t.Fatalf("got %d runes", len(got))
	}
}
