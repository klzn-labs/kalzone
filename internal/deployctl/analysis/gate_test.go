package analysis

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"
	"time"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	return c.now
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.now = c.now.Add(d)
	return nil
}

type scriptedMeter struct {
	samples []Sample
	windows []time.Duration
}

func (m *scriptedMeter) Measure(_ context.Context, _ string, window time.Duration) (Sample, error) {
	m.windows = append(m.windows, window)
	i := min(len(m.windows)-1, len(m.samples)-1)
	return m.samples[i], nil
}

var policy = Policy{Limits: limits, Bake: time.Minute, Poll: 15 * time.Second}

var healthy = Sample{Requests: 100, P95: 100 * time.Millisecond}

func newGate(meter Measurer) (Gate, *fakeClock) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	return Gate{Meter: meter, Clock: clock, Log: log.New(io.Discard, "", 0)}, clock
}

func TestWatchPassesAtDeadline(t *testing.T) {
	meter := &scriptedMeter{samples: []Sample{healthy}}
	gate, clock := newGate(meter)
	if err := gate.Watch(context.Background(), "svc", Sample{}, policy); err != nil {
		t.Fatal(err)
	}
	if elapsed := clock.now.Sub(time.Unix(0, 0)); elapsed != time.Minute {
		t.Fatalf("baked for %s, want 1m", elapsed)
	}
	if meter.windows[0] != 45*time.Second || meter.windows[3] != time.Minute {
		t.Fatalf("windows = %v", meter.windows)
	}
}

func TestWatchFailsFastOnSpike(t *testing.T) {
	spike := Sample{Requests: 100, ErrorRatio: 0.5}
	meter := &scriptedMeter{samples: []Sample{healthy, spike}}
	gate, clock := newGate(meter)
	err := gate.Watch(context.Background(), "svc", Sample{}, policy)
	if err == nil {
		t.Fatal("expected failure")
	}
	if elapsed := clock.now.Sub(time.Unix(0, 0)); elapsed != 45*time.Second {
		t.Fatalf("failed after %s, want 45s", elapsed)
	}
}

func TestWatchShrugsOffOneFailingPoll(t *testing.T) {
	blip := Sample{Requests: 100, ErrorRatio: 0.5}
	meter := &scriptedMeter{samples: []Sample{healthy, blip, healthy}}
	gate, _ := newGate(meter)
	if err := gate.Watch(context.Background(), "svc", Sample{}, policy); err != nil {
		t.Fatal(err)
	}
}

func TestWatchRechecksAStrikeOnTheLastTwoPollsOnly(t *testing.T) {
	slow := Sample{Requests: 100, P95: 5 * time.Second}
	meter := &scriptedMeter{samples: []Sample{healthy, healthy, slow, healthy}}
	gate, _ := newGate(meter)
	if err := gate.Watch(context.Background(), "svc", Sample{}, policy); err != nil {
		t.Fatal(err)
	}
	if meter.windows[2] != 45*time.Second || meter.windows[3] != 30*time.Second {
		t.Fatalf("windows = %v, want the recheck to look at the last 30s", meter.windows)
	}
}

func TestWatchKeepsPollingPastTheDeadlineAfterAStrike(t *testing.T) {
	blip := Sample{Requests: 100, ErrorRatio: 0.5}
	meter := &scriptedMeter{samples: []Sample{healthy, healthy, healthy, blip, blip}}
	gate, clock := newGate(meter)
	if err := gate.Watch(context.Background(), "svc", Sample{}, policy); err == nil {
		t.Fatal("expected failure")
	}
	if elapsed := clock.now.Sub(time.Unix(0, 0)); elapsed != 75*time.Second {
		t.Fatalf("failed after %s, want 75s", elapsed)
	}
}

func TestWatchExtendsOnceWhenInconclusive(t *testing.T) {
	quiet := Sample{Requests: 1}
	meter := &scriptedMeter{samples: []Sample{quiet}}
	gate, clock := newGate(meter)
	if err := gate.Watch(context.Background(), "svc", Sample{}, policy); err != nil {
		t.Fatal(err)
	}
	if elapsed := clock.now.Sub(time.Unix(0, 0)); elapsed != 2*time.Minute {
		t.Fatalf("baked for %s, want 2m", elapsed)
	}
}

func TestWatchPassesWhenExtensionTurnsConclusive(t *testing.T) {
	quiet := Sample{Requests: 1}
	meter := &scriptedMeter{samples: []Sample{quiet, quiet, quiet, quiet, healthy}}
	gate, clock := newGate(meter)
	if err := gate.Watch(context.Background(), "svc", Sample{}, policy); err != nil {
		t.Fatal(err)
	}
	if elapsed := clock.now.Sub(time.Unix(0, 0)); elapsed != 2*time.Minute {
		t.Fatalf("baked for %s, want 2m", elapsed)
	}
}

func TestWatchStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gate, _ := newGate(&scriptedMeter{samples: []Sample{healthy}})
	if err := gate.Watch(ctx, "svc", Sample{}, policy); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
